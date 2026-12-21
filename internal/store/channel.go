package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/lan/meta-gateway/internal/domain"
)

// externalCheckinPlatform marks the site family the check-in page creates for
// generic external check-in entries. Those sites never have a channel, so the
// "last channel deleted ⇒ schedule off" rule must leave them alone.
const externalCheckinPlatform = "external-checkin"

// ChannelStore provides CRUD operations for channels.
type ChannelStore struct {
	db *sql.DB
	// onCredentialsChanged is wired by DB: a channel delete can turn off a
	// site's check-in schedule with a direct UPDATE, which the credential cache
	// would otherwise keep serving as still enabled.
	onCredentialsChanged func()
	// onSitesChanged is wired by DB: channel create/delete can flip the site's
	// site_news_enabled flag with a direct UPDATE, which the site cache would
	// otherwise keep serving with the old value.
	onSitesChanged func()
}

// channelSelectColumns is the one projection of a channel row: exactly the
// columns scanChannel reads. Every query that returns a whole channel selects
// this constant, so a column added to the table cannot be read by one query and
// silently stay zero for another.
const channelSelectColumns = `id, site_id, credential_id, name, base_url, models_csv, group_name, priority, weight, status, type_hint, max_reasoning_effort, payload_rules, max_concurrent, non_stream_timeout_seconds, stream_policy, proxy_url, header_override, system_prompt, retry_config, consecutive_failures, stable_first, stable_first_requests, model_sync_mode, COALESCE(upstream_path_override, ''), upstream_path_map, upstream_request_map, upstream_response_map, call_policy, keepalive_enabled, keepalive_idle_days, last_real_call_at, usage_limit_cost, usage_limit_tokens, usage_used_cost, usage_used_tokens, usage_limit_hit, usage_limit_hit_at, created_at, updated_at`

func scanChannel(scanner interface {
	Scan(dest ...any) error
}, r *domain.Channel) error {
	var stableFirst int
	var keepaliveEnabled sql.NullInt64
	if err := scanner.Scan(
		&r.ID,
		&r.SiteID,
		&r.CredentialID,
		&r.Name,
		&r.BaseURL,
		&r.ModelsCSV,
		&r.GroupName,
		&r.Priority,
		&r.Weight,
		&r.Status,
		&r.TypeHint,
		&r.MaxReasoningEffort,
		&r.PayloadRules,
		&r.MaxConcurrent,
		&r.NonStreamTimeoutSeconds,
		&r.StreamPolicy,
		&r.ProxyURL,
		&r.HeaderOverride,
		&r.SystemPrompt,
		&r.RetryConfig,
		&r.ConsecutiveFailures,
		&stableFirst,
		&r.StableFirstRequests,
		&r.ModelSyncMode,
		&r.UpstreamPathOverride,
		&r.UpstreamPathMap,
		&r.UpstreamRequestMap,
		&r.UpstreamResponseMap,
		&r.CallPolicy,
		&keepaliveEnabled,
		&r.KeepaliveIdleDays,
		scanNullTime(&r.LastRealCallAt),
		&r.UsageLimitCost,
		&r.UsageLimitTokens,
		&r.UsageUsedCost,
		&r.UsageUsedTokens,
		&r.UsageLimitHit,
		&r.UsageLimitHitAt,
		scanTime(&r.CreatedAt),
		scanTime(&r.UpdatedAt),
	); err != nil {
		return err
	}
	r.StableFirst = stableFirst != 0
	r.KeepaliveEnabled = optionalBool(keepaliveEnabled)
	r.ModelSyncMode = domain.NormalizeModelSyncMode(r.ModelSyncMode)
	return nil
}

// optionalBool maps the tri-state keepalive column onto a pointer: NULL means
// "inherit the site", which is not the same answer as 0 ("off, by my own
// decision") in the console.
func optionalBool(v sql.NullInt64) *bool {
	if !v.Valid {
		return nil
	}
	value := v.Int64 != 0
	return &value
}

// optionalBoolValue is the write side of optionalBool: nil stores NULL.
func optionalBoolValue(v *bool) any {
	if v == nil {
		return nil
	}
	return boolInt(*v)
}

