// Package alerts evaluates configurable alert rules (metric/operator/
// threshold/window/sustained) on a fixed tick and delivers fired alerts
// through the webhook notifier (webhook/bark/serverchan/telegram/smtp).
package alerts

import (
	"context"
	"fmt"
	"log"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/lan/meta-gateway/internal/domain"
	"github.com/lan/meta-gateway/internal/store"
	"github.com/lan/meta-gateway/internal/webhook"
)

// TickInterval is the rule evaluation cadence.
const TickInterval = 60 * time.Second

// Supported metrics (all computed from tables the gateway already maintains).
const (
	MetricChannelAvailability = "channel_availability" // min per-channel availability (0..1) over window
	MetricRequestFailRate     = "request_fail_rate"    // failed requests / total over window (0..1)
	MetricChannelError        = "channel_error"        // 1 when any channel's latest probe failed
	MetricErrorRate           = "error_rate"           // alias of request_fail_rate
	// Model-change gauges from the upstream-diff ledger. Pending removals
	// with impacted routes are the ones actively breaking or about to break
	// routing; candidate-list churn stays silent unless a rule asks for it.
	MetricModelChangeRemoved = "model_change_removed"
	MetricModelChangeRoutes  = "model_change_affected_routes"
)

// MetricDescriptions documents each metric for the admin UI.
var MetricDescriptions = map[string]string{
	MetricChannelAvailability: "lowest channel availability over the window (0..1, from health probes)",
	MetricRequestFailRate:     "share of relay requests that failed over the window (0..1, from proxy logs)",
	MetricChannelError:        "1 when any enabled channel's latest probe failed, else 0",
	MetricErrorRate:           "alias of request_fail_rate",
	MetricModelChangeRemoved:  "count of pending suspected removals from upstream model syncs",
	MetricModelChangeRoutes:   "count of routes impacted by pending suspected removals",
}

// Operator semantics.
var validOperators = map[string]bool{
	"gt": true, "gte": true, "lt": true, "lte": true, "eq": true, "neq": true,
}

// delivery is the subset of the webhook notifier the evaluator needs.
type delivery interface {
	SendAlert(ctx context.Context, level webhook.AlertLevel, title, message string) bool
}

// Service evaluates alert rules on a tick.
type Service struct {
	db       *store.DB
	notifier delivery
	now      func() time.Time

	mu sync.Mutex
	// sustainedSince tracks per-rule first-tick time of the firing condition.
	sustainedSince map[int64]time.Time
	// lastFiredAt tracks per-rule cooldown expiry.
	lastFiredAt map[int64]time.Time
}

// New creates the evaluator. notifier may be nil (rules still evaluate, but
// alerts are dropped).
func New(db *store.DB, notifier delivery) *Service {
	return &Service{
		db:             db,
		notifier:       notifier,
		now:            time.Now,
		sustainedSince: make(map[int64]time.Time),
		lastFiredAt:    make(map[int64]time.Time),
	}
}

// Tick evaluates all enabled rules once. Callers run it on a fixed cadence.
func (s *Service) Tick(ctx context.Context) {
	rules, err := s.db.AlertRule.ListEnabled()
	if err != nil {
		log.Printf("alerts: list rules: %v", err)
		return
	}
	if len(rules) == 0 {
		return
	}
	metrics := s.computeMetrics(ctx, rules)
	now := s.now()

	s.mu.Lock()
	defer s.mu.Unlock()
	for _, rule := range rules {
		value, ok := metrics[rule.Metric]
		if !ok {
			continue
		}
		if !evalOperator(rule.Operator, value, rule.Threshold) {
			delete(s.sustainedSince, rule.ID)
			continue
		}
		// Condition holds this tick: track its first-tick for sustained gating.
		start, exists := s.sustainedSince[rule.ID]
		if !exists {
			s.sustainedSince[rule.ID] = now
			start = now
		}
		sustained := time.Duration(rule.SustainedSeconds) * time.Second
		if now.Sub(start) < sustained {
			continue
		}
		// Sustained reached: respect the per-rule cooldown.
		if last, fired := s.lastFiredAt[rule.ID]; fired && now.Sub(last) < time.Duration(rule.CooldownSeconds)*time.Second {
			continue
		}
		s.lastFiredAt[rule.ID] = now
		if s.notifier != nil {
			s.notifier.SendAlert(ctx, webhook.AlertLevel(rule.Level), fmt.Sprintf("告警规则: %s", rule.Name), s.alertMessage(rule, value))
		}
		log.Printf("alerts: rule %q fired metric=%s value=%.3f threshold=%s %.3f", rule.Name, rule.Metric, value, rule.Operator, rule.Threshold)
	}
}

