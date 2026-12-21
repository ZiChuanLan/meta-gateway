import type { PriceQuote, QuoteUnit } from "../features/models/pricingTypes";

type Status = "enabled" | "disabled" | "auto_disabled";

type ChannelHealthState = "disabled" | "unhealthy" | "degraded" | "healthy" | "unknown";
type ChannelConnectivityState = "unknown" | "reachable" | "unreachable";
type ChannelAccountState = "unknown" | "ok" | "invalid" | "banned" | "rate_limited" | "failed";

export type SiteProbeSourceKind = "uptime_kuma" | "newapi" | "sub2api_transit" | "";

export interface Site {
  id: number;
  name: string;
  base_url: string;
  platform: string;
  status: Status;
  created_at: string;
  updated_at: string;
  /** External probe source: the site's own public probe data. */
  probe_source_kind?: SiteProbeSourceKind;
  probe_source_url?: string;
  /** Derive the source from the platform (no hand-typed URL needed). */
  probe_auto?: boolean;
  probe_source_config?: string;
  probe_source_enabled: boolean;
  probe_last_run_at?: string;
  probe_last_error?: string;
  /** How automated calls (probes, keep-alive) may look on this site. Their
   *  channels inherit it unless they carry a policy of their own. */
  call_policy?: "" | "allow_probe" | "real_calls_only";
}
export interface Credential {
  id: number;
  site_id: number;
  kind: string;
  auth_mode?: "access_token" | "cookie" | "auto" | string;
  has_secret: boolean;
  has_cookie?: boolean;
  meta_json?: string;
  status: Status;
  checkin_enabled: boolean;
  models_csv?: string;
  /** Distinct models this key listed in the latest discovery snapshot (-1 = none yet). */
  model_count?: number;
  /** The model names behind model_count; empty when the key has no snapshot yet. */
  models?: string[];
  /**
   * Pool tier inside the site relay pool: higher goes first, keys sharing a
   * tier rotate. -10 = backup, 0 = balanced (default), 10 = preferred.
   */
  priority?: number;
  created_at?: string;
}
export interface Channel {
  id: number;
  site_id?: number;
  credential_id?: number;
  name: string;
  base_url: string;
  models_csv: string;
  group_name: string;
  priority: number;
  weight: number;
  status: Status;
  type_hint?: string;
  max_reasoning_effort?: string;
  payload_rules?: string;
  max_concurrent?: number;
  non_stream_timeout_seconds?: number;
  stream_policy?: "" | "force_stream" | "force_non_stream";
  proxy_url?: string;
  header_override?: string;
  system_prompt?: string;
  retry_config?: string;
  model_sync_mode?: "auto" | "manual";
  /** Replaces the endpoint path outright, e.g. "chat/completions" → "systemone". */
  upstream_path_override?: string;
  /** JSON object {"<openai path>":"<upstream path>"}; keys may end in "*", values may use {path} / {model}. */
  upstream_path_map?: string;
  /** JSON array of field maps applied to the outbound body. */
  upstream_request_map?: string;
  /** JSON array of field maps applied to the inbound body. */
  upstream_response_map?: string;
  stable_first?: boolean;
  stable_first_requests?: number;
  /** How automated calls (model probes, keep-alive) may look on this site's
   *  channels. "" = inherit the site's policy; see site.call_policy. */
  call_policy?: "" | "allow_probe" | "real_calls_only";
  /** Cumulative spend ceiling for this account (0 = no limit). Reaching it parks
   *  the channel instead of failing it: the operator's own budget came due. */
  usage_limit_cost?: number;
  /** Cumulative token ceiling for this account (0 = no limit). */
  usage_limit_tokens?: number;
  /** What the account has spent / consumed so far, per the ledger. */
  usage_used_cost?: number;
  usage_used_tokens?: number;
  /** Which limit came due ("cost" | "tokens" | "cost,tokens"); empty = not parked. */
  usage_limit_hit?: string;
  usage_limit_hit_at?: string;
  created_at: string;
  updated_at: string;
}
export interface ConnectionCreateResponse {
  channel: Channel;
  site?: Site;
  credential_id: number;
  reused_site?: boolean;
  has_secret?: boolean;
  platform?: string;
  detection_matched?: boolean;
}
export interface ChannelOverview {
  channel: Channel;
  credential_kind?: string;
  checkin_enabled: boolean;
  checkin_supported: boolean;
  account_supported: boolean;
  has_user_credential: boolean;
  has_platform_user_id: boolean;
  has_api_key: boolean;
  site_usable: boolean;
  credential_usable: boolean;
  model_count: number;
  /** Models the last sync discovered upstream (candidate list; model_count is the adopted subset). */
  discovered_model_count: number;
  last_checked_at?: string;
  last_latency_ms: number;
  discovery_source?: string;
  route_count: number;
  enabled_member_count: number;
  cooling_member_count: number;
  failure_count: number;
  last_error?: string;
  last_probe_at?: string;
  last_probe_ok?: boolean;
  last_probe_error?: string;
  last_ping_at?: string;
  last_ping_ok?: boolean;
  last_ping_error?: string;
  last_ping_ms?: number;
  last_account_probe_at?: string;
  last_account_probe_ok?: boolean;
  last_account_probe_error?: string;
  health_state?: ChannelHealthState;
  health_reason?: string;
  connectivity_state?: ChannelConnectivityState;
  account_state?: ChannelAccountState;
}
export interface Route {
  id: number;
  model_pattern: string;
  enabled: boolean;
  routing_mode: string;
  mapping_json?: string;
  notes?: string;
  single_member_id?: number | null;
  retry_times?: number | null;
  channel_retry_times?: number | null;
  max_reasoning_effort?: string | null;
  max_concurrent?: number | null;
  proxy_url?: string | null;
  header_override?: string | null;
  system_prompt?: string | null;
  retry_config?: string | null;
  payload_rules?: string | null;
  stable_first?: boolean | null;
  stable_first_denominator?: number | null;
  stable_first_promote_requests?: number | null;
  stable_first_requests?: number;
  model_group?: string;
  image_edit_shim?: boolean;
  /**
   * Session affinity for this model: `null`/undefined = inherit the global
   * setting, `true` = always bind a conversation to the channel that served it
   * (prompt cache, multi-turn continuity), `false` = never bind, so requests
   * spread across the pool.
   */
  sticky_session?: boolean | null;
  created_at: string;
  updated_at: string;
}
export interface RouteMember {
  /** Set by automatic probing; distinct from an operator's manual disable. */
  auto_disabled?: boolean;
  id: number;
  route_id: number;
  channel_id: number;
  priority: number;
  weight: number;
  enabled: boolean;
  auto: boolean;
  manual_override: boolean;
  mapping_json?: string;
  group_name?: string;
  fail_count: number;
  cooldown_until?: string;
  last_error?: string;
  created_at: string;
  updated_at: string;
  /** Self-set unit prices per 1k tokens (0 = fall to the model price). */
  price_prompt_per_1k?: number;
  price_completion_per_1k?: number;
  price_cache_per_1k?: number;
  /** Flat charge per call, for upstreams that bill by call. */
  price_per_request?: number;
  /** Context-length ladder and time-of-day windows, as the API carries them:
   *  JSON text, empty when unset. See api/pricingText.ts for the helpers. */
  price_tiers?: string;
  price_schedule?: string;
  // Who wrote this member's billing price: "manual" (operator) or "site"
  // (adopted from the site's own price table), plus when it last changed.
  price_source?: string;
  price_updated_at?: string;
}

/**
 * One rung of a context-length ladder. The rungs apply in ascending ceiling
 * order and the first one the request fits under prices it; a ceiling of 0 is
 * the open-ended rung.
 */
export interface PriceTier {
  max_prompt_tokens: number;
  prompt: number;
  completion: number;
  cache: number;
  per_request: number;
}