func (s *ChannelStore) List() ([]domain.Channel, error) {
	rows, err := s.db.Query(`SELECT ` + channelSelectColumns + ` FROM channels ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("channel list: %w", err)
	}
	defer rows.Close()

	var result []domain.Channel
	for rows.Next() {
		var r domain.Channel
		if err := scanChannel(rows, &r); err != nil {
			return nil, fmt.Errorf("channel scan: %w", err)
		}
		result = append(result, r)
	}
	return result, rows.Err()
}

// ListOverviews returns the operational state needed by the channel workspace.
func (s *ChannelStore) ListOverviews(now time.Time) ([]domain.ChannelOverview, error) {
	rows, err := s.db.Query(`SELECT
		c.id, c.site_id, c.credential_id, c.name, c.base_url, c.models_csv, c.group_name,
		c.priority, c.weight, c.status, c.type_hint, c.header_override, c.system_prompt, c.retry_config,
		-- Per-channel overrides surfaced by the edit drawer. They must match
		-- scanChannel(): a column missing here silently round-trips as its
		-- zero value, so saving the edit form would wipe the stored config.
		c.model_sync_mode, c.max_reasoning_effort, c.payload_rules, c.max_concurrent, c.non_stream_timeout_seconds, c.stream_policy, c.proxy_url,
		COALESCE(c.upstream_path_override, ''), COALESCE(c.upstream_path_map, ''), COALESCE(c.upstream_request_map, ''), COALESCE(c.upstream_response_map, ''),
		-- The call policy and keepalive window are edited in the connection drawer,
		-- so they must round-trip here or saving the drawer would blank them.
		c.call_policy, c.keepalive_enabled, c.keepalive_idle_days, c.last_real_call_at,
		-- The usage budget is edited in the connection drawer, so it must round-trip
		-- here too (the counters and the hit marker are the drawer's read-out).
		c.usage_limit_cost, c.usage_limit_tokens, c.usage_used_cost, c.usage_used_tokens, c.usage_limit_hit, c.usage_limit_hit_at,
		c.stable_first, c.created_at, c.updated_at,
		COALESCE(cred.kind, ''),
		CASE WHEN EXISTS (
			SELECT 1 FROM credentials user_checkin
			WHERE user_checkin.site_id = c.site_id
			  AND user_checkin.status = 'enabled'
			  AND (user_checkin.secret_enc <> '' OR user_checkin.cookie_enc <> '')
			  AND lower(user_checkin.kind) IN ('access_token', 'session')
			  AND user_checkin.checkin_enabled = 1
		) THEN 1 ELSE 0 END,
		CASE WHEN EXISTS (
			SELECT 1 FROM credentials user_cred
			WHERE user_cred.site_id = c.site_id
			  AND user_cred.status = 'enabled'
			  AND (user_cred.secret_enc <> '' OR user_cred.cookie_enc <> '')
			  AND lower(user_cred.kind) IN ('access_token', 'session')
		) THEN 1 ELSE 0 END,
		CASE WHEN EXISTS (
			SELECT 1 FROM credentials user_id_cred
			WHERE user_id_cred.site_id = c.site_id
			  AND user_id_cred.status = 'enabled'
			  AND (user_id_cred.secret_enc <> '' OR user_id_cred.cookie_enc <> '')
			  AND lower(user_id_cred.kind) IN ('access_token', 'session')
			  AND json_valid(user_id_cred.meta_json)
			  AND CAST(json_extract(user_id_cred.meta_json, '$.platform_user_id') AS INTEGER) > 0
		) THEN 1 ELSE 0 END,
		CASE WHEN EXISTS (
			SELECT 1 FROM credentials key_cred
			WHERE key_cred.site_id = c.site_id
			  AND key_cred.status = 'enabled'
			  AND key_cred.secret_enc <> ''
			  AND lower(key_cred.kind) = 'api_key'
		) OR (cred.id IS NOT NULL AND cred.status = 'enabled' AND cred.secret_enc <> '' AND lower(cred.kind) = 'api_key')
		THEN 1 ELSE 0 END,
		CASE WHEN site.id IS NOT NULL AND site.status = 'enabled' THEN 1 ELSE 0 END,
		CASE WHEN (
			cred.id IS NOT NULL AND cred.status = 'enabled' AND cred.secret_enc <> ''
			AND cred.site_id = c.site_id AND lower(cred.kind) = 'api_key'
		) OR EXISTS (
			SELECT 1 FROM credentials pool_cred
			WHERE pool_cred.site_id = c.site_id
			  AND pool_cred.status = 'enabled'
			  AND pool_cred.secret_enc <> ''
			  AND lower(pool_cred.kind) = 'api_key'
		) THEN 1 ELSE 0 END,
		-- Adopted models, not routes. Counting route_id collapsed every member a
		-- channel contributes to one route into a single number, so a channel
		-- serving four models under one (shared-alias) route read as "selected
		-- 1". Mirrors how the edit drawer resolves adoption: member {"real":…}
		-- wins, then the route's {"real":…}, then the route pattern.
		(SELECT COUNT(DISTINCT COALESCE(
			NULLIF(CASE WHEN json_valid(rm.mapping_json) THEN json_extract(rm.mapping_json, '$.real') END, ''),
			NULLIF(CASE WHEN json_valid(r.mapping_json) THEN json_extract(r.mapping_json, '$.real') END, ''),
			r.model_pattern))
		   FROM route_members rm JOIN routes r ON r.id = rm.route_id
		  WHERE rm.channel_id = c.id),
		(SELECT COUNT(*) FROM discovered_models dm WHERE dm.channel_id = c.id AND dm.available = 1),
		(SELECT dm.checked_at FROM discovered_models dm WHERE dm.channel_id = c.id ORDER BY dm.checked_at DESC, dm.id DESC LIMIT 1),
		COALESCE((SELECT dm.latency_ms FROM discovered_models dm WHERE dm.channel_id = c.id ORDER BY dm.checked_at DESC, dm.id DESC LIMIT 1), 0),
		COALESCE((SELECT dm.source FROM discovered_models dm WHERE dm.channel_id = c.id ORDER BY dm.checked_at DESC, dm.id DESC LIMIT 1), ''),
		(SELECT COUNT(*) FROM route_members rm WHERE rm.channel_id = c.id),
		(SELECT COUNT(*) FROM route_members rm WHERE rm.channel_id = c.id AND rm.enabled = 1),
		(SELECT COUNT(*) FROM route_members rm WHERE rm.channel_id = c.id AND rm.enabled = 1 AND rm.cooldown_until > ?),
		COALESCE((SELECT SUM(rm.fail_count) FROM route_members rm WHERE rm.channel_id = c.id), 0),
		COALESCE((SELECT rm.last_error FROM route_members rm WHERE rm.channel_id = c.id AND rm.last_error <> '' ORDER BY rm.updated_at DESC, rm.id DESC LIMIT 1), ''),
		c.last_probe_at,
		COALESCE(c.last_probe_ok, 0),
		COALESCE(c.last_probe_error, ''),
		c.last_ping_at,
		COALESCE(c.last_ping_ok, 0),
		COALESCE(c.last_ping_error, ''),
		COALESCE(c.last_ping_ms, 0),
		c.last_account_probe_at,
		COALESCE(c.last_account_probe_ok, 0),
		COALESCE(c.last_account_probe_error, ''),
		COALESCE(site.platform, '')
		FROM channels c
		LEFT JOIN sites site ON site.id = c.site_id
		LEFT JOIN credentials cred ON cred.id = c.credential_id
		ORDER BY c.priority DESC, c.id`,
		now.UTC().Format(time.RFC3339Nano))
	if err != nil {
		return nil, fmt.Errorf("channel overview list: %w", err)
	}
	defer rows.Close()

	var result []domain.ChannelOverview
	for rows.Next() {
		var overview domain.ChannelOverview
		var checkinEnabled, hasUserCredential, hasPlatformUserID, hasAPIKey, siteUsable, credentialUsable, lastProbeOK, stableFirst, lastPingOK, lastAccountProbeOK int
		var keepaliveEnabled sql.NullInt64
		if err := rows.Scan(
			&overview.Channel.ID,
			&overview.Channel.SiteID,
			&overview.Channel.CredentialID,
			&overview.Channel.Name,
			&overview.Channel.BaseURL,
			&overview.Channel.ModelsCSV,
			&overview.Channel.GroupName,
			&overview.Channel.Priority,
			&overview.Channel.Weight,
			&overview.Channel.Status,
			&overview.Channel.TypeHint,
			&overview.Channel.HeaderOverride,
			&overview.Channel.SystemPrompt,
			&overview.Channel.RetryConfig,
			&overview.Channel.ModelSyncMode,
			&overview.Channel.MaxReasoningEffort,
			&overview.Channel.PayloadRules,
			&overview.Channel.MaxConcurrent,
			&overview.Channel.NonStreamTimeoutSeconds,
			&overview.Channel.StreamPolicy,
			&overview.Channel.ProxyURL,
			&overview.Channel.UpstreamPathOverride,
			&overview.Channel.UpstreamPathMap,
			&overview.Channel.UpstreamRequestMap,
			&overview.Channel.UpstreamResponseMap,
			&overview.Channel.CallPolicy,
			&keepaliveEnabled,
			&overview.Channel.KeepaliveIdleDays,
			scanNullTime(&overview.Channel.LastRealCallAt),
			&overview.Channel.UsageLimitCost,
			&overview.Channel.UsageLimitTokens,
			&overview.Channel.UsageUsedCost,
			&overview.Channel.UsageUsedTokens,
			&overview.Channel.UsageLimitHit,
			&overview.Channel.UsageLimitHitAt,
			&stableFirst,
			scanTime(&overview.Channel.CreatedAt),
			scanTime(&overview.Channel.UpdatedAt),
			&overview.CredentialKind,
			&checkinEnabled,
			&hasUserCredential,
			&hasPlatformUserID,
			&hasAPIKey,
			&siteUsable,
			&credentialUsable,
			&overview.ModelCount,
			&overview.DiscoveredModelCount,
			scanNullTime(&overview.LastCheckedAt),
			&overview.LastLatencyMs,
			&overview.DiscoverySource,
			&overview.RouteCount,
			&overview.EnabledMemberCount,
			&overview.CoolingMemberCount,
			&overview.FailureCount,
			&overview.LastError,
			scanNullTime(&overview.LastProbeAt),
			&lastProbeOK,
			&overview.LastProbeError,
			scanNullTime(&overview.LastPingAt),
			&lastPingOK,
			&overview.LastPingError,
			&overview.LastPingMs,
			scanNullTime(&overview.LastAccountProbeAt),
			&lastAccountProbeOK,
			&overview.LastAccountProbeError,
			&overview.SitePlatform,
		); err != nil {
			return nil, fmt.Errorf("channel overview scan: %w", err)
		}
		overview.CheckinEnabled = checkinEnabled != 0
		overview.HasUserCredential = hasUserCredential != 0
		overview.HasPlatformUserID = hasPlatformUserID != 0
		overview.LastProbeOK = lastProbeOK != 0
		overview.LastPingOK = lastPingOK != 0
		overview.LastAccountProbeOK = lastAccountProbeOK != 0
		overview.HasAPIKey = hasAPIKey != 0
		overview.SiteUsable = siteUsable != 0
		overview.CredentialUsable = credentialUsable != 0
		overview.Channel.StableFirst = stableFirst != 0
		overview.Channel.KeepaliveEnabled = optionalBool(keepaliveEnabled)
		// Mirror scanChannel(): the drawer's radio group has no "unset" state,
		// so an unknown/empty column must still read back as manual.
		overview.Channel.ModelSyncMode = domain.NormalizeModelSyncMode(overview.Channel.ModelSyncMode)
		overview.HealthState = DeriveHealthState(overview)
		overview.HealthReason = DeriveHealthReason(overview)
		overview.ConnectivityState = DeriveConnectivityState(overview)
		overview.AccountState = DeriveAccountState(overview)
		result = append(result, overview)
	}
	return result, rows.Err()
}

// ListEnabled returns all enabled channels.
func (s *ChannelStore) ListEnabled() ([]domain.Channel, error) {
	rows, err := s.db.Query(`SELECT `+channelSelectColumns+` FROM channels WHERE status = ? ORDER BY priority, id`, domain.StatusEnabled)
	if err != nil {
		return nil, fmt.Errorf("channel list enabled: %w", err)
	}
	defer rows.Close()

	var result []domain.Channel
	for rows.Next() {
		var r domain.Channel
		if err := scanChannel(rows, &r); err != nil {
			return nil, fmt.Errorf("channel scan: %w", err)
		}
		result = append(result, r)
	}
	return result, rows.Err()
}

// ListAutoDisabled returns channels currently parked by the auto-disable
// circuit (recovery-probe candidates).
func (s *ChannelStore) ListAutoDisabled() ([]domain.Channel, error) {
	// Channels parked by their usage limit are not candidates for probe
	// recovery: a healthy probe would immediately re-enable them and leak one
	// more over-budget request per cycle. They are released by raising the
	// limit (ChannelStore.Update) or by a manual enable.
	rows, err := s.db.Query(`SELECT `+channelSelectColumns+` FROM channels WHERE status = ? AND COALESCE(usage_limit_hit, '') = '' ORDER BY id`, domain.StatusAutoDisabled)
	if err != nil {
		return nil, fmt.Errorf("channel list auto disabled: %w", err)
	}
	defer rows.Close()

	var result []domain.Channel
	for rows.Next() {
		var r domain.Channel
		if err := scanChannel(rows, &r); err != nil {
			return nil, fmt.Errorf("channel scan: %w", err)
		}
		result = append(result, r)
	}
	return result, rows.Err()
}

// ListProbeable returns channels eligible for connectivity probing: enabled
// channels plus auto-disabled ones (passive recovery candidates). Manually
// disabled channels are never probed — manual intent wins.
func (s *ChannelStore) ListProbeable() ([]domain.Channel, error) {
	rows, err := s.db.Query(`SELECT `+channelSelectColumns+` FROM channels WHERE status IN (?, ?) ORDER BY priority, id`, domain.StatusEnabled, domain.StatusAutoDisabled)
	if err != nil {
		return nil, fmt.Errorf("channel list probeable: %w", err)
	}
	defer rows.Close()

	var result []domain.Channel
	for rows.Next() {
		var r domain.Channel
		if err := scanChannel(rows, &r); err != nil {
			return nil, fmt.Errorf("channel scan: %w", err)
		}
		result = append(result, r)
	}
	return result, rows.Err()
}

func (s *ChannelStore) GetByID(id int64) (*domain.Channel, error) {
	row := s.db.QueryRow(`SELECT `+channelSelectColumns+` FROM channels WHERE id = ?`, id)
	var r domain.Channel
	if err := scanChannel(row, &r); err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return nil, fmt.Errorf("channel get: %w", err)
	}
	return &r, nil
}

func (s *ChannelStore) Create(c *domain.Channel) (int64, error) {
	syncMode := domain.NormalizeModelSyncMode(c.ModelSyncMode)
	if strings.TrimSpace(c.ModelSyncMode) == "" {
		syncMode = s.defaultModelSyncMode()
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, fmt.Errorf("channel create begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.Exec(`INSERT INTO channels (site_id, credential_id, name, base_url, models_csv, group_name, priority, weight, status, type_hint, max_reasoning_effort, payload_rules, max_concurrent, non_stream_timeout_seconds, stream_policy, proxy_url, upstream_path_override, upstream_path_map, upstream_request_map, upstream_response_map, header_override, system_prompt, retry_config, stable_first, model_sync_mode, call_policy, keepalive_enabled, keepalive_idle_days, usage_limit_cost, usage_limit_tokens) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		c.SiteID, c.CredentialID, c.Name, c.BaseURL, c.ModelsCSV, c.GroupName, c.Priority, c.Weight, c.Status, c.TypeHint, c.MaxReasoningEffort, c.PayloadRules, c.MaxConcurrent, c.NonStreamTimeoutSeconds, c.StreamPolicy, c.ProxyURL, c.UpstreamPathOverride, c.UpstreamPathMap, c.UpstreamRequestMap, c.UpstreamResponseMap, c.HeaderOverride, c.SystemPrompt, c.RetryConfig, boolInt(c.StableFirst), syncMode, c.CallPolicy, optionalBoolValue(c.KeepaliveEnabled), c.KeepaliveIdleDays, c.UsageLimitCost, c.UsageLimitTokens)
	if err != nil {
		return 0, fmt.Errorf("channel create: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	// A connection on the site restores notice-board collection that deleting
	// the last connection turned off. Only when this is the site's sole
	// channel: a site muted by hand while other connections remain keeps its
	// mute when another connection is added.
	if c.SiteID != nil && *c.SiteID > 0 {
		if _, err := tx.Exec(`UPDATE sites SET site_news_enabled = 1, updated_at = datetime('now')
			WHERE id = ? AND site_news_enabled = 0
			  AND NOT EXISTS (SELECT 1 FROM channels WHERE site_id = ? AND id <> ?)`,
			*c.SiteID, *c.SiteID, id); err != nil {
			return 0, fmt.Errorf("channel create site news: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("channel create commit: %w", err)
	}
	if c.SiteID != nil && *c.SiteID > 0 && s.onSitesChanged != nil {
		s.onSitesChanged()
	}
	return id, nil
}

// defaultModelSyncMode is the Admin-configured mode for channels created
// without an explicit model_sync_mode; a missing row or any error falls back
// to manual.
func (s *ChannelStore) defaultModelSyncMode() string {
	var mode string
	if err := s.db.QueryRow(`SELECT default_model_sync_mode FROM runtime_settings WHERE id = 1`).Scan(&mode); err != nil {
		return domain.ModelSyncModeManual
	}
	return domain.NormalizeModelSyncMode(mode)
}

func (s *ChannelStore) Update(c *domain.Channel) error {
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("channel update begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	// The budget columns are not the caller's to send. The counters are a cache
	// of the ledger and the hit marker says whether this channel was parked by
	// its own limit, so read what is stored; when the limits changed, re-derive
	// the counters from usage_records and release a channel whose new limit is
	// not exceeded (otherwise raising a limit would leave it parked forever).
	var prevLimitCost, usedCost float64
	var prevLimitTokens, usedTokens int64
	var prevStatus, hit, hitAt string
	if err := tx.QueryRow(`SELECT usage_limit_cost, usage_limit_tokens, usage_used_cost, usage_used_tokens, status, usage_limit_hit, usage_limit_hit_at FROM channels WHERE id = ?`, c.ID).
		Scan(&prevLimitCost, &prevLimitTokens, &usedCost, &usedTokens, &prevStatus, &hit, &hitAt); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("channel update budget: %w", err)
	}
	status := c.Status
	if prevLimitCost != c.UsageLimitCost || prevLimitTokens != c.UsageLimitTokens {
		if err := tx.QueryRow(`SELECT COALESCE(SUM(cost), 0), COALESCE(SUM(total_tokens), 0) FROM usage_records WHERE channel_id = ?`, c.ID).
			Scan(&usedCost, &usedTokens); err != nil {
			return fmt.Errorf("channel update usage: %w", err)
		}
		// Only a channel parked by its own usage limit (hit marker set) is
		// released by the new limit. A channel auto-disabled by the failure
		// circuit stays disabled until it is probed healthy or enabled by hand.
		wasUsageParked := hit != ""
		hit, hitAt = "", ""
		if wasUsageParked && prevStatus == domain.StatusAutoDisabled && !ExceedsUsageLimit(usedCost, usedTokens, c.UsageLimitCost, c.UsageLimitTokens) {
			status = domain.StatusEnabled
		}
	}
	if _, err = tx.Exec(`UPDATE channels SET site_id=?, credential_id=?, name=?, base_url=?, models_csv=?, group_name=?, priority=?, weight=?, status=?, type_hint=?, max_reasoning_effort=?, payload_rules=?, max_concurrent=?, non_stream_timeout_seconds=?, stream_policy=?, proxy_url=?, upstream_path_override=?, upstream_path_map=?, upstream_request_map=?, upstream_response_map=?, header_override=?, system_prompt=?, retry_config=?, stable_first=?, model_sync_mode=?, call_policy=?, keepalive_enabled=?, keepalive_idle_days=?, usage_limit_cost=?, usage_limit_tokens=?, usage_used_cost=?, usage_used_tokens=?, usage_limit_hit=?, usage_limit_hit_at=?, updated_at=datetime('now') WHERE id=?`,
		c.SiteID, c.CredentialID, c.Name, c.BaseURL, c.ModelsCSV, c.GroupName, c.Priority, c.Weight, status, c.TypeHint, c.MaxReasoningEffort, c.PayloadRules, c.MaxConcurrent, c.NonStreamTimeoutSeconds, c.StreamPolicy, c.ProxyURL, c.UpstreamPathOverride, c.UpstreamPathMap, c.UpstreamRequestMap, c.UpstreamResponseMap, c.HeaderOverride, c.SystemPrompt, c.RetryConfig, boolInt(c.StableFirst), domain.NormalizeModelSyncMode(c.ModelSyncMode), c.CallPolicy, optionalBoolValue(c.KeepaliveEnabled), c.KeepaliveIdleDays, c.UsageLimitCost, c.UsageLimitTokens, usedCost, usedTokens, hit, hitAt, c.ID); err != nil {
		return fmt.Errorf("channel update: %w", err)
	}
	if _, err = tx.Exec(`UPDATE route_members SET priority=?, weight=?, updated_at=datetime('now')
		WHERE channel_id=? AND auto=1 AND manual_override=0`,
		c.Priority, c.Weight, c.ID); err != nil {
		return fmt.Errorf("channel update automatic members: %w", err)
	}
	if err = tx.Commit(); err != nil {
		return fmt.Errorf("channel update commit: %w", err)
	}
	return nil
}

// Delete removes a channel, and with it the site's check-in schedule and
// site-news collection when this was the site's last channel.
//
// The credential a check-in runs with (and its cookie/token) lives on the site,
// not on the channel, so deleting a connection used to leave checkin_enabled=1
// behind: the daily job kept calling an upstream the operator had just removed
// and the check-in page grew one transport failure per day, forever. A schedule
// belongs to the connection, so the last channel leaving turns it off.
//
// Nothing else is deleted. The site, its credentials and its check-in history
// stay, so re-adding a connection to the same base URL reuses them (site lookup
// is by base URL) and the operator can switch the schedule back on from the
// drawer — with the token still in place.
func (s *ChannelStore) Delete(id int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("channel delete begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	// Resolve the site before the row is gone: the check-in cleanup below is an
	// UPDATE over that site's credentials.
	var siteID sql.NullInt64
	if err := tx.QueryRow(`SELECT site_id FROM channels WHERE id = ?`, id).Scan(&siteID); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("channel delete site: %w", err)
	}
	// Discovered models + route_members cascade via FK.
	// Empty routes without remaining members are removed to avoid ghost models.
	if _, err := tx.Exec(`DELETE FROM channels WHERE id = ?`, id); err != nil {
		return fmt.Errorf("channel delete: %w", err)
	}
	if siteID.Valid {
		// Only when no channel remains (other channels keep the site's account
		// in use) and never for the external check-in family, which has no
		// channels by design. Reversible: checkin_enabled is a flag, and the
		// credential itself is untouched.
		if _, err := tx.Exec(`UPDATE credentials SET checkin_enabled = 0, updated_at = datetime('now')
			WHERE site_id = ? AND checkin_enabled = 1
			  AND NOT EXISTS (SELECT 1 FROM channels WHERE site_id = ?)
			  AND EXISTS (SELECT 1 FROM sites WHERE id = ? AND platform <> ?)`,
			siteID.Int64, siteID.Int64, siteID.Int64, externalCheckinPlatform); err != nil {
			return fmt.Errorf("channel delete checkin cleanup: %w", err)
		}
		if _, err := tx.Exec(`UPDATE sites SET site_news_enabled = 0, updated_at = datetime('now')
			WHERE id = ? AND site_news_enabled = 1
			  AND NOT EXISTS (SELECT 1 FROM channels WHERE site_id = ?)
			  AND platform <> ?`,
			siteID.Int64, siteID.Int64, externalCheckinPlatform); err != nil {
			return fmt.Errorf("channel delete site news cleanup: %w", err)
		}
	}
	if _, err := tx.Exec(`DELETE FROM routes WHERE id NOT IN (SELECT DISTINCT route_id FROM route_members)`); err != nil {
		return fmt.Errorf("channel delete empty routes: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("channel delete commit: %w", err)
	}
	if siteID.Valid && s.onCredentialsChanged != nil {
		s.onCredentialsChanged()
	}
	if siteID.Valid && s.onSitesChanged != nil {
		s.onSitesChanged()
	}
	return nil
}

// RecordProbeSuccess marks the channel as recently verified by discovery/probe.
// AutoDisable marks a channel auto_disabled unless it is already manually
// disabled (manual intent wins). No-op when the channel is enabled.
// It returns true only when the channel actually transitioned to auto_disabled
// (false when it was already disabled / auto-disabled), so callers can avoid
// duplicate notifications.
func (s *ChannelStore) AutoDisable(channelID int64) (bool, error) {
	res, err := s.db.Exec(`UPDATE channels SET status = ?, consecutive_failures = 0 WHERE id = ? AND status = ?`,
		domain.StatusAutoDisabled, channelID, domain.StatusEnabled)
	if err != nil {
		return false, fmt.Errorf("channel auto disable: %w", err)
	}
	// Also clear per-member cooldowns so recovery probing is not blocked.
	affected, _ := res.RowsAffected()
	if affected > 0 {
		if _, err := s.db.Exec(`UPDATE route_members SET cooldown_until = NULL WHERE channel_id = ?`, channelID); err != nil {
			return true, fmt.Errorf("channel auto disable clear cooldown: %w", err)
		}
		return true, nil
	}
	return false, nil
}

// RecoverAutoDisabled restores an auto-disabled channel and its automatically
// parked route members to enabled. It returns true when the channel was
// actually transitioned (was auto-disabled). Channels parked by their own
// usage limit (usage_limit_hit set) are left alone: they must be released by
// raising the limit, not by a successful probe.
func (s *ChannelStore) RecoverAutoDisabled(channelID int64) (bool, error) {
	res, err := s.db.Exec(`UPDATE channels SET status = ? WHERE id = ? AND status = ? AND COALESCE(usage_limit_hit, '') = ''`,
		domain.StatusEnabled, channelID, domain.StatusAutoDisabled)
	if err != nil {
		return false, fmt.Errorf("channel recover: %w", err)
	}
	n, _ := res.RowsAffected()
	if n > 0 {
		if _, err := s.db.Exec(`UPDATE route_members SET enabled = CASE WHEN fail_count > 0 THEN 1 ELSE enabled END, fail_count = 0, cooldown_until = NULL, last_error = '' WHERE channel_id = ?`, channelID); err != nil {
			return false, fmt.Errorf("channel recover clear health: %w", err)
		}
	}
	return n > 0, nil
}

// RecordRelayFailure increments the channel consecutive-failure counter and
// returns the new value.
func (s *ChannelStore) RecordRelayFailure(channelID int64) (int, error) {
	var next int
	if err := s.db.QueryRow(`UPDATE channels SET consecutive_failures = consecutive_failures + 1 WHERE id = ? RETURNING consecutive_failures`, channelID).Scan(&next); err != nil {
		// SQLite supports RETURNING since 3.35; fall back for older builds.
		if _, err2 := s.db.Exec(`UPDATE channels SET consecutive_failures = consecutive_failures + 1 WHERE id = ?`, channelID); err2 != nil {
			return 0, fmt.Errorf("channel relay failure: %w", err2)
		}
		_ = s.db.QueryRow(`SELECT consecutive_failures FROM channels WHERE id = ?`, channelID).Scan(&next)
	}
	return next, nil
}

// RecordRelaySuccess resets the channel consecutive-failure counter.
func (s *ChannelStore) RecordRelaySuccess(channelID int64) error {
	if _, err := s.db.Exec(`UPDATE channels SET consecutive_failures = 0 WHERE id = ?`, channelID); err != nil {
		return fmt.Errorf("channel relay success: %w", err)
	}
	return nil
}

// RecordGraySuccess counts a successful relay attempt on a stable-first
// (grayscale) channel. When the counter reaches promoteAfter with no
// consecutive failures, the channel is promoted (grayscale mark cleared) and
// promoted=true is returned. Non-grayscale channels are a no-op.
func (s *ChannelStore) RecordGraySuccess(channelID int64, promoteAfter int) (bool, error) {
	if promoteAfter <= 0 {
		return false, nil
	}
	res, err := s.db.Exec(`UPDATE channels SET stable_first_requests = stable_first_requests + 1 WHERE id = ? AND stable_first = 1`, channelID)
	if err != nil {
		return false, fmt.Errorf("channel gray success: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return false, nil // not marked (or already promoted)
	}
	var count, failures int
	if err := s.db.QueryRow(`SELECT stable_first_requests, consecutive_failures FROM channels WHERE id = ?`, channelID).Scan(&count, &failures); err != nil {
		return false, fmt.Errorf("channel gray read: %w", err)
	}
	if count >= promoteAfter && failures == 0 {
		if _, err := s.db.Exec(`UPDATE channels SET stable_first = 0, stable_first_requests = 0 WHERE id = ?`, channelID); err != nil {
			return false, fmt.Errorf("channel gray promote: %w", err)
		}
		return true, nil
	}
	return false, nil
}

// DeriveHealthState computes the five-state channel health machine
// (Metapi-inspired): disabled > unhealthy > degraded > healthy > unknown.
func DeriveHealthState(overview domain.ChannelOverview) string {
	switch overview.Channel.Status {
	case domain.StatusDisabled:
		return domain.HealthStateDisabled
	case domain.StatusAutoDisabled:
		return domain.HealthStateUnhealthy
	}
	if !overview.LastProbeOK {
		// No probe record at all → not yet evaluated.
		if overview.LastProbeAt == nil && overview.FailureCount == 0 {
			return domain.HealthStateUnknown
		}
		return domain.HealthStateUnhealthy
	}
	if overview.LastProbeError == domain.CategoryProbeSlow || overview.FailureCount > 0 || overview.CoolingMemberCount > 0 {
		return domain.HealthStateDegraded
	}
	return domain.HealthStateHealthy
}

// DeriveHealthReason explains the business-health verdict without exposing
// secrets or raw upstream error text. The UI combines this stable category
// with overview counters to provide an actionable explanation.
func DeriveHealthReason(overview domain.ChannelOverview) string {
	switch overview.Channel.Status {
	case domain.StatusDisabled:
		return "manual_disabled"
	case domain.StatusAutoDisabled:
		return "auto_disabled"
	}
	if !overview.LastProbeOK {
		if overview.LastProbeAt == nil && overview.FailureCount == 0 {
			return "not_checked"
		}
		switch overview.LastProbeError {
		case domain.CategoryUpstreamUnauthorized, domain.CategoryAccountBanned:
			return "authentication_failed"
		case domain.CategoryUserTokenNotForModels:
			return "credential_scope"
		case domain.CategoryCredentialUnavailable:
			return "credential_unavailable"
		case domain.CategoryInvalidBaseURL:
			return "invalid_base_url"
		default:
			return "probe_failed"
		}
	}
	if overview.LastProbeError == domain.CategoryProbeSlow {
		return "probe_slow"
	}
	if overview.CoolingMemberCount > 0 {
		return "route_cooling"
	}
	if overview.FailureCount > 0 {
		return "route_failures"
	}
	return "probe_ok"
}

// DeriveConnectivityState computes the network-layer verdict from the latest
// persisted Ping. A false boolean without a timestamp is the legacy zero
// value, not an observed failure.
func DeriveConnectivityState(overview domain.ChannelOverview) string {
	if overview.LastPingAt == nil {
		return domain.ConnectivityStateUnknown
	}
	if overview.LastPingOK {
		return domain.ConnectivityStateReachable
	}
	return domain.ConnectivityStateUnreachable
}

// DeriveAccountState computes the credential-layer verdict from the latest
// account (access_token/session) probe. Independent of health/connectivity so
// a dead token is visible even while the network and model probe pass.
func DeriveAccountState(overview domain.ChannelOverview) string {
	if overview.LastAccountProbeAt == nil {
		return domain.AccountStateUnknown
	}
	if overview.LastAccountProbeOK {
		return domain.AccountStateOK
	}
	switch overview.LastAccountProbeError {
	case domain.CategoryUpstreamUnauthorized:
		return domain.AccountStateInvalid
	case domain.CategoryAccountBanned:
		return domain.AccountStateBanned
	case domain.CategoryRateLimited:
		return domain.AccountStateRateLimited
	default:
		return domain.AccountStateFailed
	}
}

func (s *ChannelStore) RecordProbeSuccess(channelID int64, at time.Time) error {
	return s.RecordProbeSuccessWithVerdict(channelID, at, "")
}

// RecordProbeSuccessWithVerdict records a successful business probe and an
// optional non-error verdict such as probe_slow. Keeping the verdict beside
// the probe timestamp lets the overview API expose health-sweep degradation
// consistently with manual probes.
func (s *ChannelStore) RecordProbeSuccessWithVerdict(channelID int64, at time.Time, verdict string) error {
	_, err := s.db.Exec(`UPDATE channels SET last_probe_at=?, last_probe_ok=1, last_probe_error=?, updated_at=datetime('now') WHERE id=?`,
		at.UTC().Format(time.RFC3339Nano), verdict, channelID)
	if err != nil {
		return fmt.Errorf("channel probe success: %w", err)
	}
	return nil
}

// RecordRateLimited parks a channel until the given time (429 verdict); the
// channel is excluded from routing while parked.
func (s *ChannelStore) RecordRateLimited(channelID int64, until time.Time) error {
	_, err := s.db.Exec(`UPDATE channels SET rate_limited_until = ?, updated_at = datetime('now') WHERE id = ?`,
		until.UTC().Format(time.RFC3339Nano), channelID)
	if err != nil {
		return fmt.Errorf("channel rate limit: %w", err)
	}
	return nil
}

// ClearRateLimit lifts a channel's rate-limit pause (probe success or admin).
func (s *ChannelStore) ClearRateLimit(channelID int64) error {
	_, err := s.db.Exec(`UPDATE channels SET rate_limited_until = NULL, updated_at = datetime('now') WHERE id = ?`, channelID)
	if err != nil {
		return fmt.Errorf("channel clear rate limit: %w", err)
	}
	return nil
}

// RecordProbeFailure stores a redacted discovery/probe failure category for UI health.
func (s *ChannelStore) RecordProbeFailure(channelID int64, at time.Time, category string) error {
	if category == "" {
		category = domain.CategoryUpstreamFailure
	}
	_, err := s.db.Exec(`UPDATE channels SET last_probe_at=?, last_probe_ok=0, last_probe_error=?, updated_at=datetime('now') WHERE id=?`,
		at.UTC().Format(time.RFC3339Nano), category, channelID)
	if err != nil {
		return fmt.Errorf("channel probe failure: %w", err)
	}
	return nil
}

// RecordPingSuccess stores a successful connectivity ping (network reachability).
func (s *ChannelStore) RecordPingSuccess(channelID int64, at time.Time, latencyMs int) error {
	_, err := s.db.Exec(`UPDATE channels SET last_ping_at=?, last_ping_ok=1, last_ping_error='', last_ping_ms=?, updated_at=datetime('now') WHERE id=?`,
		at.UTC().Format(time.RFC3339Nano), latencyMs, channelID)
	if err != nil {
		return fmt.Errorf("channel ping success: %w", err)
	}
	return nil
}

// RecordAccountProbeSuccess records a successful access_token/session identity
// probe. It writes dedicated columns so the business probe verdict
// (last_probe_*) stays untouched.
func (s *ChannelStore) RecordAccountProbeSuccess(channelID int64, at time.Time) error {
	_, err := s.db.Exec(`UPDATE channels SET last_account_probe_at=?, last_account_probe_ok=1, last_account_probe_error='', updated_at=datetime('now') WHERE id=?`,
		at.UTC().Format(time.RFC3339Nano), channelID)
	if err != nil {
		return fmt.Errorf("channel account probe success: %w", err)
	}
	return nil
}

// RecordAccountProbeFailure records a failed access_token/session identity
// probe with a redacted category (e.g. upstream_unauthorized, account_banned,
// rate_limited).
func (s *ChannelStore) RecordAccountProbeFailure(channelID int64, at time.Time, category string) error {
	if category == "" {
		category = domain.CategoryUpstreamFailure
	}
	_, err := s.db.Exec(`UPDATE channels SET last_account_probe_at=?, last_account_probe_ok=0, last_account_probe_error=?, updated_at=datetime('now') WHERE id=?`,
		at.UTC().Format(time.RFC3339Nano), category, channelID)
	if err != nil {
		return fmt.Errorf("channel account probe failure: %w", err)
	}
	return nil
}

// RecordPingFailure stores a failed connectivity ping with a redacted category.
func (s *ChannelStore) RecordPingFailure(channelID int64, at time.Time, category string) error {
	if category == "" {
		category = domain.ConnectivityStateUnreachable
	}
	_, err := s.db.Exec(`UPDATE channels SET last_ping_at=?, last_ping_ok=0, last_ping_error=?, last_ping_ms=0, updated_at=datetime('now') WHERE id=?`,
		at.UTC().Format(time.RFC3339Nano), category, channelID)
	if err != nil {
		return fmt.Errorf("channel ping failure: %w", err)
	}
	return nil
}