// Run loops Tick every TickInterval until ctx is cancelled.
func (s *Service) Run(ctx context.Context) {
	ticker := time.NewTicker(TickInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.Tick(ctx)
		}
	}
}

// computeMetrics gathers every metric referenced by the enabled rules.
func (s *Service) computeMetrics(ctx context.Context, rules []store.AlertRule) map[string]float64 {
	out := make(map[string]float64, 4)
	want := func(name string) bool {
		for _, r := range rules {
			if r.Metric == name {
				return true
			}
		}
		return false
	}
	if want(MetricChannelAvailability) {
		out[MetricChannelAvailability] = s.computeMinAvailability(rules)
	}
	if want(MetricRequestFailRate) || want(MetricErrorRate) {
		out[MetricRequestFailRate] = s.computeRequestFailRate(rules)
		out[MetricErrorRate] = out[MetricRequestFailRate]
	}
	if want(MetricChannelError) {
		out[MetricChannelError] = s.computeChannelError()
	}
	if want(MetricModelChangeRemoved) || want(MetricModelChangeRoutes) {
		changes, err := s.db.ModelChanges()
		if err != nil {
			log.Printf("alerts: model change metrics: %v", err)
		} else {
			out[MetricModelChangeRemoved] = float64(changes.Summary.Removed)
			out[MetricModelChangeRoutes] = float64(changes.Summary.AffectedRoutes)
		}
	}
	return out
}

// computeMinAvailability returns the lowest per-channel availability over the
// rule's window (default 24h); 1 when no probes exist.
func (s *Service) computeMinAvailability(rules []store.AlertRule) float64 {
	window := 24 * time.Hour
	for _, r := range rules {
		if r.Metric == MetricChannelAvailability && r.WindowSeconds > 0 {
			window = time.Duration(r.WindowSeconds) * time.Second
			break
		}
	}
	summaries, err := s.db.HealthHistory.Summaries(s.now().Add(-window))
	if err != nil || len(summaries) == 0 {
		return 1
	}
	min := 1.0
	for _, sum := range summaries {
		if sum.Availability < min {
			min = sum.Availability
		}
	}
	return min
}

// computeRequestFailRate returns failed/total relay requests over the window.
func (s *Service) computeRequestFailRate(rules []store.AlertRule) float64 {
	window := time.Hour
	for _, r := range rules {
		if (r.Metric == MetricRequestFailRate || r.Metric == MetricErrorRate) && r.WindowSeconds > 0 {
			window = time.Duration(r.WindowSeconds) * time.Second
			break
		}
	}
	since := s.now().Add(-window)
	total, failed := s.db.ProxyLog.FailRate(since)
	if total == 0 {
		return 0
	}
	return float64(failed) / float64(total)
}

// computeChannelError reports 1 when any enabled channel's latest probe
// failed (probe error present and not the probe_slow verdict).
func (s *Service) computeChannelError() float64 {
	rows, err := s.db.Query(`SELECT last_probe_error FROM channels WHERE status = 'enabled' AND last_probe_error <> ''`)
	if err != nil {
		return 0
	}
	defer rows.Close()
	for rows.Next() {
		var verdict string
		if err := rows.Scan(&verdict); err != nil {
			continue
		}
		if verdict != domain.CategoryProbeSlow {
			return 1
		}
	}
	return 0
}

// maxDetailItems caps each detail list so a noisy incident still fits in one
// Telegram / Bark message.
const maxDetailItems = 10