/** A recurring window whose multiplier scales a layer's prices. */
export interface PriceWindow {
  /** ISO weekday numbers, 1 = Monday … 7 = Sunday. Empty = every day. */
  days: number[];
  /** Hours in the gateway's local time; equal values mean the whole day. */
  from_hour: number;
  to_hour: number;
  multiplier: number;
}
export interface DownstreamKey {
  user_id?: number;
  id: number;
  name: string;
  enabled: boolean;
  scopes?: string;
  quota_total_tokens?: number;
  quota_used_tokens?: number;
  /**
   * Spend budget in the ledger's unit (0 = unlimited). It is enforced beside
   * the token quota: whichever runs out first refuses the request.
   */
  quota_total_cost?: number;
  quota_used_cost?: number;
  model_allowlist?: string;
  model_denylist?: string;
  expires_at?: string;
  allowed_ips?: string;
  group_name?: string;
  route_group_name?: string;
  /** Persisted billing total for this key (sum of usage_records.cost). */
  cost?: number;
  has_token?: boolean;
  /**
   * The token's masked tail (last four characters), for showing which token a
   * row is without revealing one. Empty when the gateway minted it before the
   * hint was recorded.
   */
  token_hint?: string;
  /** When this token was last used, if the gateway has seen it. */
  last_used_at?: string;
  created_at: string;
}
export interface CreatedDownstreamKey extends DownstreamKey {
  token: string;
}
/** Writable key fields shared by the editor, data source and API client. */
export type KeyUpdateInput = {
  name?: string;
  enabled?: boolean;
  scopes?: string;
  quota_total_tokens?: number;
  quota_total_cost?: number;
  model_allowlist?: string;
  model_denylist?: string;
  expires_at?: string;
  allowed_ips?: string;
  route_group_name?: string;
  group_name?: string;
  reset_used?: boolean;
};

export type KeyCreateInput = Omit<KeyUpdateInput, "enabled" | "reset_used"> & {
  name: string;
  token?: string;
};
export interface UsageSummary {
  request_count: number;
  prompt_tokens: number;
  completion_tokens: number;
  total_tokens: number;
  /** Cache tokens inside the same window (added in v3.1). */
  cache_read_tokens?: number;
  cache_creation_tokens?: number;
  /** Status breakdown inside the same window (added in v3.1). */
  ok_count?: number;
  client_error_count?: number;
  server_error_count?: number;
  other_count?: number;
  /** Persisted billing amount for the selected window (or all time). */
  cost: number;
  /**
   * Mean latency of the successful calls in the same window, in milliseconds.
   * Zero when nothing succeeded (read ok_count to tell that from a 0 ms answer).
   */
  avg_latency_ms?: number;
  /** Legacy field returned by older gateways. */
  estimated_cost?: number;
}
export interface UsageRecord {
  id: number;
  request_id: string;
  downstream_key_id: number;
  channel_id: number;
  model: string;
  path: string;
  stream: boolean;
  prompt_tokens: number;
  completion_tokens: number;
  total_tokens: number;
  cache_read_tokens?: number;
  cache_creation_tokens?: number;
  status: number;
  /** Persisted billing amount; older gateways may omit it. */
  cost?: number;
  created_at: string;
}
/**
 * Fixed-width usage time series. Buckets are epoch-aligned: index i covers
 * `since + i * bucket_seconds`. Labels are formatted client-side so they land
 * in the viewer's timezone.
 */
export interface UsageSeries {
  since: string;
  until: string;
  bucket_seconds: number;
  requests: number[];
  failed: number[];
  tokens: number[];
  prompt_tokens: number[];
  completion_tokens: number[];
  cache_read_tokens: number[];
  cache_creation_tokens: number[];
  cost: number[];
}
/** One row of the per-model usage ranking (aggregated in SQL). */
export interface ModelUsage {
  model: string;
  requests: number;
  total_tokens: number;
  cost: number;
  failed: number;
}
/** Latency distribution over a sample of relay logs. */
export interface LatencyHistogram {
  buckets: number[];
  total: number;
  slow_count: number;
  p50_ms: number;
  p95_ms: number;
  p99_ms: number;
  /** Rows the window held before the newest-first sample cut it down. */
  matched: number;
  sample_size: number;
}
/**
 * One usage record's billing decision, as the relay recorded it. Status is the
 * stored billing_status; evidence is the frozen rule snapshot, or null when the
 * row predates billing rules or its stored snapshot was unreadable.
 */
export interface BillingExplanation {
  status: string;
  evidence: BillingEvidence | null;
}

/**
 * The pricing rule snapshot behind one charge. Every field is optional on
 * purpose: the snapshot is opaque JSON written by whatever relay version
 * metered the call, so the console reads the fields it understands and ignores
 * the rest rather than failing to render a newer or older shape.
 */
export interface BillingEvidence {
  owner?: string;
  revision?: number;
  source?: string;
  usage_source?: string;
  ratio?: number;
  evaluated_at?: string;
  rates?: BillingEvidenceRates;
  cache_read_tokens?: number;
  cache_write_tokens?: number;
  ordinary_input_tokens?: number;
}

/** Rates are USD per 1k tokens (per_request is USD per call). */
export interface BillingEvidenceRates {
  input_per_1k?: number;
  output_per_1k?: number;
  cache_per_1k?: number;
  cache_write_per_1k?: number;
  per_request?: number;
  multiplier?: number;
  timezone?: string;
}

export interface ProxyLog {
  id: number;
  request_id: string;
  channel_id: number;
  route_id?: number;
  route_pattern?: string;
  model: string;
  status: number;
  latency_ms: number;
  attempt: number;
  /**
   * Which same-key re-send this attempt is (0 = the first try on that key).
   * `attempt` counts channel failovers; this counts the re-sends
   * CHANNEL_RETRY_TIMES authorises inside one key.
   */
  key_retries?: number;
  error_brief?: string;
  error_detail?: string;
  downstream_key_id?: number;
  prompt_tokens?: number;
  completion_tokens?: number;
  total_tokens?: number;
  cache_read_tokens?: number;
  cache_creation_tokens?: number;
  first_byte_ms?: number;
  client_family?: string;
  /** The caller's raw User-Agent, the evidence behind client_family. */
  client_ua?: string;
  reasoning_effort?: string;
  /**
   * Set when a capability downgrade rewrote the requested effort before
   * forwarding (e.g. "high" for a client that asked for "max"). Empty when the
   * request went upstream unchanged.
   */
  mapped_reasoning_effort?: string;
  tokens_per_second?: number;
  stream?: boolean;
  path?: string;
  session_key?: string;
  upstream_request_id?: string;
  /**
   * sha256 prefix of the upstream credential that served the attempt, never
   * the key itself. Two attempts sharing it were served by the same upstream
   * key, which is how a channel with a key pool is audited row by row.
   */
  key_fingerprint?: string;
  /**
   * credentials.id of the key that served the attempt. The gateway stores the
   * id, not the secret, so this is what turns "a key whose hash starts 9f2c"
   * into "cc #141". 0/absent on rows written before the column existed.
   */
  upstream_key_id?: number;
  /**
   * The key's display name, resolved server-side from the credential's
   * meta_json at read time (renames show through; a deleted key resolves
   * empty). Present only in list responses.
   */
  upstream_key_name?: string;
  /**
   * The model name this attempt actually sent upstream. Differs from `model`
   * when the route/member rewrote the alias via a `{"real":"…"}` mapping —
   * i.e. whenever one client-facing name is served by several real models.
   */
  upstream_model?: string;
  /**
   * The URL this attempt actually called (scheme + host + path; query and
   * fragment stripped). Differs from `path` whenever a channel endpoint
   * override/map relocated the request, and it is the only record of what a
   * custom-path passthrough (`POST /v1/<anything>`) reached.
   */
  upstream_url?: string;
  created_at: string;
  /** Persisted billing amount, joined from usage_records by request_id. */
  cost?: number;
  /**
   * How that amount was priced: one entry per metered attempt of the request,
   * in attempt order, so a failed-over request that billed twice shows both the
   * decisions. Read-time annotation present only in admin list responses; the
   * member request list never receives it.
   */
  billing?: BillingExplanation[];
  /**
   * The request's failover chain, in the order the gateway walked it: one entry
   * per upstream attempt, the last being the answer the client actually got.
   * One row per request, so a failed-over request shows up once and this is how
   * you read what happened before the answer.
   */
  attempts?: ProxyLogAttempt[];
  /** True when the request made more attempts than the chain cap, and the
   * middle hops were dropped (both ends are always kept). */
  attempts_truncated?: boolean;
}

