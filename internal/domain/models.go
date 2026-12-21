package domain

import (
	"encoding/json"
	"regexp"
	"strings"
	"time"
)

// Entity status values.
const (
	StatusEnabled  = "enabled"
	StatusDisabled = "disabled"
	// StatusAutoDisabled marks a channel that hit the consecutive-failure
	// threshold; it is excluded from routing until manually or probe-recovered.
	StatusAutoDisabled = "auto_disabled"
)

// Channel health is the business/service dimension. It must not be used as a
// synonym for network reachability: a reachable upstream can still have a
// failed model probe or degraded route members.
const (
	HealthStateDisabled  = "disabled"
	HealthStateUnhealthy = "unhealthy"
	HealthStateDegraded  = "degraded"
	HealthStateHealthy   = "healthy"
	HealthStateUnknown   = "unknown"
)

// Connectivity is the network-layer dimension recorded by the explicit Ping
// check. Unknown means that no Ping result has been recorded yet.
const (
	ConnectivityStateUnknown     = "unknown"
	ConnectivityStateReachable   = "reachable"
	ConnectivityStateUnreachable = "unreachable"
)

// Account is the credential-layer dimension: access_token/session identity
// probes. It is deliberately separate from HealthState (business probe) and
// ConnectivityState (network ping) so one failing layer never masks another.
const (
	AccountStateUnknown     = "unknown"
	AccountStateOK          = "ok"
	AccountStateInvalid     = "invalid" // 401: token expired/revoked
	AccountStateBanned      = "banned"  // 403: account suspended upstream
	AccountStateRateLimited = "rate_limited"
	AccountStateFailed      = "failed" // any other probe failure
)

// Probe failure categories shared across every probe source. Keeping them in
// one place prevents each package from inventing its own spellings; stored
// verbatim into last_probe_error / last_account_probe_error / health verdicts.
const (
	CategoryUpstreamUnauthorized  = "upstream_unauthorized"     // api_key 401/403
	CategoryUserTokenNotForModels = "user_token_not_for_models" // access_token cannot call /v1/models
	CategoryCredentialUnavailable = "credential_unavailable"
	CategoryInvalidBaseURL        = "invalid_base_url"
	CategoryAccountBanned         = "account_banned" // 403 on account probe
	CategoryRateLimited           = "rate_limited"   // 429
	CategoryUpstreamFailure       = "upstream_failure"
	CategoryProbeSlow             = "probe_slow" // non-error verdict: latency above threshold
)

// Probe history kinds (channel_health_history.kind).
const (
	ProbeKindPing    = "ping"
	ProbeKindProbe   = "probe"
	ProbeKindAccount = "account"
)

// ---------------------------------------------------------------------------
// Site
// ---------------------------------------------------------------------------

// Site represents an upstream API provider.
type Site struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	BaseURL  string `json:"base_url"`
	Platform string `json:"platform"`
	Status   string `json:"status"`
	// SiteNewsEnabled controls whether the site's public notice board is polled.
	// It defaults to on and is turned off when the site's last connection is
	// deleted (or by the operator in the console).
	SiteNewsEnabled bool      `json:"site_news_enabled"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`

	// External probe source: the site's own public probe data (an Uptime Kuma
	// status page) and/or its public price table (New-API /api/pricing), so
	// availability can be observed without spending upstream tokens.
	// Kind is "uptime_kuma" | "newapi"; empty means "not probed".
	// Config carries source-specific JSON (slug, excluded monitors, price unit).
	ProbeSourceKind string `json:"probe_source_kind,omitempty"`
	ProbeSourceURL  string `json:"probe_source_url,omitempty"`
	// ProbeAuto marks a site that wants its source derived from the platform
	// (new-api -> /api/pricing, sub2api -> the public-transit discovery) instead
	// of a hand-typed URL. A custom ProbeSourceURL always wins when present.
	ProbeAuto          bool       `json:"probe_auto"`
	ProbeSourceConfig  string     `json:"probe_source_config,omitempty"`
	ProbeSourceEnabled bool       `json:"probe_source_enabled"`
	ProbeLastRunAt     *time.Time `json:"probe_last_run_at,omitempty"`
	ProbeLastError     string     `json:"probe_last_error,omitempty"`

	// CallPolicy is how this site wants automated traffic to look (the channel
	// can override it). See domain.CallPolicy.
	CallPolicy string `json:"call_policy,omitempty"`
	// The keepalive window. It lives on the site because the ban is "no call for
	// N days" and N is the site's rule (15 days here, 30 there), not the
	// channel's; a channel only overrides the switch and the window when its
	// account differs.
	KeepaliveEnabled          bool   `json:"keepalive_enabled"`
	KeepaliveIdleDays         int    `json:"keepalive_idle_days,omitempty"`
	KeepaliveSafetyMarginDays int    `json:"keepalive_safety_margin_days,omitempty"`
	KeepaliveModel            string `json:"keepalive_model,omitempty"`
	KeepalivePrompt           string `json:"keepalive_prompt,omitempty"`
	KeepaliveMaxTokens        int    `json:"keepalive_max_tokens,omitempty"`
	KeepaliveDailyCap         int    `json:"keepalive_daily_cap,omitempty"`
	KeepaliveQuietHours       string `json:"keepalive_quiet_hours,omitempty"`
}

// ---------------------------------------------------------------------------
// Credential
// ---------------------------------------------------------------------------