// alertMessage renders a fired rule together with the context an operator
// needs to recognise the failure: which channels are involved, how bad it is
// and what is affected. Without this the notification is just a number.
func (s *Service) alertMessage(rule store.AlertRule, value float64) string {
	msg := fmt.Sprintf("规则 %q 触发: %s = %.3f (阈值 %s %.3f)", rule.Name, rule.Metric, value, rule.Operator, rule.Threshold)
	detail := s.ruleDetail(rule)
	if detail == "" {
		return msg
	}
	return msg + "\n" + detail
}

// ruleDetail builds the per-metric context lines for a fired rule.
func (s *Service) ruleDetail(rule store.AlertRule) string {
	switch rule.Metric {
	case MetricChannelError:
		return s.channelErrorDetail()
	case MetricChannelAvailability:
		return s.lowAvailabilityDetail(rule)
	case MetricRequestFailRate, MetricErrorRate:
		return s.failRateDetail(rule)
	case MetricModelChangeRemoved, MetricModelChangeRoutes:
		return s.modelChangeDetail()
	}
	return ""
}

// detailBlock joins lines into a bulleted block, capping the list so one very
// broken metric cannot blow past the webhook message limit.
func detailBlock(header string, lines []string) string {
	if len(lines) == 0 {
		return ""
	}
	extra := 0
	if len(lines) > maxDetailItems {
		extra = len(lines) - maxDetailItems
		lines = lines[:maxDetailItems]
	}
	out := header + ":\n- " + strings.Join(lines, "\n- ")
	if extra > 0 {
		out += fmt.Sprintf("\n- …另有 %d 项", extra)
	}
	return out
}

func (s *Service) channelNames() map[int64]string {
	names := map[int64]string{}
	channels, err := s.db.Channel.List()
	if err != nil {
		return names
	}
	for _, ch := range channels {
		names[ch.ID] = ch.Name
	}
	return names
}

// channelErrorDetail lists the enabled channels whose latest probe failed,
// including the failure category and when it was last probed.
func (s *Service) channelErrorDetail() string {
	rows, err := s.db.Query(
		`SELECT id, name, COALESCE(last_probe_error, ''), COALESCE(last_probe_at, '')
		 FROM channels
		 WHERE status = 'enabled' AND last_probe_error <> '' AND last_probe_error <> ?
		 ORDER BY id`, domain.CategoryProbeSlow)
	if err != nil {
		return ""
	}
	defer rows.Close()
	var lines []string
	for rows.Next() {
		var id int64
		var name, verdict, at string
		if err := rows.Scan(&id, &name, &verdict, &at); err != nil {
			continue
		}
		line := fmt.Sprintf("渠道 #%d %s: 探测失败 (%s)", id, name, verdict)
		if t, err := time.Parse(time.RFC3339Nano, at); err == nil {
			line += "，最近探测 " + t.UTC().Format("01-02 15:04 MST")
		}
		lines = append(lines, line)
	}
	return detailBlock("失败渠道", lines)
}

// lowAvailabilityDetail lists the channels with the lowest probe availability
// over the rule's window.
func (s *Service) lowAvailabilityDetail(rule store.AlertRule) string {
	window := 24 * time.Hour
	if rule.WindowSeconds > 0 {
		window = time.Duration(rule.WindowSeconds) * time.Second
	}
	summaries, err := s.db.HealthHistory.Summaries(s.now().Add(-window))
	if err != nil || len(summaries) == 0 {
		return ""
	}
	sort.Slice(summaries, func(i, j int) bool {
		if summaries[i].Availability != summaries[j].Availability {
			return summaries[i].Availability < summaries[j].Availability
		}
		return summaries[i].ChannelID < summaries[j].ChannelID
	})
	names := s.channelNames()
	var lines []string
	for _, sum := range summaries {
		if sum.Availability >= rule.Threshold && len(lines) > 0 {
			break
		}
		name := names[sum.ChannelID]
		lines = append(lines, fmt.Sprintf("渠道 #%d %s: 可用性 %.1f%% (%d/%d 次探测成功)",
			sum.ChannelID, name, sum.Availability*100, sum.OK, sum.Total))
	}
	return detailBlock(fmt.Sprintf("可用性最低的渠道 (窗口 %s)", humanWindow(window)), lines)
}