/**
 * One hop of a request's failover chain — the channel/model tried, what it
 * answered, and the error text if it failed. Derived from the attempt's own
 * proxy_logs row, which is merged into the final one.
 */
export interface ProxyLogAttempt {
  /** Raw proxy_logs row id of this hop. */
  log_id: number;
  /** Failover round (0 = first channel tried). */
  attempt: number;
  /** Which same-key re-send inside that round, if any. */
  key_retries?: number;
  channel_id: number;
  model?: string;
  upstream_model?: string;
  status: number;
  latency_ms: number;
  error_brief?: string;
  error_detail?: string;
  upstream_url?: string;
  created_at: string;
  /** True for the hop whose answer the client received. */
  final?: boolean;
}
export interface DiscoveredModel {
  id: number;
  channel_id: number;
  model_name: string;
  available: boolean;
  source: string;
  latency_ms: number;
  checked_at: string;
}

/** One live-trace frame pushed by GET /admin/relay/live (SSE `request` events). */
export interface LiveTraceRound {
  round: number;
  channel: string;
  status: "running" | "ok" | "failed";
  error?: string;
}
export interface LiveTraceRequest {
  request_id: string;
  status: "running" | "success" | "failed" | "canceled" | "interrupted";
  protocol: string;
  model: string;
  started_at: string;
  duration_ms: number;
  round: number;
  target_channel?: string;
  key_name?: string;
  error?: string;
  /** Streaming (SSE) transfer. */
  stream?: boolean;
  /** Authenticated downstream key name the request arrived on. */
  client_key?: string;
  /** Time to first upstream byte (streams); 0 until known. */
  first_byte_ms?: number;
  /** Client-facing bytes forwarded so far. */
  bytes_written?: number;
  prompt_tokens?: number;
  completion_tokens?: number;
  /** The operator-interrupted request this one most likely retries. */
  retry_of?: string;
  history?: LiveTraceRound[];
}

/**
 * One enabled channel able to serve a route pattern: its own model list, the
 * discovery snapshot, or a name this gateway already serves through it.
 */
export interface ModelChannelMatch {
  channel_id: number;
  channel_name: string;
  /**
   * `routed` means the channel serves the name through an existing route — the
   * matched name is then an alias this gateway renamed, and the forward name is
   * the upstream's own.
   */
  source: "models_csv" | "discovered" | "routed";
  /**
   * The model name the attached member must FORWARD: the matched name for a
   * sibling or a substring hit ("mimo-v2.5-flash" for a route named
   * "mimo-v2.5"), and the upstream name behind a renamed alias.
   */
  model?: string;
}

/**
 * How a route pattern is matched against what a channel serves.
 *
 * `related` accepts the pattern's prefix siblings ("mimo-v2.5-flash");
 * `contains` accepts any name containing it, wherever it sits
 * ("deepseek-ai/deepseek-v4-flash", "cn:deepseek-r1"). Both rewrite the
 * upstream name to whichever name the channel actually serves.
 */
export type ModelMatchMode = "exact" | "related" | "contains";

export interface UnifyVariant {
  channel_id: number;
  channel_name: string;
  model_name: string;
  /** Already served by an existing member — applying skips it. */
  mapped: boolean;
}

/** Normalization rules, applied as a pipeline in this order. */
export type UnifyRule = "account_prefix" | "vendor_prefix" | "date_suffix" | "index_suffix";

export interface UnifyGroup {
  canonical: string;
  variants: UnifyVariant[];
  /** Set when a route with this exact pattern already exists. */
  route_id?: number;
  mapped_count?: number;
  /** Rules this merge actually needed, excluding the always-safe prefix strip. */
  rules?: UnifyRule[];
  /** True when a rule that can conflate different models was needed. */
  risky: boolean;
  /**
   * Enabled routes whose name folds onto this canonical form but is not the
   * canonical name itself — usually an original rebuilt from history. The
   * group stays listed so re-applying can delete those duplicates again.
   */
  exposed_originals?: number;
}

export interface UnifyPreview {
  /** Every merge the enabled rules produce, canonical form already applied. */
  groups: UnifyGroup[];
  /** Originals removed by an applied group and not rebuilt since. */
  deleted: DeletedRoute[];
}

/** One probe run over a selection of (channel, model) pairs. */
export interface ProbeTask {
  id: number;
  status: "running" | "done" | "cancelled";
  total: number;
  completed: number;
  ok_count: number;
  fail_count: number;
  max_tokens: number;
  concurrency: number;
  /** What was sent upstream; runs with different prompts are not comparable. */
  prompt: string;
  started_at: string;
  finished_at: string | null;
}

/** A single probe attempt: one model, on one channel. */
export interface ModelProbeResult {
  id: number;
  task_id: number;
  channel_id: number;
  model: string;
  ok: boolean;
  status_code: number;
  latency_ms: number;
  error?: string;
  probed_at: string;
}

/**
 * Verdict of one route-free upstream check: "does this channel serve this
 * model?". Unlike ModelProbeResult it is never persisted — the connection
 * drawer's 试调 is a look-before-you-adopt action, so it writes no health
 * state and can never take a channel out of rotation.
 */
export interface ChannelModelTestResult {
  model: string;
  ok: boolean;
  status_code: number;
  latency_ms: number;
  error?: string;
}

/** Latest known state of a (channel, model) pair. */
export interface ModelHealth {
  channel_id: number;
  model: string;
  ok: boolean;
  latency_ms: number;
  probed_at: string;
  source: string;
  /** Consecutive probe failures; drives automatic member disabling. */
  consecutive_failures: number;
}

/**
 * External site probe data: what a site publishes about its own models.
 *
 * Read from the site's public status page (Uptime Kuma) or its public price
 * table, so availability can be judged without spending upstream tokens. It is
 * evidence, not a measurement of our own keys: the tool shows it next to our
 * routes and only the operator's apply turns it into routing changes.
 */
export interface SiteProbePolicy {
  ratio_threshold: number;
  min_samples: number;
  low_rounds: number;
  high_rounds: number;
}

/** How a site's model name was tied to one of our routes. */
export type SiteProbeMatch =
  | "exact"
  | "pattern"
  | "member"
  | "normalized"
  /** Matched after dropping the catalog namespace (cn:glm-5.2 -> glm-5.2). */
  | "namespace"
  | "";

export type SiteProbeVerdict = "ok" | "low" | "pending" | "insufficient" | "stale" | "no_data";

/** A price the site publishes for one model, normalized to USD. */
export interface SiteProbePrice {
  quote_id?: number;
  status?: string;
  unit?: QuoteUnit;
  cache_write_per_million?: number;
  mode?: "token" | "fixed";
  /**
   * The currency the site declares for its own price table. The amounts below
   * are in THIS currency; the gateway never converts them.
   */
  currency?: string;
  /** What the site prints ("$", "¥", "¤" for a custom symbol). */
  currency_symbol?: string;
  input_per_million?: number;
  output_per_million?: number;
  cache_read_per_million?: number;
  per_request?: number;
  group_ratio?: number;
  /** The published expression, kept so an unparsed price can be shown as text. */
  raw?: string;
  unparsed?: boolean;
}

export interface SiteProbeRound {
  run_id: number;
  ratio: number;
  samples: number;
  up_count: number;
  weak_evidence?: boolean;
  avg_ping_ms?: number;
  observed_at: string;
  price?: SiteProbePrice;
}

export interface SiteProbeMemberState {
  member_id: number;
  channel_id: number;
  channel_name: string;
  group_name?: string;
  enabled: boolean;
  auto_disabled: boolean;
  /** A route pinned to this member: the store refuses to auto-disable it. */
  single_member?: boolean;
  /** Already carries a price in the billing layer — adoption fills gaps only. */
  has_price?: boolean;
}