// Credential holds encrypted secrets for a site.
type Credential struct {
	ID     int64  `json:"id"`
	SiteID int64  `json:"site_id"`
	Kind   string `json:"kind"` // api_key | session | access_token | password
	// AuthMode selects how account-facing requests authenticate. Empty/legacy
	// rows are treated as access_token for backward compatibility.
	AuthMode          string `json:"auth_mode,omitempty"` // access_token | cookie | auto
	SecretEnc         []byte `json:"-"`                   // never serialized in JSON
	CookieEnc         []byte `json:"-"`                   // never serialized in JSON
	MetaJSON          string `json:"meta_json,omitempty"`
	Status            string `json:"status"`
	CheckinEnabled    bool   `json:"checkin_enabled"`
	ImportFingerprint string `json:"-"`
	// ModelsCSV is the per-key model allowlist (comma-separated, "*" suffix
	// wildcards). Empty = the key serves every model on its channel.
	ModelsCSV string `json:"models_csv,omitempty"`
	// Priority orders the site key pool: higher wins, keys sharing a priority
	// are a tier and rotate (round-robin) inside it. Zero = balanced, which is
	// the column default so credentials created without an explicit value stay
	// ordinary pool members.
	Priority  int       `json:"priority"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Key-pool priority tiers exposed on the site credentials API. Any value in
// [-100, 100] is accepted (an operator may want an intermediate tier), these
// three are the named presets the console offers.
const (
	// CredentialPriorityBackup is tried only after every higher tier failed.
	CredentialPriorityBackup = -10
	// CredentialPriorityBalanced rotates with its peers (the default).
	CredentialPriorityBalanced = 0
	// CredentialPriorityPreferred is tried before the balanced/backup tiers.
	CredentialPriorityPreferred = 10
)

// CredentialPriorityBounds limits what the admin API accepts, so a typo
// ("1000") cannot silently outrank every other key forever.
const (
	CredentialPriorityMin = -100
	CredentialPriorityMax = 100
)

// ValidCredentialPriority reports whether a priority is within the accepted
// range.
func ValidCredentialPriority(priority int) bool {
	return priority >= CredentialPriorityMin && priority <= CredentialPriorityMax
}

type CheckinLog struct {
	ID           int64     `json:"id"`
	SiteID       int64     `json:"site_id"`
	CredentialID int64     `json:"credential_id"`
	Source       string    `json:"source"`
	Status       string    `json:"status"`
	Category     string    `json:"category"`
	Message      string    `json:"message"`
	Reward       string    `json:"reward,omitempty"`
	LatencyMs    int       `json:"latency_ms"`
	RanAt        time.Time `json:"ran_at"`
}

// ---------------------------------------------------------------------------
// Channel
// ---------------------------------------------------------------------------

// Channel represents a relay target (upstream API endpoint + model group).
type Channel struct {
	ID           int64  `json:"id"`
	SiteID       *int64 `json:"site_id,omitempty"`
	CredentialID *int64 `json:"credential_id,omitempty"`
	Name         string `json:"name"`
	BaseURL      string `json:"base_url"`
	ModelsCSV    string `json:"models_csv"`
	GroupName    string `json:"group_name"`
	Priority     int    `json:"priority"`
	Weight       int    `json:"weight"`
	Status       string `json:"status"`
	TypeHint     string `json:"type_hint,omitempty"`
	// MaxReasoningEffort is the highest reasoning_effort this channel's
	// upstream accepts (none/minimal/low/medium/high/xhigh/max). Empty =
	// passthrough. Requests asking for more are downgraded at forward time.
	MaxReasoningEffort string `json:"max_reasoning_effort,omitempty"`
	// PayloadRules is a JSON array of body-rewrite rules (match conditions +
	// set/delete/filter actions) applied before forwarding. Empty = passthrough.
	PayloadRules string `json:"payload_rules,omitempty"`
	// MaxConcurrent is the hard per-channel concurrency ceiling (FIFO wait
	// queue at the proxy; 0 = unlimited).
	MaxConcurrent int `json:"max_concurrent,omitempty"`
	// NonStreamTimeoutSeconds caps a non-streaming upstream attempt on this
	// channel (request + full body read); 0 = global default (5 minutes).
	// Streaming requests are exempt. Slow deep-reasoning upstreams raise it.
	NonStreamTimeoutSeconds int `json:"non_stream_timeout_seconds,omitempty"`
	// StreamPolicy overrides the client's stream choice for this channel:
	// "" follows the client, "force_stream" answers non-streaming clients
	// from an aggregated upstream stream, "force_non_stream" answers
	// streaming clients from one synthesized chunk frame (upstreams whose
	// SSE breaks mid-path). Effective for OpenAI-shaped exchanges; native
	// Anthropic passthrough and the Responses API are exempt.
	StreamPolicy string `json:"stream_policy,omitempty"`
	// ProxyURL is the per-channel outbound HTTP(S) proxy; empty inherits the
	// global proxy (runtime setting proxy_url).
	ProxyURL string `json:"proxy_url,omitempty"`
	// HeaderOverride is a JSON object of extra upstream request headers
	// (merged after the adapter's auth headers; hop-by-hop names rejected).
	HeaderOverride string `json:"header_override,omitempty"`
	// SystemPrompt is injected as a system message ahead of user messages.
	SystemPrompt string `json:"system_prompt,omitempty"`
	// RetryConfig is a JSON-encoded RetryConfig (per-channel retryable status
	// codes and error-text patterns). Empty string = global defaults only.
	RetryConfig string `json:"retry_config,omitempty"`
	// ModelSyncMode controls what discovery does with probed models: "auto"
	// adopts every model as route+member (legacy behaviour), "manual" only
	// refreshes the discovery snapshot and models_csv — adoption happens per
	// model from the channel models panel.
	ModelSyncMode string `json:"model_sync_mode,omitempty"`
	// UpstreamPathOverride replaces the OpenAI path outright ("chat/completions"
	// → "systemone") for upstreams that do not speak the OpenAI endpoint set.
	UpstreamPathOverride string `json:"upstream_path_override,omitempty"`
	// UpstreamPathMap is a JSON object mapping OpenAI paths to this upstream's
	// real paths (keys may end in "*" for a prefix match; values may use
	// "{path}"/"{model}"). It exists for providers whose API root is not /v1,
	// which the passthrough adapter would otherwise mangle into
	// <base>/v1/<path>.
	UpstreamPathMap string `json:"upstream_path_map,omitempty"`
	// UpstreamRequestMap / UpstreamResponseMap are JSON arrays of field maps
	// applied to the outbound and inbound bodies (same path language as
	// payload_rules). They let a non-OpenAI upstream sit behind /v1.
	UpstreamRequestMap  string `json:"upstream_request_map,omitempty"`
	UpstreamResponseMap string `json:"upstream_response_map,omitempty"`
	// StableFirst marks the channel as a grayscale candidate: it receives a
	// small 1/N fraction of traffic until it earns promotion.
	StableFirst bool `json:"stable_first,omitempty"`
	// StableFirstRequests counts successful relay attempts since the channel
	// was marked grayscale (promotion input).
	StableFirstRequests int `json:"stable_first_requests,omitempty"`
	// CallPolicy overrides the site's policy for this channel ("" = inherit).
	// See domain.CallPolicy: it decides the *shape* of automated calls, never
	// whether reads happen.
	CallPolicy string `json:"call_policy,omitempty"`
	// KeepaliveEnabled overrides the site's keepalive switch. nil = inherit,
	// which is why it is a pointer: "off by my own decision" and "inherit an
	// off site" are different answers in the console.
	KeepaliveEnabled *bool `json:"keepalive_enabled,omitempty"`
	// KeepaliveIdleDays overrides the site's ban window; 0 = inherit.
	KeepaliveIdleDays int `json:"keepalive_idle_days,omitempty"`
	// LastRealCallAt is when the upstream last received a chat request on this
	// channel. Written by the relay on every attempt the upstream answered,
	// including failures: the ban counts requests that arrived, not requests
	// that succeeded.
	LastRealCallAt *time.Time `json:"last_real_call_at,omitempty"`
	// UsageLimitCost / UsageLimitTokens are this account's budget: stop sending
	// once the channel has cost (or consumed) more than this, cumulative from the
	// account's start. 0 = no limit, and either limit can trip on its own.
	UsageLimitCost   float64 `json:"usage_limit_cost,omitempty"`
	UsageLimitTokens int64   `json:"usage_limit_tokens,omitempty"`
	// UsageUsedCost / UsageUsedTokens are the counters behind those limits,
	// accrued in the same transaction as the usage row (and re-derived from
	// usage_records whenever a limit is saved, so they cannot drift away from
	// the ledger).
	UsageUsedCost   float64 `json:"usage_used_cost,omitempty"`
	UsageUsedTokens int64   `json:"usage_used_tokens,omitempty"`
	// UsageLimitReason is set when the budget trips and the channel is parked:
	// which limit came due ("cost", "tokens", "cost,tokens") — the console
	// phrases it in the reader's language, because this is the operator's own
	// decision coming due rather than an upstream failure.
	UsageLimitHit string `json:"usage_limit_hit,omitempty"`
	// UsageLimitHitAt is when that happened. A non-empty value is also the marker
	// for "parked by this budget", which is what lets a higher limit release it.
	UsageLimitHitAt string `json:"usage_limit_hit_at,omitempty"`
	// ConsecutiveFailures counts failed relay attempts (auto-disable input).
	ConsecutiveFailures int       `json:"-"`
	CreatedAt           time.Time `json:"created_at"`
	UpdatedAt           time.Time `json:"updated_at"`
}

// Model sync modes for Channel.ModelSyncMode. The empty string and unknown
// values are treated as ModelSyncModeManual (opt-in adoption is the safe
// default; only explicitly configured channels auto-adopt).
const (
	ModelSyncModeAuto   = "auto"
	ModelSyncModeManual = "manual"
)

// Stream policy values for Channel.StreamPolicy.
const (
	// StreamPolicyDefault passes the client's stream choice through.
	StreamPolicyDefault = ""
	// StreamPolicyForceStream serves non-streaming clients from an upstream
	// stream that the gateway aggregates into one completion.
	StreamPolicyForceStream = "force_stream"
	// StreamPolicyForceNonStream serves streaming clients from a non-stream
	// upstream answer synthesized into a single-chunk SSE replay.
	StreamPolicyForceNonStream = "force_non_stream"
)

// NormalizeStreamPolicy maps unknown values to the default (client decides).
func NormalizeStreamPolicy(policy string) string {
	switch policy {
	case StreamPolicyForceStream, StreamPolicyForceNonStream:
		return policy
	}
	return StreamPolicyDefault
}

// NormalizeModelSyncMode maps an empty or unknown mode to ModelSyncModeManual.
func NormalizeModelSyncMode(mode string) string {
	switch mode {
	case ModelSyncModeAuto:
		return ModelSyncModeAuto
	default:
		return ModelSyncModeManual
	}
}

// RetryableErrorPattern matches an upstream error message (substring or regex).
type RetryableErrorPattern struct {
	Pattern string `json:"pattern"`
	Regex   bool   `json:"regex,omitempty"`
}

// RetryConfig is the per-channel retry policy (mirrors AxonHub retry.go).
// The global default set (429 + 5xx) always applies; these are additive.
type RetryConfig struct {
	StatusCodes   []int                   `json:"status_codes,omitempty"`
	ErrorPatterns []RetryableErrorPattern `json:"error_patterns,omitempty"`
	// compiled holds pre-compiled regexes aligned with ErrorPatterns entries
	// whose Regex flag is set (nil for substring entries or failed compiles).
	// Unexported so JSON round-trips and equality comparisons are unaffected;
	// populated by ParseRetryConfig so the hot path never recompiles regexes.
	compiled []*regexp.Regexp
}

// CompiledPatterns returns the pre-compiled regexes aligned with
// ErrorPatterns (nil entries for substring patterns or compile failures).
// Non-nil only after ParseRetryConfig populated them.
func (c RetryConfig) CompiledPatterns() []*regexp.Regexp {
	return c.compiled
}

// ParseRetryConfig decodes a channel's retry_config JSON. Malformed or empty
// input yields an empty config (global defaults only). Regex patterns are
// compiled once here; invalid patterns are stored as nil and skipped at match
// time, matching the old per-call behavior (a compile error never matched).
func ParseRetryConfig(raw string) RetryConfig {
	var cfg RetryConfig
	if strings.TrimSpace(raw) == "" {
		return cfg
	}
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return RetryConfig{}
	}
	cfg.compiled = make([]*regexp.Regexp, len(cfg.ErrorPatterns))
	for i, p := range cfg.ErrorPatterns {
		if !p.Regex || p.Pattern == "" {
			continue
		}
		if re, err := regexp.Compile(p.Pattern); err == nil {
			cfg.compiled[i] = re
		}
	}
	return cfg
}

// ChannelOverview combines channel configuration with discovery and routing health.
type ChannelOverview struct {
	Channel      Channel `json:"channel"`
	SitePlatform string  `json:"site_platform,omitempty"`
	// CheckinSupported / AccountSupported come from the site family profile
	// (AAH-derived capability table), filled by the admin API layer.
	CheckinSupported  bool   `json:"checkin_supported"`
	AccountSupported  bool   `json:"account_supported"`
	CredentialKind    string `json:"credential_kind,omitempty"`
	CheckinEnabled    bool   `json:"checkin_enabled"`
	HasUserCredential bool   `json:"has_user_credential"`
	HasPlatformUserID bool   `json:"has_platform_user_id"`
	HasAPIKey         bool   `json:"has_api_key"`
	SiteUsable        bool   `json:"site_usable"`
	CredentialUsable  bool   `json:"credential_usable"`
	ModelCount        int    `json:"model_count"`
	// DiscoveredModelCount is how many models the last sync found on the
	// upstream (available rows in discovered_models) — the full candidate
	// list, of which ModelCount (adopted into routing) is the subset.
	DiscoveredModelCount int        `json:"discovered_model_count"`
	LastCheckedAt        *time.Time `json:"last_checked_at,omitempty"`
	LastLatencyMs        int        `json:"last_latency_ms"`
	DiscoverySource      string     `json:"discovery_source,omitempty"`
	RouteCount           int        `json:"route_count"`
	EnabledMemberCount   int        `json:"enabled_member_count"`
	CoolingMemberCount   int        `json:"cooling_member_count"`
	FailureCount         int        `json:"failure_count"`
	LastError            string     `json:"last_error,omitempty"`
	LastProbeAt          *time.Time `json:"last_probe_at,omitempty"`
	LastProbeOK          bool       `json:"last_probe_ok"`
	// LastProbeError stores a redacted failure category or a non-error verdict
	// such as probe_slow when the health sweep grades latency.
	LastProbeError string `json:"last_probe_error,omitempty"`
	// LastPing* record the most recent connectivity ping (network-layer
	// reachability, separate from model/auth probing).
	LastPingAt    *time.Time `json:"last_ping_at,omitempty"`
	LastPingOK    bool       `json:"last_ping_ok"`
	LastPingError string     `json:"last_ping_error,omitempty"`
	LastPingMs    int        `json:"last_ping_ms"`
	// LastAccountProbe* record the most recent access_token/session identity
	// probe. Kept in their own columns so an account failure never overwrites
	// the business probe verdict (last_probe_*).
	LastAccountProbeAt    *time.Time `json:"last_account_probe_at,omitempty"`
	LastAccountProbeOK    bool       `json:"last_account_probe_ok"`
	LastAccountProbeError string     `json:"last_account_probe_error,omitempty"`
	// HealthState is the derived five-state health machine (Metapi-inspired):
	// disabled / unhealthy / degraded / healthy / unknown.
	HealthState       string `json:"health_state,omitempty"`
	HealthReason      string `json:"health_reason,omitempty"`
	ConnectivityState string `json:"connectivity_state"`
	// AccountState is the derived credential-layer verdict (account probe).
	AccountState string `json:"account_state,omitempty"`
}

// DiscoveredModel is one model observed during a successful channel refresh.
type DiscoveredModel struct {
	ID        int64     `json:"id"`
	ChannelID int64     `json:"channel_id"`
	ModelName string    `json:"model_name"`
	Available bool      `json:"available"`
	Source    string    `json:"source"`
	LatencyMs int       `json:"latency_ms"`
	CheckedAt time.Time `json:"checked_at"`
}

// ---------------------------------------------------------------------------
// Model metadata
// ---------------------------------------------------------------------------

// ModelMetadata annotates a canonical model name with capability information
// (context window, modalities, thinking support, vendor). Empty fields mean
// unknown; SupportsThinking -1 = unknown, 0 = no, 1 = yes.
type ModelMetadata struct {
	ID               int64  `json:"id"`
	ModelName        string `json:"model_name"`
	ContextWindow    int64  `json:"context_window"`
	InputModalities  string `json:"input_modalities"`
	OutputModalities string `json:"output_modalities"`
	SupportsThinking int    `json:"supports_thinking"`
	Vendor           string `json:"vendor"`
	Notes            string `json:"notes"`
	// Optional self-set unit prices per 1k tokens, used for cost estimation
	// and billing (they take precedence over the downstream key's prices).
	// 0 = fall back to the key price.
	PricePromptPer1k     float64 `json:"price_prompt_per_1k"`
	PriceCompletionPer1k float64 `json:"price_completion_per_1k"`
	PriceCachePer1k      float64 `json:"price_cache_per_1k"`
	// PricePerRequest bills a flat amount per call, for upstreams that sell
	// calls rather than tokens. It is added to the token-derived amount.
	PricePerRequest float64 `json:"price_per_request"`
	// PriceTiers is a context-length ladder and PriceSchedule a set of
	// time-of-day windows, both JSON. Empty means flat pricing — the behaviour
	// of every row written before they existed. See pricing_tiers.go.
	PriceTiers    string `json:"price_tiers,omitempty"`
	PriceSchedule string `json:"price_schedule,omitempty"`
	UpdatedAt     string `json:"updated_at"`
}

// ---------------------------------------------------------------------------
// Route
// ---------------------------------------------------------------------------

// RoutingMode values for Route.RoutingMode. The empty string is treated as
// RoutingModeAuto for compatibility with older clients.
const (
	RoutingModeAuto     = "auto"
	RoutingModeLatency  = "latency"
	RoutingModeWeighted = "weighted"
	RoutingModeAdaptive = "adaptive"
	// RoutingModeSingle pins the route to one member (SingleMemberID): every
	// other member is skipped and cross-channel retry rounds count as 0.
	RoutingModeSingle = "single"
)

// NormalizeRoutingMode maps an empty or unknown-format mode to RoutingModeAuto.
func NormalizeRoutingMode(mode string) string {
	if mode == "" {
		return RoutingModeAuto
	}
	return mode
}

// Route maps a model pattern to channels.
type Route struct {
	ID           int64  `json:"id"`
	ModelPattern string `json:"model_pattern"`
	Enabled      bool   `json:"enabled"`
	RoutingMode  string `json:"routing_mode"`
	MappingJSON  string `json:"mapping_json,omitempty"`
	Notes        string `json:"notes,omitempty"`
	// SingleMemberID is the route_members.id pinned by RoutingModeSingle.
	// nil = not pinned (mode single without a live pin behaves as auto).
	SingleMemberID *int64 `json:"single_member_id,omitempty"`
	// RetryTimes overrides the global retry rounds (RETRY_TIMES) for this
	// model. nil = follow the global setting; 0 = no cross-channel retry.
	RetryTimes *int `json:"retry_times,omitempty"`
	// ChannelRetryTimes overrides the global same-key re-send count
	// (CHANNEL_RETRY_TIMES) for this model. nil = follow the global setting.
	ChannelRetryTimes *int `json:"channel_retry_times,omitempty"`
	// Model-level relay overrides. A nil pointer means inherit the selected
	// channel's default; a non-nil value, including empty/zero/false, is an
	// explicit model override.
	MaxReasoningEffort         *string `json:"max_reasoning_effort,omitempty"`
	MaxConcurrent              *int    `json:"max_concurrent,omitempty"`
	ProxyURL                   *string `json:"proxy_url,omitempty"`
	HeaderOverride             *string `json:"header_override,omitempty"`
	SystemPrompt               *string `json:"system_prompt,omitempty"`
	RetryConfig                *string `json:"retry_config,omitempty"`
	PayloadRules               *string `json:"payload_rules,omitempty"`
	StableFirst                *bool   `json:"stable_first,omitempty"`
	StableFirstDenominator     *int    `json:"stable_first_denominator,omitempty"`
	StableFirstPromoteRequests *int    `json:"stable_first_promote_requests,omitempty"`
	StableFirstRequests        int     `json:"stable_first_requests,omitempty"`
	// StickySession overrides session affinity for this model. nil = follow
	// the global setting (runtime_settings.sticky_enabled / STICKY_ENABLED);
	// true = always bind a conversation to the channel that served it (prompt
	// cache and multi-turn continuity); false = never bind, so every request
	// spreads across the pool. Affinity is a trade-off rather than a strict
	// win, and which side is right depends on the model: a single fast channel
	// wants it, an interchangeable fleet does not.
	StickySession *bool `json:"sticky_session,omitempty"`
	// ModelGroup is a manual label; an empty value lets the UI use automatic
	// vendor-family detection from the model name.
	ModelGroup string `json:"model_group,omitempty"`
	// ImageEditShim opts this route into the chat→edit rewrite: a chat request
	// carrying an image is re-issued in the model's real protocol and the
	// result is returned as a chat completion. Off by default — it changes the
	// wire contract, so it must be a deliberate, per-route decision.
	ImageEditShim bool      `json:"image_edit_shim,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

// ---------------------------------------------------------------------------
// RouteMember
// ---------------------------------------------------------------------------

// DefaultRouteGroup is the built-in route member group every legacy member
// belongs to. Keys without a route_group_name always use it.
const DefaultRouteGroup = "default"

// RouteMember binds a channel to a route with priority/weight.
type RouteMember struct {
	ID             int64 `json:"id"`
	RouteID        int64 `json:"route_id"`
	ChannelID      int64 `json:"channel_id"`
	Priority       int   `json:"priority"`
	Weight         int   `json:"weight"`
	Enabled        bool  `json:"enabled"`
	Auto           bool  `json:"auto"`
	ManualOverride bool  `json:"manual_override"`
	// AutoDisabled marks a member a probe turned off, as opposed to one an
	// operator disabled. The probe keeps probing such members so recovery can
	// reach them.
	AutoDisabled bool `json:"auto_disabled"`
	// MappingJSON holds a per-member alias redirect ({"real":"…"}) so several
	// channels can share one route/alias name while each rewrites to its own
	// upstream model. Empty = follow the route-level mapping_json (legacy).
	MappingJSON string `json:"mapping_json,omitempty"`
	// GroupName scopes the member to a route group; each group has its own
	// priority ordering. 'default' is the built-in group every legacy member
	// belongs to.
	GroupName     string     `json:"group_name,omitempty"`
	FailCount     int        `json:"fail_count"`
	CooldownUntil *time.Time `json:"cooldown_until,omitempty"`
	LastError     string     `json:"last_error,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
	// Optional self-set unit prices per 1k tokens for THIS channel serving
	// this model — the most specific billing layer (overrides the model's
	// metadata prices). 0 = fall through to the next layer.
	PricePromptPer1k     float64 `json:"price_prompt_per_1k,omitempty"`
	PriceCompletionPer1k float64 `json:"price_completion_per_1k,omitempty"`
	PriceCachePer1k      float64 `json:"price_cache_per_1k,omitempty"`
	// Flat amount charged per call, added to the token-derived cost.
	PricePerRequest float64 `json:"price_per_request,omitempty"`
	// This member's own context-length ladder and time-of-day windows, JSON;
	// empty means flat pricing. See pricing_tiers.go.
	PriceTiers    string `json:"price_tiers,omitempty"`
	PriceSchedule string `json:"price_schedule,omitempty"`
	// PriceSource says who owns this member's billing price -- "manual" when an
	// operator submitted it, "site" when it was adopted from the site's own
	// price table. Billing itself never reads it; it only explains an invoice.
	PriceSource string `json:"price_source,omitempty"`
	// PriceUpdatedAt is when that price last changed, as SQLite datetime text.
	PriceUpdatedAt string `json:"price_updated_at,omitempty"`
}

// ---------------------------------------------------------------------------
// DownstreamKey
// ---------------------------------------------------------------------------

// DownstreamKey authenticates downstream clients.
type DownstreamKey struct {
	ID            int64       `json:"id"`
	UserID        int64       `json:"user_id,omitempty"`
	TeamPlanID    int64       `json:"team_plan_id,omitempty"`
	TeamHint      string      `json:"team_hint,omitempty"`
	TeamDeletedAt string      `json:"-"`
	TeamAccess    *TeamAccess `json:"-"`
	TokenHash     string      `json:"-"` // never serialized
	// TokenEnc is the MASTER_KEY-encrypted plaintext token, kept so operators
	// can re-view/copy a key after creation. Empty for keys created before
	// plaintext storage existed. Never serialized in JSON.
	TokenEnc []byte `json:"-"`
	Name     string `json:"name"`
	Enabled  bool   `json:"enabled"`
	Scopes   string `json:"scopes,omitempty"`
	// QuotaTotalTokens is 0 for unlimited. When >0, relay is blocked once used >= total.
	QuotaTotalTokens int64 `json:"quota_total_tokens"`
	// QuotaUsedTokens is the cumulative total tokens charged to this key.
	QuotaUsedTokens int64 `json:"quota_used_tokens"`
	// QuotaTotalCost/QuotaUsedCost are the same budget expressed in money, in
	// the ledger's unit (USD). 0 total = unlimited. Both limits apply: whichever
	// runs out first refuses the request.
	QuotaTotalCost float64 `json:"quota_total_cost"`
	QuotaUsedCost  float64 `json:"quota_used_cost"`
	// ModelAllowlist, when non-empty, restricts this key to the listed models.
	// ModelDenylist blocks the listed models even if they are allowlisted.
	// Both are comma-separated model names.
	ModelAllowlist string `json:"model_allowlist,omitempty"`
	ModelDenylist  string `json:"model_denylist,omitempty"`
	// ExpiresAt is an RFC3339 timestamp; empty means the key never expires.
	ExpiresAt string `json:"expires_at,omitempty"`
	// AllowedIPs is a newline-separated list of IPs/CIDRs; empty means any source.
	AllowedIPs string `json:"allowed_ips,omitempty"`
	// GroupName is the multi-tenant group this key belongs to ("default" when
	// unset). Group quotas/rate limits apply on top of the key's own limits.
	GroupName string `json:"group_name"`
	// RouteGroupName picks a route group for every model this key relays.
	// Empty = each route's 'default' group. When a route has no group of this
	// name, its 'default' group (then all members) is used.
	RouteGroupName string    `json:"route_group_name,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
}

// KeyGroup is a multi-tenant token group with its own quota and rate limits.
// QuotaTotalTokens 0 = unlimited; RatePerMinute 0 = no group-level limiting.
type KeyGroup struct {
	Name             string `json:"name"`
	QuotaTotalTokens int64  `json:"quota_total_tokens"`
	QuotaUsedTokens  int64  `json:"quota_used_tokens"`
	// Money limits, enforced beside the token ones (0 = unlimited).
	QuotaTotalCost float64   `json:"quota_total_cost"`
	QuotaUsedCost  float64   `json:"quota_used_cost"`
	RatePerMinute  int       `json:"rate_per_minute"`
	RateBurst      int       `json:"rate_burst"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// ---------------------------------------------------------------------------
// ProxyLog
// ---------------------------------------------------------------------------

// ProxyLog records a relayed request (without secrets).
type ProxyLog struct {
	ID                int64  `json:"id"`
	RequestID         string `json:"request_id"`
	ChannelID         int64  `json:"channel_id"`
	RouteID           int64  `json:"route_id,omitempty"`
	MemberID          int64  `json:"member_id,omitempty"`
	RequestKind       string `json:"request_kind,omitempty"`
	CompletionOutcome string `json:"completion_outcome,omitempty"`
	RoutePattern      string `json:"route_pattern,omitempty"`
	Model             string `json:"model"`
	Status            int    `json:"status"`
	LatencyMs         int    `json:"latency_ms"`
	Attempt           int    `json:"attempt"`
	// KeyRetries is which same-key re-send this attempt is (0 = the first try on
	// that upstream key). `attempt` counts channel failovers; this counts the
	// re-sends CHANNEL_RETRY_TIMES authorises inside one key, so the log can show
	// whether that setting ever rescued a request instead of only costing latency.
	KeyRetries int    `json:"key_retries,omitempty"`
	ErrorBrief string `json:"error_brief,omitempty"`
	// ErrorDetail is a truncated excerpt of what the upstream actually
	// returned for a failed attempt (error body text, or the transport error
	// string when no response arrived). Empty on success.
	ErrorDetail      string `json:"error_detail,omitempty"`
	DownstreamKeyID  int64  `json:"downstream_key_id,omitempty"`
	PromptTokens     int    `json:"prompt_tokens,omitempty"`
	CompletionTokens int    `json:"completion_tokens,omitempty"`
	TotalTokens      int    `json:"total_tokens,omitempty"`
	// CacheReadTokens / CacheCreationTokens record upstream prompt-cache
	// accounting (Anthropic cache_read/creation, OpenAI cached_tokens,
	// Gemini cachedContentTokenCount).
	CacheReadTokens     int `json:"cache_read_tokens,omitempty"`
	CacheCreationTokens int `json:"cache_creation_tokens,omitempty"`
	// FirstByteMs is the time to the first streamed byte (0 for non-stream).
	FirstByteMs int `json:"first_byte_ms,omitempty"`
	// ClientFamily is the coarse client classification from the User-Agent.
	ClientFamily string `json:"client_family,omitempty"`
	// ClientUA is the caller's raw User-Agent (truncated), the evidence the
	// classification was made from. It is what makes an unrecognized client
	// identifiable: no family list can name every client, but the string
	// always says who it was.
	ClientUA string `json:"client_ua,omitempty"`
	// ReasoningEffort is the client-requested reasoning effort (OpenAI style,
	// e.g. low / medium / high / max / xhigh) when present in the request body.
	ReasoningEffort string `json:"reasoning_effort,omitempty"`
	// MappedReasoningEffort records a capability downgrade such as "max→high"
	// applied before forwarding (channel max_reasoning_effort). Empty = unchanged.
	MappedReasoningEffort string `json:"mapped_reasoning_effort,omitempty"`
	// TokensPerSecond is the derived stream throughput (completion tokens over
	// effective latency), AxonHub-style TPS metric.
	TokensPerSecond float64 `json:"tokens_per_second,omitempty"`
	Stream          bool    `json:"stream,omitempty"`
	Path            string  `json:"path,omitempty"`
	// KeyFingerprint is the sha256 prefix of the upstream API key that served
	// the attempt (never the plaintext). Empty when no key was used.
	KeyFingerprint string `json:"key_fingerprint,omitempty"`
	SessionKey     string `json:"session_key,omitempty"`
	// UpstreamRequestID is the upstream x-request-id header echoed by the
	// serving channel, enabling cross-referencing with the upstream's logs.
	UpstreamRequestID string `json:"upstream_request_id,omitempty"`
	// UpstreamModel is the model name this attempt actually asked the upstream
	// for. It equals Model unless the route/member carried a {"real":"…"}
	// mapping, which is what a shared alias (several upstream models behind one
	// client-facing name) looks like. The console shows the difference so a
	// unified route's log rows stay attributable. Empty on rows written before
	// the column existed.
	UpstreamModel string    `json:"upstream_model,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
	// UpstreamURL is the URL this attempt actually called (scheme + host + path,
	// query and fragment stripped). It differs from Path whenever a channel
	// endpoint override/map relocated the request, and it is the only record of
	// what a custom-path passthrough (/v1/<anything>) reached. Empty on rows
	// written before the column existed.
	UpstreamURL string `json:"upstream_url,omitempty"`
	// UpstreamKeyID is the credentials.id of the key that served this attempt;
	// 0 on rows written before the column existed, or on attempts that failed
	// before reaching a key. The secret is never stored — this id plus
	// KeyFingerprint is the whole record of which key it was.
	UpstreamKeyID int64 `json:"upstream_key_id,omitempty"`
	// UpstreamKeyName is the key's display name (credentials.meta_json .name),
	// resolved at list time rather than stored, so a rename shows through and a
	// key deleted afterwards simply resolves to empty. Populated only in admin
	// list responses, like RoutePattern and Cost.
	UpstreamKeyName string `json:"upstream_key_name,omitempty"`
	// Cost is the persisted billing amount for this request, joined from
	// usage_records by request_id. It is populated only in admin list
	// responses; the proxy_logs table carries no cost column and inserts
	// never write this field.
	Cost *float64 `json:"cost,omitempty"`
	// Billing explains that amount: one entry per metered usage record for the
	// request, in attempt order, so a request that failed over and billed more
	// than once shows every decision instead of one summary that could not say
	// which attempt charged. Like Cost it is a read-time annotation populated
	// only in admin list responses, and it carries the pricing rule snapshot
	// rather than any credential.
	Billing []BillingExplanation `json:"billing,omitempty"`
	// Attempts is this request's failover chain in the order the gateway walked
	// it: one entry per upstream attempt, the last one being the answer the
	// client actually got. It is derived at read time from the attempt rows that
	// were merged into this one (see merged_into), not stored twice, so a chain
	// can never drift from the rows that produced it. Populated only in list
	// responses; always contains at least the row itself.
	Attempts []ProxyLogAttempt `json:"attempts,omitempty"`
	// AttemptsTruncated reports that the request made more attempts than the
	// chain limit, and the middle of the chain was dropped. The first hops and
	// the final one are always kept: "where did it start" and "what did we
	// finally return" are the two ends an operator needs. Without a cap a
	// pathological request would return an unbounded array — the failure mode
	// octopus hit when a single log row grew to 805 MB.
	AttemptsTruncated bool `json:"attempts_truncated,omitempty"`
}

// ProxyLogAttempt is one hop of a request's failover chain. It is a projection
// of the attempt's proxy_logs row, not a separate record: the row still exists
// (merged into the final one), and this is the slice of it the console needs to
// answer "which channel/model did we try, in what order, and what did each one
// say".
type ProxyLogAttempt struct {
	// LogID is the proxy_logs row id of this hop, so a reader can still look the
	// raw attempt up (it is the same id the console would have shown as its own
	// row before the merge).
	LogID int64 `json:"log_id"`
	// Attempt is the failover round (0 = first channel tried). KeyRetries is
	// which same-key re-send inside that round, so a chain that looks like one
	// channel twice is explained rather than confusing.
	Attempt    int   `json:"attempt"`
	KeyRetries int   `json:"key_retries,omitempty"`
	ChannelID  int64 `json:"channel_id"`
	// Model is the client-facing name; UpstreamModel is what this hop actually
	// asked for, which differs whenever the channel maps the alias.
	Model         string `json:"model,omitempty"`
	UpstreamModel string `json:"upstream_model,omitempty"`
	Status        int    `json:"status"`
	LatencyMs     int    `json:"latency_ms"`
	ErrorBrief    string `json:"error_brief,omitempty"`
	// ErrorDetail is the same truncated upstream excerpt the row carries: the
	// error body text, or the transport error when nothing answered.
	ErrorDetail string    `json:"error_detail,omitempty"`
	UpstreamURL string    `json:"upstream_url,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	// Final marks the hop whose answer the client received. Exactly one hop is
	// final.
	Final bool `json:"final,omitempty"`
}

// BillingExplanation is one usage record's billing decision, attached to an
// admin proxy-log row at read time. Status is the relay's recorded
// billing_status ("settled", "explicitly_free", "unpriced", "price_missing",
// "usage_missing", "estimated", "legacy", "calculation_error"). Evidence is
// the stored rule snapshot as opaque JSON, or null when the row predates rules
// or its snapshot was unreadable — a reader decodes only the fields it knows
// instead of being handed a blob to print.
type BillingExplanation struct {
	Status   string          `json:"status"`
	Evidence json.RawMessage `json:"evidence"`
}

// UsageRecord is one metered relay completion used for billing summaries.
type UsageRecord struct {
	UserID              int64  `json:"user_id,omitempty"`
	ID                  int64  `json:"id"`
	RequestID           string `json:"request_id"`
	DownstreamKeyID     int64  `json:"downstream_key_id"`
	ChannelID           int64  `json:"channel_id"`
	Model               string `json:"model"`
	Path                string `json:"path"`
	Stream              bool   `json:"stream"`
	PromptTokens        int    `json:"prompt_tokens"`
	CompletionTokens    int    `json:"completion_tokens"`
	TotalTokens         int    `json:"total_tokens"`
	CacheReadTokens     int    `json:"cache_read_tokens"`
	CacheCreationTokens int    `json:"cache_creation_tokens"`
	Status              int    `json:"status"`
	// Cost is the persisted monetary amount for this relay (key unit prices ×
	// model ratio), computed at record time so bills never depend on later
	// price edits.
	Cost            float64 `json:"cost"`
	BillingStatus   string  `json:"billing_status"`
	BillingEvidence string  `json:"billing_evidence,omitempty"`
	// GroupName is the key's tenant group; used only to accrue group quota in
	// the same transaction (not persisted on the usage row itself).
	GroupName string    `json:"-"`
	CreatedAt time.Time `json:"created_at"`
}

// UsageSummary aggregates metered traffic for Admin views.
type UsageSummary struct {
	RequestCount        int64 `json:"request_count"`
	PromptTokens        int64 `json:"prompt_tokens"`
	CompletionTokens    int64 `json:"completion_tokens"`
	TotalTokens         int64 `json:"total_tokens"`
	CacheReadTokens     int64 `json:"cache_read_tokens"`
	CacheCreationTokens int64 `json:"cache_creation_tokens"`
	// Status breakdown over the same window, so the overview's result matrix
	// is an aggregate instead of a tally over whatever rows it managed to load.
	OkCount          int64   `json:"ok_count"`
	ClientErrorCount int64   `json:"client_error_count"`
	ServerErrorCount int64   `json:"server_error_count"`
	OtherCount       int64   `json:"other_count"`
	Cost             float64 `json:"cost"`
	// AvgLatencyMs is the mean latency of the SUCCESSFUL calls in the same
	// window. It cannot come from usage_records (that table has no latency) but
	// from proxy_logs, which records one row per attempt — filtering on 2xx is
	// what makes it per-request rather than per-attempt, since a failed attempt
	// does not carry a 2xx status. Zero when nothing succeeded; the caller
	// already has OkCount to tell "no successes" from "instant responses".
	AvgLatencyMs int64 `json:"avg_latency_ms"`
}

// ModelRatio is the per-model billing markup (1.0 = no markup).
type ModelRatio struct {
	Model     string    `json:"model"`
	Ratio     float64   `json:"ratio"`
	UpdatedAt time.Time `json:"updated_at"`
}

// RoutingCandidate contains the persisted facts needed to evaluate one member.
type RoutingCandidate struct {
	// Filled during selection, when the concrete requested name is known.
	UpstreamModel    string      `json:"upstream_model,omitempty"`
	Member           RouteMember `json:"member"`
	Channel          Channel     `json:"channel"`
	CredentialUsable bool        `json:"credential_usable"`
	// ModelPattern is the route's model_pattern. Adaptive scoring (latency and
	// error EMA) is keyed per channel × UPSTREAM model — see UpstreamModelName,
	// because one route may reach several differently-named models through its
	// members and they must not share a health record.
	ModelPattern string `json:"model_pattern,omitempty"`
}

// MemberRealModel returns the upstream name a member's {"real":"…"} alias
// redirects to, or "" when the member serves the route's own name.
func MemberRealModel(mappingJSON string) string {
	trimmed := strings.TrimSpace(mappingJSON)
	if trimmed == "" {
		return ""
	}
	var mapping struct {
		Real string `json:"real"`
	}
	if err := json.Unmarshal([]byte(trimmed), &mapping); err != nil {
		return ""
	}
	return strings.TrimSpace(mapping.Real)
}

// UpstreamModelName is the model name a candidate actually sends upstream: its
// own alias when it carries one, else the route's pattern.
//
// This is the key every health record must use. Keying on the route pattern
// conflates the variants a single route can reach — an alias route whose
// members point at "cn:x" and "global:x" would share one latency sample, so a
// fast variant's successes would keep the slow one looking healthy (and the
// other way round), and both would always score identically no matter which
// one served the traffic. The forward path already resolved this name for
// blacklisting; the scoring path resolves it the same way now.
func UpstreamModelName(candidate RoutingCandidate) string {
	if candidate.UpstreamModel != "" {
		return candidate.UpstreamModel
	}
	if real := MemberRealModel(candidate.Member.MappingJSON); real != "" {
		return real
	}
	return candidate.ModelPattern
}

// ResolveUpstreamModel mirrors forwarding precedence, including legacy route
// aliases and concrete requests matched by wildcard routes. Invalid nonempty
// member mappings fail open rather than unexpectedly inheriting another map.
func ResolveUpstreamModel(requested, memberMapping, routeMapping string) string {
	mapping := strings.TrimSpace(routeMapping)
	if member := strings.TrimSpace(memberMapping); member != "" {
		mapping = member
	}
	if real := MemberRealModel(mapping); real != "" {
		return real
	}
	return requested
}

// RouteOverview is the admin-facing route matrix with enriched channel members.
type RouteOverview struct {
	Route   Route              `json:"route"`
	Members []RoutingCandidate `json:"members"`
}
