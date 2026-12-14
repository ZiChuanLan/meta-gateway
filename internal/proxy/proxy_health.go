// Package proxy orchestrates routing, retries, upstream relay, and attempt logs.
package proxy

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/lan/meta-gateway/internal/domain"
	"github.com/lan/meta-gateway/internal/relay"
	"github.com/lan/meta-gateway/internal/usage"
	"github.com/lan/meta-gateway/internal/webhook"
)

// recordMemberFailure records a member failure (member cooldown + channel
// consecutive counter) and auto-disables the channel once the channel-level
// consecutive failures reach the configured threshold.
//
// Synthetic traffic (probes, the console's 试调) is excluded: a failed check is
// the answer the operator asked for, not a fault, so it must not cool a member
// down, bump the channel consecutive counter, or nudge the error rate. Cooling
// a production channel because someone pressed 试调 would be a self-inflicted
// outage, and it would lock the operator out of retrying that same row for the
// length of the cooldown.
func (s *Service) recordMemberFailure(req Request, memberID, channelID int64, model string, cooldown time.Duration, category string) {
	if req.Probe || req.Diagnostic {
		return
	}
	if !s.faultProtectionEnabled.Load() {
		return
	}
	if err := s.db.RouteMember.RecordFailure(memberID, s.now(), cooldown, category); err != nil {
		log.Printf("proxy: record failure member_id=%d: %v", memberID, err)
	}
	s.recordChannelFailure(channelID)
	s.observeError(channelID, model)
}

// transportPenalty implements the jitter exemption for transport failures
// (connection refused, TLS, timeouts): the FIRST failure of a consecutive
// streak earns no member cooldown, while a repeat inside the same streak
// (no success in between) earns the full one. The error-aware score already
// deprioritizes the channel from the first failure on.
func (s *Service) transportPenalty(memberID int64, base time.Duration) time.Duration {
	s.transportMu.Lock()
	defer s.transportMu.Unlock()
	if s.transportFails[memberID] <= 0 {
		return 0
	}
	return base
}

// observeTransportFailure advances the member's consecutive transport-failure
// streak (cleared by resetTransportFails on a successful relay).
func (s *Service) observeTransportFailure(memberID int64) {
	s.transportMu.Lock()
	defer s.transportMu.Unlock()
	if s.transportFails == nil {
		s.transportFails = make(map[int64]int)
	}
	s.transportFails[memberID]++
}

// resetTransportFails clears the member's consecutive transport-failure streak
// after a successful relay.
func (s *Service) resetTransportFails(memberID int64) {
	s.transportMu.Lock()
	defer s.transportMu.Unlock()
	delete(s.transportFails, memberID)
}

// recordChannelFailure increments the channel consecutive-failure counter and
// auto-disables the channel once the threshold is reached.
func (s *Service) recordChannelFailure(channelID int64) {
	threshold := int(s.autoDisableThreshold.Load())
	if threshold <= 0 || channelID <= 0 {
		return
	}
	count, err := s.db.Channel.RecordRelayFailure(channelID)
	if err != nil {
		log.Printf("proxy: channel relay failure channel_id=%d: %v", channelID, err)
		return
	}
	if count >= threshold {
		transitioned, err := s.db.Channel.AutoDisable(channelID)
		if err != nil {
			log.Printf("proxy: auto disable channel_id=%d: %v", channelID, err)
		} else if !transitioned {
			// Another request already disabled this channel (or it was parked by
			// its usage limit / disabled by hand). Do not fire a duplicate
			// "auto disabled" alert.
			log.Printf("proxy: channel_id=%d reached %d consecutive failures but is no longer enabled; skip alert", channelID, count)
		} else if notifier := s.notifier.Load(); notifier != nil {
			name := ""
			if ch, err := s.db.Channel.GetByID(channelID); err == nil && ch != nil {
				name = ch.Name
			}
			notifier.Notify(context.Background(), webhook.ChannelDisabled, channelID, name,
				fmt.Sprintf("%d consecutive failures", count))
			// Request-failure alert through the full matrix (bark/serverchan/
			// telegram/smtp too, not just the legacy webhook URL).
			notifier.SendAlert(context.Background(), webhook.AlertWarning, "请求失败告警",
				fmt.Sprintf("渠道 #%d (%s) 连续 %d 次失败，已自动禁用。", channelID, name, count))
		}
	}
}