export interface SiteProbeRow {
  route: string;
  match: SiteProbeMatch;
  raw_model: string;
  site_id: number;
  site_name: string;
  group_name?: string;
  verdict: SiteProbeVerdict;
  low_streak: number;
  ok_streak: number;
  rounds: SiteProbeRound[];
  members: SiteProbeMemberState[];
  /** No availability data at all — a price-only source. */
  price_only?: boolean;
  source_kind?: string;
  /**
   * Our own relay's record for this (route, site) pair, over the last day: the
   * availability fallback for sites that publish no probe data of their own
   * (which is every New-API price table).
   */
  traffic?: {
    samples: number;
    failures: number;
    ratio: number;
    avg_first_byte_ms?: number;
    window_hours: number;
  };
  /** Where the verdict's evidence came from: the site, our own traffic, or a
   * third-party monitoring directory (last resort, always labelled). */
  availability_source?: "site" | "traffic" | "watchbot" | "";
  /** A third-party directory's reading for the same pair. */
  external?: {
    source: string;
    ratio: number;
    avg_latency_ms?: number;
    first_token_ms?: number;
    tokens_per_second?: number;
    service_state?: string;
    acquisition_state?: string;
    observed_at?: string;
    /** Requests behind the ratio, and when the directory last counted them. */
    request_count?: number;
    success_count?: number;
    failure_count?: number;
    checked_at?: string;
    /** When this gateway last wrote the snapshot the reading came from. */
    snapshot_at?: string;
  };
  /**
   * The model catalog's reference price (USD per 1M), filled only when the site
   * publishes none for this model. It is already the gateway's billing fallback,
   * so it is display-only: adopting it per member would just duplicate it.
   */
  catalog_price?: {
    mode?: "token" | "fixed";
    currency?: string;
    currency_symbol?: string;
    input_per_million?: number;
    output_per_million?: number;
    cache_read_per_million?: number;
    per_request?: number;
    raw?: string;
    unparsed?: boolean;
  };
  /**
   * The newest price the site published for this model, normalized to USD.
   * Evidence: it reaches the billing layer only when an operator adopts it.
   */
  observed_price?: SiteProbePrice;
}

export interface SiteProbeUnmatched {
  site_id: number;
  site_name: string;
  raw_model: string;
  group_name?: string;
  ratio: number;
  samples: number;
  price?: SiteProbePrice;
}

/** One collection round for one site, as the collect endpoint reports it. */
export interface SiteProbeRun {
  site_id: number;
  source_kind?: string;
  /** "ok" | "failed" | "running". */
  status: string;
  /** Model records this round stored; 0 with status "ok" is an empty source. */
  monitor_count: number;
  /** Why a failed round failed, in the upstream's own words. */
  error?: string;
}

export interface SiteProbeSiteStatus {
  site_id: number;
  site_name: string;
  probe_source_kind?: string;
  probe_source_url?: string;
  probe_source_enabled: boolean;
  probe_last_run_at?: string;
  probe_last_error?: string;
  last_run_status?: string;
  monitor_count: number;
  /** Stored settings blob (auto-apply + thresholds), echoed as stored. */
  probe_source_config?: string;
  /** This site applies its own verdicts every round. */
  auto_apply: boolean;
  policy: SiteProbePolicy;
  /** The source is derived from the platform (no hand-typed URL). */
  probe_auto?: boolean;
}

export interface SiteProbeReport {
  policy: SiteProbePolicy;
  rows: SiteProbeRow[];
  /**
   * Every enabled route pattern. Global on purpose: the panel only offers
   * "attach" for a name no route carries yet, and the report itself may be
   * scoped to one site.
   */
  routes: string[];
  unmatched: SiteProbeUnmatched[];
  /**
   * Models a site publishes whose name matches one of our routes, but that
   * route has no member on this site. Reported as a candidate — something to
   * attach — never as a reading: there is nothing here to judge or disable.
   */
  name_only: SiteProbeNameOnly[];
  sites: SiteProbeSiteStatus[];
  generated_at: string;
}

/** A name collision with a route we serve elsewhere: a candidate, not a reading. */
export interface SiteProbeNameOnly {
  site_id: number;
  site_name: string;
  raw_model: string;
  route: string;
  match: SiteProbeMatch;
  group_name?: string;
  ratio: number;
  samples: number;
  price?: SiteProbePrice;
}

/** One routing change the site-probe policy proposes (or applied). */
export interface SiteProbeAction {
  route: string;
  site_id: number;
  site_name: string;
  channel_id: number;
  channel_name: string;
  kind: "disable" | "recover";
  reason: string;
  members_moved: number;
  /** Set when nothing moved: single_member, not_disableable, nothing_to_recover. */
  skipped?: string;
}

/** What adopting an observed price wrote, per member. */
export interface SiteProbeAdoptResult {
  member_id: number;
  adopted?: string[];
  /** Set when nothing was written: no_price, already_priced. */
  skipped?: string;
}

/** One site from a public monitoring directory, matched against our sites. */
export interface SiteProbeCatalogEntry {
  name: string;
  url: string;
  /** "" = pricing-shaped, the auto source derived from the platform covers it. */
  kind: "uptime_kuma" | "newapi" | "sub2api_transit" | "auto" | "";
  models?: number;
  /** create | update | skip (a custom source already configured). */
  action: string;
  existing_site?: string;
}

/** What a pasted URL turned out to be, with a preview of its data. */
export interface SiteProbeDetection {
  kind: "uptime_kuma" | "newapi" | "sub2api_transit";
  url: string;
  base?: string;
  slug?: string;
  title?: string;
  groups?: { id: number; name: string }[];
  monitors?: {
    id: string;
    name: string;
    type: string;
    group_name: string;
    samples: number;
    up_count: number;
    ratio: number;
    avg_ping_ms?: number;
    weak_evidence: boolean;
  }[];
  price_count?: number;
  price_unparsed?: number;
  /** Sub2API transit: which snapshot shape the site serves and what it reports. */
  transit_mode?: "v1" | "v2";
  transit_homepage?: string;
  transit_readings?: {
    name: string;
    type: string;
    group_name?: string;
    samples: number;
    up_count: number;
    ratio: number;
    avg_ping_ms?: number;
    weak_evidence: boolean;
  }[];
}

/** Probe scope. Empty arrays mean "everything". */
export interface ProbeStartRequest {
  channel_ids?: number[];
  models?: string[];
  /** User message sent upstream; omitted means the built-in default. */
  prompt?: string;
  max_tokens?: number;
  concurrency?: number;
  /**
   * Consecutive failures after which a member is disabled for this run.
   * Omitted or 0 leaves routing untouched.
   */
  auto_disable_after?: number;
}

export interface UnifyApplyResult {
  routes_created: number;
  members_created: number;
  members_skipped: number;
  routes_deleted: number;
  batch_count: number;
}

/** One applied group, kept so it can be reverted later. */
export interface UnifyBatch {
  id: number;
  canonical: string;
  route_id: number;
  routes_created: number;
  members_created: number;
  routes_deleted: number;
  created_at: string;
  /** Set once the batch has been reverted. */
  undone_at?: string;
}

/** An original model name removed by an applied group, rebuildable on its own. */
export interface DeletedRoute {
  batch_id: number;
  canonical: string;
  route_id: number;
  model_name: string;
  deleted_at: string;
  /** True for the older scheme: the batch parked the route (disabled) instead of deleting it. */
  parked?: boolean;
  /** True once this removal has been reverted (single rebuild or batch undo). */
  rebuilt: boolean;
}

export interface UnifyOp {
  id: number;
  batch_id: number;
  seq: number;
  op: "route_created" | "member_created" | "route_archived" | "route_deleted" | "route_enabled";
  route_id: number;
  member_id?: number;
  prev_enabled?: boolean;
  model_name?: string;
  undone: boolean;
}