// failRateDetail shows the request/failure counts behind request_fail_rate
// plus the channels and error kinds that produced the failures.
func (s *Service) failRateDetail(rule store.AlertRule) string {
	window := time.Hour
	if rule.WindowSeconds > 0 {
		window = time.Duration(rule.WindowSeconds) * time.Second
	}
	since := s.now().Add(-window)
	total, failed := s.db.ProxyLog.FailRate(since)
	if total == 0 {
		return ""
	}
	lines := []string{fmt.Sprintf("窗口内请求 %d 次，失败 %d 次", total, failed)}
	if top, err := s.db.ProxyLog.TopFailingChannels(since, 5); err == nil {
		for _, st := range top {
			label := fmt.Sprintf("#%d", st.ChannelID)
			if st.ChannelName != "" {
				label += " " + st.ChannelName
			}
			lines = append(lines, fmt.Sprintf("失败最多的渠道: %s (%d 次)", label, st.Failed))
		}
	}
	if briefs, err := s.db.ProxyLog.TopFailBriefs(since, 3); err == nil {
		for _, b := range briefs {
			lines = append(lines, fmt.Sprintf("常见错误: %s (%d 次)", b.Brief, b.Count))
		}
	}
	return detailBlock(fmt.Sprintf("失败概况 (窗口 %s)", humanWindow(window)), lines)
}

// modelChangeDetail lists the pending upstream removals that triggered the
// model_change_* gauges, with the routes they would break.
func (s *Service) modelChangeDetail() string {
	changes, err := s.db.ModelChanges()
	if err != nil {
		return ""
	}
	var lines []string
	for _, it := range changes.Items {
		if it.Kind != "removed" || it.Status != "pending" {
			continue
		}
		label := fmt.Sprintf("#%d", it.ChannelID)
		if it.ChannelName != "" {
			label += " " + it.ChannelName
		}
		line := fmt.Sprintf("渠道 %s: 模型 %s 已消失", label, it.ModelName)
		if len(it.Members) > 0 {
			routes := make([]string, 0, len(it.Members))
			for _, m := range it.Members {
				routes = append(routes, m.RouteName)
			}
			line += fmt.Sprintf("，影响路由: %s", strings.Join(routes, ", "))
		}
		lines = append(lines, line)
	}
	return detailBlock("待确认移除的模型", lines)
}

func humanWindow(d time.Duration) string {
	switch {
	case d%time.Hour == 0 && d >= time.Hour:
		return fmt.Sprintf("%dh", int(d/time.Hour))
	case d%time.Minute == 0:
		return fmt.Sprintf("%dm", int(d/time.Minute))
	default:
		return d.String()
	}
}

// evalOperator compares value to threshold.
func evalOperator(op string, value, threshold float64) bool {
	switch op {
	case "gt":
		return value > threshold
	case "gte":
		return value >= threshold
	case "lt":
		return value < threshold
	case "lte":
		return value <= threshold
	case "eq":
		return value == threshold
	case "neq":
		return value != threshold
	}
	return false
}

// ValidateRule checks a rule's fields and normalizes them (mirrors the admin
// endpoint validation so the UI gets the same errors).
func ValidateRule(r *store.AlertRule) error {
	if r.Name == "" {
		return fmt.Errorf("name is required")
	}
	if _, ok := MetricDescriptions[r.Metric]; !ok {
		return fmt.Errorf("unknown metric %q (supported: %s)", r.Metric, sortedMetricNames())
	}
	if !validOperators[r.Operator] {
		return fmt.Errorf("unknown operator %q (supported: gt/gte/lt/lte/eq/neq)", r.Operator)
	}
	if r.WindowSeconds <= 0 {
		r.WindowSeconds = 3600
	}
	if r.WindowSeconds > 24*3600*30 {
		return fmt.Errorf("window_seconds too large (max 30 days)")
	}
	return nil
}

func sortedMetricNames() string {
	names := make([]string, 0, len(MetricDescriptions))
	for name := range MetricDescriptions {
		names = append(names, name)
	}
	sort.Strings(names)
	out := ""
	for i, name := range names {
		if i > 0 {
			out += ", "
		}
		out += name
	}
	return out
}