// recordMemberSuccess resets the channel consecutive-failure counter.
func (s *Service) recordMemberSuccess(channelID int64) {
	if channelID <= 0 {
		return
	}
	if err := s.db.Channel.RecordRelaySuccess(channelID); err != nil {
		log.Printf("proxy: channel relay success channel_id=%d: %v", channelID, err)
	}
}

// recordAttempt writes one attempt row. keyFP/keyID describe the upstream
// credential that served it (empty/0 when the attempt failed before reaching a
// key): the fingerprint identifies the key material, the id names the row the
// console shows. The secret itself is never passed here.
// markRealCall records the moment the upstream last received a request on this
// channel — the clock a site's "no call for N days" ban counts against, and the
// input the keepalive scheduler reads.
//
// It is called from recordAttempt, the one place every attempt passes through,
// so client traffic, model probes and keepalives all feed one clock with no
// per-path wiring to forget. An HTTP status is the test for "it arrived": a
// transport failure (no status) never reached the upstream, while a 429 arrived
// just as much as a 200 did.
//
// The write is throttled per channel in memory: the window is measured in days,
// and one UPDATE per attempt would serialise SQLite's single writer for a value
// a minute-old row already answers.
func (s *Service) markRealCall(channelID int64, at time.Time) {
	if channelID <= 0 || s.db == nil {
		return
	}
	s.realCallMu.Lock()
	if s.lastRealCallAt == nil {
		s.lastRealCallAt = make(map[int64]time.Time)
	}
	if last, ok := s.lastRealCallAt[channelID]; ok && at.Sub(last) < realCallMarkInterval {
		s.realCallMu.Unlock()
		return
	}
	s.lastRealCallAt[channelID] = at
	s.realCallMu.Unlock()

	if err := s.db.Channel.MarkRealCall(channelID, at); err != nil {
		log.Printf("proxy: mark real call channel=%d: %v", channelID, err)
	}
}

// realCallMarkInterval is how stale the recorded clock may be. A minute keeps a
// 15-day window exact while collapsing a burst of traffic into a single write.
const realCallMarkInterval = time.Minute