/** One console aggregate model: a public name whose route fans out to several picked models. */
export interface ModelAggregate {
  id: number;
  name: string;
  route_id?: number;
  note?: string;
  created_at?: string;
  updated_at?: string;
  /** False when the route behind the aggregate was deleted through the route editor. */
  route_alive?: boolean;
}
export interface ModelMetadata {
  id?: number;
  model_name: string;
  context_window: number;
  input_modalities: string;
  output_modalities: string;
  supports_thinking: number; // -1 unknown, 0 no, 1 yes
  vendor: string;
  notes: string;
  /** Self-set unit prices per 1k tokens (0 = no model-level price). */
  price_prompt_per_1k?: number;
  price_completion_per_1k?: number;
  price_cache_per_1k?: number;
  /** Flat charge per call, for upstreams that bill by call. */
  price_per_request?: number;
  /** Context-length ladder and time-of-day windows as JSON text; empty = unset. */
  price_tiers?: string;
  price_schedule?: string;
  updated_at?: string;
}

/**
 * Protocol-level capability: which endpoint to call, which encoding it wants,
 * how many input images it accepts. Distinct from ModelMetadata, which
 * describes *what* a model is (context window, vendor, price).
 */
export interface ModelCapability {
  model: string;
  kind: string;
  provider: string;
  endpoints: string[];
  input_formats: string[];
  input_modalities: string[];
  output_modalities: string[];
  max_input_images: number;
  supports_stream: boolean;
  supports_tools: boolean;
  supports_json_mode: boolean;
  async_task: boolean;
  size_options: string;
  /**
   * builtin | discovery | manual | catalog — manual rows survive both discovery
   * re-tagging and catalog syncs; catalog rows are owned by the sync service.
   */
  source: string;
  notes: string;
  updated_at?: string;
  /** True when no registry row exists and the answer came from the classifier. */
  resolved_by_builtin?: boolean;
}

/** One field a catalog sync would rewrite, already rendered as strings. */
export interface CatalogFieldChange {
  field: string;
  from: string;
  to: string;
}

/**
 * The planned outcome for one model. Each action is one of create | refresh |
 * fill | skip_manual | disabled | unchanged.
 */
export interface CatalogPreviewItem {
  model: string;
  found: boolean;
  sources: string[];
  capability_action: string;
  capability_source: string;
  capability_kind: string;
  capability_changes?: CatalogFieldChange[];
  metadata_action: string;
  metadata_changes?: CatalogFieldChange[];
  price_action: string;
  price_changes?: CatalogFieldChange[];
}

/** A dry run of a catalog sync: what it would write, model by model. */
export interface CatalogPreview {
  items: CatalogPreviewItem[];
  requested: number;
  matched: number;
  missing: number;
  sources: string[];
  errors?: string[];
  prices_enabled: boolean;
  fetched: boolean;
}

/** The outcome recorded by the last applied sync. */
export interface CatalogSyncState {
  synced_at: string;
  requested: number;
  matched: number;
  capabilities: number;
  metadata: number;
  prices: number;
  skipped_manual: number;
  missing: number;
  sources: string[];
  errors?: string[];
}

export interface CatalogStatus {
  /** Null until the first sync runs. */
  state: CatalogSyncState | null;
  sources: string[];
  /** True when a background sweep is configured. */
  scheduled: boolean;
  prices_enabled: boolean;
}

/**
 * What a sync is allowed to write. Omitted fields default to on; prices are
 * separate because writing them changes what a request costs.
 */
export interface CatalogPolicyInput {
  models?: string[];
  capabilities?: boolean;
  metadata?: boolean;
  prices?: boolean;
}

export interface ErrorPassRule {
  id?: number;
  name: string;
  status_code: number; // 0 = any 4xx
  keyword: string;
  model_glob: string;
  channel_id: number; // 0 = all
  action: "passthrough" | "rewrite" | "ignore_monitor";
  rewrite_to: number;
  enabled: boolean;
  created_at?: string;
  updated_at?: string;
}

export interface AlertRule {
  id?: number;
  name: string;
  metric: string;
  operator: "gt" | "gte" | "lt" | "lte" | "eq" | "neq";
  threshold: number;
  window_seconds: number;
  sustained_seconds: number;
  cooldown_seconds: number;
  level: string;
  enabled: boolean;
  created_at?: string;
  updated_at?: string;
}

export interface SearchHits {
  channels: { id: number; name: string; url: string }[];
  routes: { id: number; model: string; status: string }[];
  credentials: { id: number; name: string; kind: string; site_id: number }[];
  logs: {
    id: number;
    request_id: string;
    model: string;
    channel_id: number;
    status: number;
    created_at: string;
    upstream_request_id: string;
    key_fingerprint: string;
  }[];
}

export interface DBGCResult {
  route_members: number;
  proxy_logs: number;
  discovered_models: number;
  checkin_logs: number;
  usage_records: number;
  balance_history: number;
  decision_snapshots: number;
  channel_health_history: number;
  channel_model_blocks: number;
  redemption_codes: number;
  error_passthrough_rules: number;
  freelist_pages: number;
  page_size: number;
  vacuum_freed_bytes: number;
  vacuumed: boolean;
}

export interface PromptGuardRule {
  id?: number;
  name: string;
  pattern: string;
  action: "mask" | "reject" | "exclude";
  replacement?: string;
  exclude_channels?: string;
  channel_scope: number;
  enabled: boolean;
  created_at?: string;
  updated_at?: string;
}

export interface HealthPoint {
  id: number;
  channel_id: number;
  ok: boolean;
  latency_ms: number;
  verdict: string;
  probed_at: string;
}

export interface HealthSummaryItem {
  channel_id: number;
  total: number;
  ok: number;
  availability: number;
}
export interface CheckinLog {
  id: number;
  site_id: number;
  credential_id: number;
  source: string;
  status: "success" | "failed" | "skipped";
  category: string;
  message: string;
  reward?: string;
  latency_ms: number;
  ran_at: string;
}
export interface AuditEvent {
  id: number;
  request_id?: string;
  actor_kind: string;
  actor_id?: number;
  action: string;
  resource_kind?: string;
  resource_id?: number;
  outcome: string;
  status_code: number;
  category?: string;
  created_at: string;
}
export interface BackupRecord {
  id: number;
  name: string;
  status: string;
  size_bytes: number;
  checksum: string;
  duration_ms: number;
  category?: string;
  created_at: string;
}