func (s *Service) recordAttempt(req Request, candidate domain.RoutingCandidate, attempt int, result *relay.Result, category string, keyFP string, keyID int64) {
	// The idle clock starts here, before the probe early-return below: a probe is
	// synthetic to us but it is a real request to the site, and it resets the
	// same counter a client request would.
	if result != nil && result.StatusCode > 0 {
		s.markRealCall(candidate.Channel.ID, s.now())
	}
	// Probes are synthetic; logging them would flood the proxy log with
	// traffic no client asked for. Their outcome lives in probe_results.
	if req.Probe {
		return
	}
	status := result.StatusCode
	if status == 0 && result.Err != nil {
		status = http.StatusBadGateway
	} else if status == 0 {
		status = http.StatusOK
	}
	errorBrief := ""
	if result.Err != nil || isRetryableStatus(result.StatusCode) || category == "refresh_retry" {
		errorBrief = category
	}
	logID, err := s.db.ProxyLog.Insert(&domain.ProxyLog{
		RequestID: req.RequestID,
		ChannelID: candidate.Channel.ID,
		RouteID:   candidate.Member.RouteID,
		MemberID:  candidate.Member.ID,
		CompletionOutcome: func() string {
			if result.Err != nil || status < 200 || status >= 300 {
				return "failed"
			}
			return "pending"
		}(),
		RequestKind: func() string {
			if req.Diagnostic {
				return "diagnostic"
			}
			return "traffic"
		}(),
		Model:                 req.Model,
		UpstreamModel:         req.UpstreamModel,
		UpstreamURL:           req.UpstreamURLActual,
		Status:                status,
		LatencyMs:             result.LatencyMs,
		Attempt:               attempt,
		KeyRetries:            req.KeyRetries,
		ErrorBrief:            errorBrief,
		ErrorDetail:           attemptErrorDetail(result),
		DownstreamKeyID:       req.DownstreamKeyID,
		PromptTokens:          req.PromptTokens,
		CompletionTokens:      req.CompletionTokens,
		TotalTokens:           req.TotalTokens,
		Stream:                req.Stream,
		Path:                  req.OpenAIPath,
		SessionKey:            req.SessionKey,
		ReasoningEffort:       req.ReasoningEffort,
		MappedReasoningEffort: req.MappedReasoningEffort,
		KeyFingerprint:        keyFP,
		UpstreamKeyID:         keyID,
		UpstreamRequestID:     upstreamRequestID(result),
	})
	if err != nil {
		log.Printf("proxy: record attempt request_id=%s channel_id=%d attempt=%d: %v", req.RequestID, candidate.Channel.ID, attempt, err)
	}
	// Fold this request's earlier attempts into the row just written: the
	// console lists one entry per request instead of one per channel tried, and
	// reads the folded rows back as the failover chain. Best-effort — losing the
	// merge costs a duplicate-looking list, not the request's record.
	if err == nil {
		if mergeErr := s.db.ProxyLog.MarkSuperseded(req.RequestID, logID); mergeErr != nil {
			log.Printf("proxy: merge attempts request_id=%s keep_id=%d: %v", req.RequestID, logID, mergeErr)
		}
	}
	result.AttemptLogID = logID
	// Live-trace failover chain: finalize this round's entry so the console
	// shows A✗ → B✗ → C instead of only the current channel.
	if observer := s.liveTraceObserver.Load(); observer != nil && req.RequestID != "" {
		ok := result.Err == nil && result.StatusCode >= 200 && result.StatusCode < 300
		(*observer).RoundOutcome(req.RequestID, attempt, candidate.Channel.Name, ok, category)
	}
}

// attemptErrorDetail extracts a short excerpt of what the upstream actually
// returned for a failed attempt — the error body text for HTTP failures, or
// the transport error string when nothing arrived. Successes and live stream
// bodies are left untouched (only non-2xx bodies are buffered, so reading
// them is safe).
func attemptErrorDetail(result *relay.Result) string {
	if result == nil {
		return ""
	}
	var text string
	switch {
	case result.Err != nil:
		text = result.Err.Error()
	case result.StatusCode >= 400 && result.Body != nil:
		text = modelNotFoundText(result)
	default:
		return ""
	}
	text = strings.TrimSpace(text)
	if len(text) > 600 {
		text = text[:600]
		for len(text) > 0 && !utf8.ValidString(text) {
			text = text[:len(text)-1]
		}
	}
	return text
}

// RecordUsage persists metered tokens for a completed relay response.
func (s *Service) RecordUsage(req Request, channelID int64, status int, tokens usage.Tokens) {
	// Stable-first promotion: successful traffic on a grayscale channel counts
	// toward graduation; the store clears the mark when the threshold is met
	// with no consecutive failures.
	if status >= 200 && status < 300 {
		modelGrayHandled := false
		if req.RouteID > 0 && s.db != nil && s.db.Route != nil {
			if route, err := s.db.Route.GetByID(req.RouteID); err != nil {
				log.Printf("proxy: model gray lookup route=%d: %v", req.RouteID, err)
			} else if route != nil && route.StableFirst != nil {
				modelGrayHandled = true
				if *route.StableFirst && req.GrayAttempt {
					threshold := int(s.grayPromoteRequests.Load())
					if route.StableFirstPromoteRequests != nil {
						threshold = *route.StableFirstPromoteRequests
					}
					if promoted, err := s.db.Route.RecordGraySuccess(req.RouteID, threshold); err != nil {
						log.Printf("proxy: model gray success route=%d: %v", req.RouteID, err)
					} else if promoted {
						log.Printf("proxy: model route %d promoted from stable-first grayscale", req.RouteID)
					}
				}
			}
		}
		if !modelGrayHandled {
			if threshold := int(s.grayPromoteRequests.Load()); threshold > 0 && s.db != nil && s.db.Channel != nil {
				if promoted, err := s.db.Channel.RecordGraySuccess(channelID, threshold); err != nil {
					log.Printf("proxy: gray success channel_id=%d: %v", channelID, err)
				} else if promoted {
					log.Printf("proxy: channel %d promoted from stable-first grayscale", channelID)
				}
			}
		}
	}
	total := tokens.TotalTokens
	if total <= 0 {
		total = tokens.PromptTokens + tokens.CompletionTokens
	}
	if s.db == nil {
		return
	}
	// Missing usage cannot suppress a successful fixed fee. Failed responses
	// without measured usage never incur a call charge. Keep zero token quotas.
	if total <= 0 && (!tokens.Valid() && (status < 200 || status >= 300)) {
		return
	}
	// Billing: local unit prices × model ratio, computed and persisted at
	// record time so bills are stable even if prices are edited later.
	record := &domain.UsageRecord{
		UserID:              req.UserID,
		RequestID:           req.RequestID,
		DownstreamKeyID:     req.DownstreamKeyID,
		ChannelID:           channelID,
		Model:               req.Model,
		Path:                req.OpenAIPath,
		Stream:              req.Stream,
		PromptTokens:        tokens.PromptTokens,
		CompletionTokens:    tokens.CompletionTokens,
		TotalTokens:         total,
		CacheReadTokens:     tokens.CacheReadTokens,
		CacheCreationTokens: tokens.CacheCreationTokens,
		Status:              status,
	}
	// Tenant group for group-quota accrual (same transaction).
	if req.DownstreamKeyID > 0 && s.db.DownstreamKey != nil {
		if key, err := s.db.DownstreamKey.GetByID(req.DownstreamKeyID); err == nil && key != nil {
			record.GroupName = key.GroupName
		}
	}
	record.Cost, record.BillingStatus, record.BillingEvidence = s.billingDecision(req, tokens)
	// Usage row, downstream-key quota increment, and proxy-log token backfill
	// commit in one transaction (store.RecordRelayUsage), so a partial failure
	// can never leave metered usage without its quota charge.
	if err := s.db.RecordRelayUsage(record, req.DownstreamKeyID); err != nil {
		log.Printf("proxy: record usage request_id=%s: %v", req.RequestID, err)
	}
}

func (s *Service) billingCost(req Request, tokens usage.Tokens) float64 {
	cost, _, _ := s.billingDecision(req, tokens)
	return cost
}