/** Effective runtime parameters (editable subset + env bootstrap). Secrets never included. */
export interface RuntimeEditableSettings {
  retry_times: number;
  cross_channel_failover_enabled: boolean;
  cooldown_seconds: number;
  fault_protection_enabled: boolean;
  checkin_enabled: boolean;
  checkin_cron: string;
  relay_rate_per_minute: number;
  relay_rate_burst: number;
  admin_rate_per_minute: number;
  admin_rate_burst: number;
  audit_retention_days: number;
  audit_retention_rows: number;
  channel_auto_disable_threshold: number;
  routing_latency_aware: boolean;
  routing_error_aware: boolean;
  recovery_probe_enabled: boolean;
  recovery_probe_interval_seconds: number;
  stable_first_enabled: boolean;
  stable_first_denominator: number;
  stable_first_promote_requests: number;
  routing_concurrency_enabled: boolean;
  routing_concurrency_limit: number;
  webhook_url?: string;
  proxy_url?: string;
  max_concurrent?: number;
  discovery_cron?: string;
  db_gc_cron?: string;
  /** Scheduled model probing. Empty cron = schedule off. */
  probe_cron?: string;
  probe_prompt?: string;
  probe_max_tokens: number;
  probe_concurrency: number;
  /** Consecutive failures before a member is disabled; 0 = report only. */
  probe_auto_disable: number;
  probe_channels: number[];
  probe_models: string[];
  webhook_throttle_seconds: number;
  sticky_enabled: boolean;
  sticky_ttl_minutes: number;
  alert_config_json?: string;
  alert_sweep_interval_seconds: number;
  alert_daily_summary_interval_seconds: number;
  health_sweep_enabled: boolean;
  health_sweep_interval_seconds: number;
  health_sweep_jitter_seconds: number;
  health_sweep_degraded_ms: number;
  health_sweep_concurrency: number;
  health_sweep_timeout_seconds: number;
  channel_retry_times: number;
  /**
   * Replay image writes (images/edits, images/generations, variations) across
   * keys and channels. Off by default: a billable generation must never be
   * replayed, because the first upstream may already have charged it. On, only
   * failures that provably preceded generation are replayed (429/503/529/530
   * and outright rejections); 5xx, 504 and timeouts still stop after one try.
   */
  images_failover_enabled: boolean;
  /**
   * The warned tier of that switch: also replay 5xx answers other than 504,
   * which may arrive after the picture was generated and billed. Inert unless
   * `images_failover_enabled` is on.
   */
  images_failover_include_ambiguous: boolean;
  /**
   * Blunt tier: replay 504, transport timeouts, dead streams and empty 2xx as
   * well — every failure where the upstream may already hold a finished picture
   * and a charge. Only meaningful while `images_failover_enabled` is on.
   */
  images_failover_include_uncertain: boolean;
  /** Gateway may query GitHub for newer releases to power the update badge. */
  update_check_enabled: boolean;
  /** Sync mode newly created channels inherit when the request omits it. */
  default_model_sync_mode: "auto" | "manual";
  /**
   * External site-probe collection cadence. Sites publish their own probe data
   * at very different rates, so how often the gateway reads those pages is a
   * setting rather than a constant (defaults: 900s + 120s jitter).
   */
  // Keepalive: the master switch, how often a round asks whether anything is
  // due, and the window used by a site that has none of its own. The per-site
  // window is data, edited on the connections page.
  keepalive_enabled: boolean;
  keepalive_check_interval_seconds: number;
  keepalive_default_idle_days: number;
  site_probe_interval_seconds: number;
  site_probe_jitter_seconds: number;
  /**
   * Upstream notice-board reader cadence (internal/sitenews), in seconds.
   * Unlike the site-probe pair, 0 is a real value: the scheduled read is off
   * and only the overview's refresh button reads boards. -1 means unset and
   * resolves server-side to the deployment default.
   */
  site_news_interval_seconds: number;
  // Outbound client limits: 0 = the deployment default (OUTBOUND_* in the env),
  // and a non-zero value is a live override.
  outbound_connect_timeout_seconds: number;
  outbound_header_timeout_seconds: number;
  outbound_image_header_timeout_seconds: number;
  outbound_tls_timeout_seconds: number;
  outbound_max_idle_conns: number;
  outbound_max_idle_conns_per_host: number;
  // /v1 request-body ceilings in MB: 0 = the deployment default
  // (RELAY_MAX_BODY_MB / RELAY_MAX_IMAGE_MB), non-zero = live override.
  relay_max_body_mb: number;
  relay_max_image_mb: number;
}

export interface SelfUpdateStatus {
  target?: string;
  started_at?: number;
  /** The build the update started from, so another browser can confirm a
   *  tracked-tag handoff (see updateLanded). */
  from?: string;
  available: boolean;
  running: boolean;
  phase: "idle" | "checking" | "pulling" | "starting-successor" | "handoff" | "failed";
  /** "compose" is the updater sidecar: it re-reads the deployment file, so env
   *  changes land with the image. "watchtower" updates the container from its
   *  own inspect data, so env changes never reach it. "socket" is the gateway
   *  holding the socket itself. */
  mode?: "compose" | "watchtower" | "socket" | "none";
  error?: string;
  /** The floating image tag the executor updates, when one is set. */
  tracking_tag?: string;
  /** Which release channel that tag delivers: "stable", "beta", or "" for a
   *  pin. The tag decides what can be installed, not a console preference. */
  tracking_channel?: "stable" | "beta" | "";
  /** Where the compose updater runs (its project directory). */
  updater_project?: string;
  /** Non-empty when this container's environment predates the deployment file:
   *  the console shows the one command that fixes it. Empty means aligned. */
  deployment_step?: "compose_recreate";
  /** The previous compose-updater run. A failed update otherwise leaves the old
   *  container running with no explanation anywhere the operator looks. */
  last_result?: {
    target?: string;
    exit_code: number;
    started_at?: number;
    finished_at?: number;
    pull?: string;
    up?: string;
    log?: string;
  };
}

export interface UpdateCheckStatus {
  channel?: "stable" | "beta";
  enabled: boolean;
  current: string;
  latest: string;
  has_update: boolean;
  release_url: string;
  /** Release body (markdown) from GitHub, shown in the update dialog. */
  notes?: string;
  checked_at?: string;
  error?: string;
}

/** One environment variable the process read at startup, with the value it is
 *  actually running with. Read-only: the environment layer is fixed for the
 *  life of the container. */
export interface DeploymentParameter {
  key: string;
  kind: string;
  value: string;
  from_env: boolean;
  secret: boolean;
}

export interface RuntimeSettings {
  source: "environment" | "admin_override" | string;
  has_override: boolean;
  note: string;
  editable: RuntimeEditableSettings;
  env_bootstrap: RuntimeEditableSettings;
  updated_at?: string;
  server_http_addr: string;
  data_dir: string;
  backup_dir: string;
  plugins_dir: string;
  metrics_token_masked: string;
  deployment_parameters: DeploymentParameter[];
}

export interface RoutingCandidate {
  upstream_model?: string;
  member: RouteMember;
  channel: Channel;
  credential_usable: boolean;
}
export interface RouteOverview {
  route: Route;
  members: RoutingCandidate[];
}
interface RouteEvaluation {
  candidate: RoutingCandidate;
  eligible: boolean;
  reasons: string[];
  score?: number;
}
export interface RouteExplanation {
  model: string;
  requested_group?: string;
  route_group?: string;
  group_fallback?: boolean;
  route_id: number;
  routing_mode?: string;
  evaluated_at: string;
  selected_priority?: number;
  candidates: RouteEvaluation[];
  session_key?: string;
  sticky_channel_id?: number;
  sticky_hit?: boolean;
  sticky_reason?: string;
  retry_times_override?: number;
  channel_retry_times_override?: number;
}

interface StickyStats {
  bound_sessions: number;
  hits: number;
  binds: number;
  escapes: number;
}
interface StickyEntry {
  key: string;
  channel_id: number;
  expires_at: string;
}
export interface StickySnapshot {
  enabled: boolean;
  stats: StickyStats;
  entries: StickyEntry[];
  ttl_seconds: number;
}