func (s *Service) billingDecision(req Request, tokens usage.Tokens) (float64, string, string) {
	if s.db == nil {
		return 0, "calculation_error", ""
	}
	var layer domain.PriceLayer
	var priced bool
	if req.BillingSnapshot == nil {
		layer, priced = s.priceLayer(req)
	}
	ratio, at := 1.0, time.Now()
	if req.BillingSnapshot != nil {
		layer, ratio, at = req.BillingSnapshot.Layer, req.BillingSnapshot.Ratio, req.BillingSnapshot.At
		priced = layer.Priced()
	} else if s.db.ModelRatio != nil {
		if value, err := s.db.ModelRatio.GetRatio(req.Model); err == nil {
			ratio = value
		}
	}
	if !priced {
		return 0, "unpriced", ""
	}
	input := tokens.BillingInputTokens()
	rates := layer.Rates(input, at)
	ordinary := max(input-max(tokens.CacheCreationTokens, 0), 0)
	cost, valid := domain.DecimalCharge(rates, ordinary, tokens.CompletionTokens, tokens.CacheReadTokens, tokens.CacheCreationTokens, ratio)
	status := "settled"
	if !valid {
		cost, status = 0, "calculation_error"
	} else if layer.State == "free" {
		status = "explicitly_free"
	} else if layer.State == "explicit" && layer.Mode != "request" && ((tokens.CacheReadTokens > 0 && !layer.CachePresent && len(layer.Tiers) == 0) || (tokens.CacheCreationTokens > 0 && layer.CacheWrite == nil)) {
		cost, status = 0, "price_missing"
	} else if tokens.Estimated {
		status = "estimated"
	} else if !tokens.Valid() && rates.PerRequest == 0 {
		status = "usage_missing"
	}
	evidence, _ := json.Marshal(map[string]any{"owner": layer.Owner, "revision": layer.Revision, "source": layer.Source, "quote_id": layer.QuoteID, "rule_state": layer.State, "rates": rates, "ratio": ratio, "evaluated_at": at, "usage_source": tokens.Source(), "ordinary_input_tokens": ordinary, "cache_read_tokens": tokens.CacheReadTokens, "cache_write_tokens": tokens.CacheCreationTokens})
	return cost, status, string(evidence)
}

// Explicit rules freeze when the serving member is chosen. Legacy rules keep
// their historical finish-time behavior until the operator replaces them.
func (s *Service) freezeBilling(req Request) *BillingSnapshot {
	layer, _ := s.priceLayer(req)
	if layer.State == "legacy" {
		return nil
	}
	ratio := 1.0
	if r, err := s.db.ModelRatio.GetRatio(req.Model); err == nil {
		ratio = r
	}
	return &BillingSnapshot{Layer: layer, Ratio: ratio, At: time.Now()}
}

// priceLayer resolves the price layer in force for a request: the member that
// served it, else the model's own metadata.
//
// A layer that cannot be read is logged and skipped rather than fatal. The
// second return value answers "is anything priced here", which is deliberately
// NOT the same as "are the flat columns non-zero" — see billingCost.
func (s *Service) priceLayer(req Request) (domain.PriceLayer, bool) {
	if s.db.ModelMetadata == nil {
		return domain.PriceLayer{}, false
	}
	upstream := req.UpstreamModel
	// Internal callers may only carry the member id. Public relay callbacks
	// pass the actual attempt model, avoiding this extra lookup on that path.
	if upstream == "" && req.MemberID > 0 && s.db.RouteMember != nil {
		if member, err := s.db.RouteMember.GetByID(req.MemberID); err == nil && member != nil {
			var routeMapping string
			if s.db.Route != nil {
				if route, err := s.db.Route.GetByID(member.RouteID); err == nil && route != nil {
					routeMapping = route.MappingJSON
				}
			}
			upstream = domain.ResolveUpstreamModel(req.Model, member.MappingJSON, routeMapping)
		}
	}
	layer, priced, err := s.db.ResolveBillingLayer(req.Model, upstream, req.MemberID)
	if err != nil {
		log.Printf("proxy: model prices model=%s: %v", req.Model, err)
	}
	return layer, priced
}

// RecordStreamFailure marks the member that served a stream as failed after the
// upstream connection broke mid-stream. The partial response is already on the
// wire, so the current request cannot be retried, but cooling the member down
// makes the next request fail over to a healthier channel.
func (s *Service) RecordStreamFailure(memberID int64) {
	if !s.faultProtectionEnabled.Load() {
		return
	}
	cooldown := time.Duration(s.cooldownNs.Load())
	if err := s.db.RouteMember.RecordFailure(memberID, s.now(), cooldown, "stream_interrupted"); err != nil {
		log.Printf("proxy: record stream failure member_id=%d: %v", memberID, err)
	}
}