export interface ProbeResult {
  channel_id: number;
  adapter: string;
  models: string[];
  latency_ms: number;
  checked_at: string;
}
export interface AccountProbeResult {
  channel_id: number;
  credential_id: number;
  username: string;
  display_name?: string;
  platform_user_id?: number;
  quota?: number;
  used_quota?: number;
  latency_ms: number;
  checked_at: string;
}
interface ModelPrice {
  model: string;
  currency?: string;
  price_usd?: number;
  mode?: "fixed" | "token" | "legacy";
  ratio?: number;
  quota_per_1m?: number;
}
export interface FinanceItem {
  channel_id: number;
  account_id?: number;
  site_id?: number;
  balance_known?: boolean;
  balance_status?: "known" | "unknown" | "stale" | "refresh_failed";
  unit?: QuoteUnit;
  observed_at?: string;
  refresh_error?: string;
  upstream_group?: string;
  quotes?: Record<string, PriceQuote>;
  balance: number;
  quota_total?: number;
  quota_used?: number;
  quota_per_unit: number;
  prices: Record<string, ModelPrice>;
}
export interface SyncKeysResult {
  channel_id: number;
  listed: number;
  created_credentials: number;
  reused_credentials: number;
  skipped_masked: number;
  /** Local api_key credentials removed because their upstream token no longer exists. */
  deleted_credentials?: number;
  empty_list?: boolean;
  category?: string;
  message?: string;
  attached_credential_id?: number;
  created_channels?: number;
  updated_channels?: number;
  group_channels?: Array<{
    group: string;
    channel_id: number;
    credential_id: number;
    name: string;
    status: string;
  }>;
  items: Array<{
    name?: string;
    group?: string;
    credential_id?: number;
    enabled?: boolean;
    status: string;
    category?: string;
  }>;
}
export interface CreateUpstreamKeyResult {
  credential_id: number;
  name: string;
  group: string;
  category: string;
  message: string;
}
export interface RefreshResult extends ProbeResult {
  created_routes: number;
  created_members: number;
  deleted_members: number;
  deleted_routes: number;
}
export interface ChannelPingResult {
  channel_id: number;
  reachable: boolean;
  latency_ms?: number;
  status_code?: number;
  error?: string;
  checked_at?: string;
}
export interface RefreshSummary {
  items: Array<{ channel_id: number; result?: RefreshResult; error?: string }>;
  success_count: number;
  failure_count: number;
}
export interface RunResult {
  site_id: number;
  credential_id: number;
  source: string;
  status: string;
  category: string;
  message: string;
  reward?: string;
  latency_ms: number;
  ran_at: string;
}
export interface RunSummary {
  items: RunResult[];
  success_count: number;
  failure_count: number;
  skipped_count: number;
}
export interface ImportResult {
  created_count: number;
  updated_count: number;
  adopted_count: number;
  channel_ids: number[];
  discovery: Array<{ channel_id: number; status: string; category?: string }>;
  discovery_success_count: number;
  discovery_failure_count: number;
  checkin_capable_count?: number;
  missing_api_key_count?: number;
  relay_ready_count?: number;
  key_sync_success_count?: number;
  key_sync_failure_count?: number;
  key_sync_skipped_count?: number;
  key_sync?: Array<{
    channel_id: number;
    status: string;
    category?: string;
    created?: number;
    reused?: number;
    masked?: number;
  }>;
  items?: Array<{
    channel_id: number;
    credential_kind?: string;
    checkin_capable: boolean;
    has_api_key: boolean;
    discovery_status?: string;
    discovery_category?: string;
  }>;
  /** Rows the document carried that could not be imported. */
  skipped?: Array<{ index: number; name?: string; reason: string }>;
}
export interface ExchangeEnvelope {
  format: string;
  version: number;
  exported_at: string;
  importable: boolean;
  items: Array<Record<string, unknown>>;
  skipped?: Array<{ channel_id: number; name: string; reason: string }>;
}

export interface PluginRecord {
  id: string;
  version: string;
  status: string;
  enabled: boolean;
  source?: string;
  checksum?: string;
  installed_at?: string;
  enabled_at?: string;
  meta_json?: string;
}

/** Combined store view: core orientation cards + add-ons + orphans. */
export interface ModuleStatus {
  id: string;
  name: string;
  version: string;
  description?: string;
  kind: "core" | "addon" | string;
  unlocks?: string[];
  capabilities?: string[];
  source?: string;
  installed: boolean;
  enabled: boolean;
  can_toggle: boolean;
  open_path?: string;
  config_fields?: PluginConfigField[];
  has_config?: boolean;
}

/** One manifest-declared plugin configuration input. */
export interface PluginConfigField {
  key: string;
  type?:
    "string" | "text" | "number" | "bool" | "select" | "secret" | "model" | "model_groups" | string;
  label?: string;
  description?: string;
  required?: boolean;
  secret?: boolean;
  default?: unknown;
  options?: string[];
  /** Tucked into a collapsed group by the console; the plugin's manifest decides. */
  advanced?: boolean;
}

/**
 * One intercept hook a plugin currently serves. A hook lets a plugin see and
 * rewrite traffic the gateway would otherwise handle on its own: which model a
 * request routes to, the request body sent upstream, or the answer returned.
 */
export interface PluginHookStatus {
  plugin_id: string;
  plugin_name?: string;
  /** route | request | response */
  point: string;
  path: string;
  match_models: string[];
  timeout_ms: number;
  priority: number;
  /** The circuit breaker is open; the hook is being skipped. */
  tripped?: boolean;
}

/** GET /admin/plugins/{id}/config response. */
export interface PluginConfigResponse {
  id: string;
  config: string;
  fields: PluginConfigField[];
  has_config: boolean;
}

/** One generic external check-in site (non-New-API, cookie-authenticated). */
export interface ExternalCheckin {
  site_id: number;
  credential_id: number;
  name: string;
  base_url: string;
  checkin_path?: string;
  checkin_method?: string;
  headers?: Record<string, string>;
  /**
   * Optional request body. Campaign sites take the day as an argument; the
   * literal {{today}} is expanded to the check-in day (CHECKIN_TZ) at run time.
   */
  checkin_body?: string;
  checkin_enabled: boolean;
  has_cookie: boolean;
}

export type WebDAVSyncMode = "incremental" | "replace";

export interface WebDAVUploadResult {
  status: string;
  target_url?: string;
  bytes?: number;
  encrypted?: boolean;
  category?: string;
  message?: string;
}

export type WebDAVSyncDirection = "download" | "upload";

export interface WebDAVSyncResult {
  status: string;
  direction?: WebDAVSyncDirection;
  source: string;
  fetched_at: string;
  target_url?: string;
  bytes?: number;
  encrypted?: boolean;
  category?: string;
  message?: string;
  latency_ms?: number;
  import?: ImportResult;
  upload?: WebDAVUploadResult;
}

export interface WebDAVStatus {
  configured: boolean;
  download_configured?: boolean;
  upload_configured?: boolean;
  scheduler_armed: boolean;
  download_scheduler_armed?: boolean;
  upload_scheduler_armed?: boolean;
  target_url?: string;
  upload_target_url?: string;
  last?: WebDAVSyncResult;
  last_download?: WebDAVSyncResult;
  last_upload?: WebDAVSyncResult;
  in_progress: boolean;
  source?: string;
  enabled?: boolean;
  upload_enabled?: boolean;
  url?: string;
  username?: string;
  has_password?: boolean;
  has_backup_password?: boolean;
  upload_url?: string;
  upload_username?: string;
  has_upload_password?: boolean;
  has_upload_backup_password?: boolean;
  cron?: string;
  download_cron?: string;
  upload_cron?: string;
}

export interface WebDAVSettings {
  enabled: boolean;
  upload_enabled: boolean;
  url: string;
  username: string;
  has_password: boolean;
  has_backup_password: boolean;
  upload_url: string;
  upload_username: string;
  has_upload_password: boolean;
  has_upload_backup_password: boolean;
  cron: string;
  download_cron: string;
  upload_cron: string;
  download_scheduler_armed: boolean;
  upload_scheduler_armed: boolean;
  download_configured: boolean;
  upload_configured: boolean;
  configured: boolean;
  scheduler_armed: boolean;
  source: string;
  target_url?: string;
  upload_target_url?: string;
  updated_at?: string;
}

export interface WebDAVSettingsUpdate {
  enabled: boolean;
  upload_enabled: boolean;
  url: string;
  username: string;
  password?: string;
  backup_password?: string;
  upload_url: string;
  upload_username: string;
  upload_password?: string;
  upload_backup_password?: string;
  cron?: string;
  download_cron?: string;
  upload_cron?: string;
  clear_password?: boolean;
  clear_backup_password?: boolean;
  clear_upload_password?: boolean;
  clear_upload_backup_password?: boolean;
}

export interface ModelChangeMember {
  member_id: number;
  route_id: number;
  route_name: string;
  model_pattern: string;
  channel_id: number;
  upstream_model: string;
  group_name: string;
  /** False for a wildcard binding with no constant rewrite: it answers for
   *  every model the pattern matches, so deleting it takes those down too. */
  deletable: boolean;
}
export interface ModelChange {
  id: number;
  channel_id: number;
  channel_name: string;
  model_name: string;
  kind: "added" | "removed";
  status: "pending" | "ignored" | "applied" | "resolved";
  detected_at: string;
  candidates: string[];
  members: ModelChangeMember[];
  // Confidence signals (removals): confirmed = missing from several
  // consecutive complete syncs; partial_keys = the snapshot ran with only
  // some API keys answering (possible false positive); flap_count = repeated
  // disappearances inside the flap window; runtime_blocked = the relay's
  // upstream reported this channel × model as not found at request time.
  confirmed?: boolean;
  miss_count?: number;
  partial_keys?: boolean;
  flap_count?: number;
  runtime_blocked?: boolean;
  blocked_at?: string;
  /** Pending addition whose model is already wired into the channel. */
  adopted?: boolean;
}
export interface ModelChangesResponse {
  items: ModelChange[];
  summary: {
    added: number;
    removed: number;
    affected_routes: number;
    confirmed: number;
  };
}
export interface ModelReplacementRequest {
  change_ids: number[];
  member_ids: number[];
  target_channel_id: number;
  target_model: string;
  preview_token?: string;
}
export interface ModelReplacementPreview {
  preview_token: string;
  items: Array<{
    member_id: number;
    route_id: number;
    route_name: string;
    model_pattern: string;
    source_channel_id: number;
    source_model: string;
    target_channel_id: number;
    target_model: string;
  }>;
}
export interface ModelDiscardRequest {
  change_ids: number[];
  member_ids: number[];
  preview_token?: string;
}
export interface ModelDiscardItem {
  member_id: number;
  route_id: number;
  route_name: string;
  model_pattern: string;
  group_name: string;
  channel_id: number;
  upstream_model: string;
  /** The route's total member count, the discarded one included. */
  route_members: number;
  /** True when this binding is one of the route's last: the route goes too. */
  route_deleted: boolean;
}
export interface ModelDiscardPreview {
  preview_token: string;
  /** Route rows deleted because every member of theirs is discarded. */
  routes: number;
  items: ModelDiscardItem[];
}

// ---------------------------------------------------------------------------
// Keepalive
// ---------------------------------------------------------------------------

/**
 * The resolved keepalive window for one channel. Every value here has already
 * been through the channel > site > global chain, so the page shows what the
 * next round will actually do rather than what one layer happens to hold.
 */
export interface KeepaliveConfig {
  enabled: boolean;
  idle_days: number;
  safety_margin_days: number;
  prompt?: string;
  max_tokens?: number;
  daily_cap?: number;
  quiet_hours?: string;
}

export interface KeepaliveTarget {
  site_id: number;
  site_name: string;
  channel_id: number;
  channel_name: string;
  /** The model a keepalive call would use; empty means "cannot keepalive". */
  model: string;
  /** The site's own keepalive model, empty when nothing is pinned (automatic). */
  site_model?: string;
  /** What this channel advertised when its list was last fetched. */
  candidates?: string[];
  call_policy: string;
  config: KeepaliveConfig;
  /** The newest real call on this account. Absent = never called. */
  last_call_at?: string;
  sends_today: number;
  /** Set when the channel cannot be called at all (nothing fetched, none set). */
  skip_reason?: string;

  // Computed by the server against its own clock, so the page cannot disagree
  // with the scheduler about what "idle" means.
  idle_days: number;
  remaining_days: number;
  ready: boolean;
  never_called: boolean;
}

export interface KeepaliveStatus {
  targets: KeepaliveTarget[];
  now: string;
}

export interface KeepaliveRound {
  Checked: number;
  Sent: number;
  Failed: number;
  Skipped: number;
  NotReady: number;
}

export interface KeepaliveEvent {
  id: number;
  site_id: number;
  site_name: string;
  channel_id: number;
  channel_name: string;
  model: string;
  form: string;
  reason: string;
  ok: boolean;
  status_code: number;
  error?: string;
  created_at: string;
}

/** What one site's policy/window editor writes (PUT /admin/keepalive/sites/{id}). */
export interface SiteKeepaliveInput {
  call_policy: string;
  keepalive_enabled: boolean;
  keepalive_idle_days: number;
  keepalive_safety_margin_days: number;
  keepalive_model: string;
  keepalive_prompt: string;
  keepalive_max_tokens: number;
  keepalive_daily_cap: number;
  keepalive_quiet_hours: string;
}

/**
 * What one upstream site published on its own notice board, as the gateway read
 * it. The site owns the text and the date; `first_seen_at` is the gateway's own
 * clock and is what the console marks as new.
 */
export interface SiteAnnouncement {
  id: number;
  site_id: number;
  site_name: string;
  upstream_id: string;
  content: string;
  extra?: string;
  kind?: string;
  published_at: string;
  first_seen_at: string;
  fetched_at: string;
}

/** GET /admin/site-news: the feed plus what it covers. */
export interface SiteNewsFeed {
  items: SiteAnnouncement[];
  sites: { readable: number; reported: number };
  /** Muted board-readable sites, listed so the console can resume them. */
  disabled_sites?: { id: number; name: string }[];
  last_fetched?: string;
}

/** POST /admin/site-news/refresh: what one read of every board did. */
export interface SiteNewsRefresh {
  sites: number;
  fetched: number;
  failed: number;
  added: number;
  errors?: string[];
  at: string;
}

/**
 * One API key's answer to "does the upstream still take you"
 * (POST /admin/discovery/channels/{id}/keys/test).
 *
 * `category` uses the same vocabulary a failed probe publishes, so the console
 * translates it with the one map it already has.
 */
export interface ChannelKeyTestResult {
  credential_id: number;
  ok: boolean;
  category?: string;
  error?: string;
  model_count: number;
  sample?: string[];
  latency_ms: number;
}

/** What one 测活 round did across the keys it was asked about. */
export interface ChannelKeyTestReport {
  results: ChannelKeyTestResult[];
  ok: number;
  failed: number;
  tested: number;
}

export interface AvailabilityBucket {
  at: string;
  samples: number;
  ok: number;
  failed: number;
  ignored: number;
}
export interface AvailabilitySeries {
  source: "traffic" | "probe" | "site" | "watchbot" | "requests";
  scope: string;
  samples: number;
  ok: number;
  failed: number;
  ignored: number;
  ratio: number | null;
  last_at?: string;
  stale: boolean;
  buckets: AvailabilityBucket[];
  paths: string[];
}
export interface AvailabilityItem {
  member_id?: number;
  route_id?: number;
  channel_id?: number;
  site_id?: number;
  model: string;
  primary: AvailabilitySeries | null;
  evidence: AvailabilitySeries[];
  ambiguous?: boolean;
}
export interface AvailabilityReport {
  members: AvailabilityItem[];
  models: AvailabilityItem[];
  routes: AvailabilityItem[];
  since: string;
  until: string;
}
export interface SiteObservation {
  id: string;
  site_id: number;
  raw_model: string;
  monitor_id?: string;
  group_name?: string;
  price: SiteProbePrice;
  observed_at: string;
  /** The site's own published reading — what the panel's filters count. */
  series: AvailabilitySeries;
  /**
   * Every reading behind this row, in the order the console shows them: our own
   * traffic, our probes, the site's own word, then the third-party directory.
   * The same four the model page shows for the same model.
   */
  evidence: AvailabilitySeries[];
  /** The reading the table cell quotes (the first unstale one with a ratio). */
  primary: AvailabilitySeries | null;
  weak_evidence: boolean;
}
export interface SiteObservations {
  items: SiteObservation[];
  sites: SiteProbeSiteStatus[];
  since: string;
  until: string;
  /**
   * The state of the monitoring directory's snapshot: when this gateway last
   * pulled it, how many readings it held, and the failure if the last attempt
   * had one. Absent until a sync has been attempted at all.
   *
   * Third-party readings are shown as the directory publishes them, so "we could
   * not refresh these since X" is the caveat the panel must state — the readings
   * themselves are not second-guessed.
   */
  third_party?: ThirdPartySync;
}

/** One monitoring-directory snapshot, as this gateway holds it. */
export interface ThirdPartySync {
  /** Address the snapshot was read from; absent before the first attempt. */
  catalog_url?: string;
  /** When the last attempt ran, successful or not. */
  attempted_at?: string;
  /** When the last attempt succeeded. Empty means it never has. */
  synced_at?: string;
  readings: number;
  /** The last attempt's failure, in the directory's or the network's words. */
  error?: string;
}
