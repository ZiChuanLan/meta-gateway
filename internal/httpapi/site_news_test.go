package httpapi_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/lan/meta-gateway/internal/config"
	"github.com/lan/meta-gateway/internal/crypto"
	"github.com/lan/meta-gateway/internal/httpapi"
	"github.com/lan/meta-gateway/internal/store"
)

func TestSiteNewsToggleAdminWorkflow(t *testing.T) {
	dataDir := t.TempDir()
	db, _ := store.OpenTest(dataDir)
	defer db.Close()
	enc, _ := crypto.New("site-probe-test-master-key-32-ch!")
	cfg := &config.Config{AdminToken: "admin-test", MetricsToken: "metrics-test", BackupDir: filepath.Join(dataDir, "backups"), MaxAdminBodyBytes: 1 << 20, AuditRetentionDays: 90, AuditRetentionRows: 100000, Cooldown: time.Second}
	server := httptest.NewServer(httpapi.NewTestRouter(t, cfg, db, enc))
	defer server.Close()

	var site struct {
		ID              int64 `json:"id"`
		SiteNewsEnabled bool  `json:"site_news_enabled"`
	}
	json.Unmarshal(post(t, server.URL+"/admin/sites", map[string]any{
		"name": "news-site", "base_url": "https://news.example", "platform": "new-api", "status": "enabled",
	}), &site)
	if site.ID == 0 || !site.SiteNewsEnabled {
		t.Fatalf("created site = %+v, want default site_news_enabled=true", site)
	}

	var toggled struct {
		SiteID  int64 `json:"site_id"`
		Enabled bool  `json:"enabled"`
	}
	json.Unmarshal(putJSON(t, server.URL+"/admin/site-news/sites/"+itoa(site.ID), map[string]any{"enabled": false}), &toggled)
	if toggled.SiteID != site.ID || toggled.Enabled {
		t.Fatalf("toggle response = %+v, want disabled site %d", toggled, site.ID)
	}

	var stored struct {
		SiteNewsEnabled bool `json:"site_news_enabled"`
	}
	json.Unmarshal(get(t, server.URL+"/admin/sites/"+itoa(site.ID)), &stored)
	if stored.SiteNewsEnabled {
		t.Fatal("GET site still reports site_news_enabled=true after mute")
	}

	var feed struct {
		Sites struct {
			Readable int `json:"readable"`
			Reported int `json:"reported"`
		} `json:"sites"`
		DisabledSites []struct {
			ID   int64  `json:"id"`
			Name string `json:"name"`
		} `json:"disabled_sites"`
	}
	json.Unmarshal(get(t, server.URL+"/admin/site-news"), &feed)
	if feed.Sites.Readable != 0 || len(feed.DisabledSites) != 1 || feed.DisabledSites[0].ID != site.ID || feed.DisabledSites[0].Name != "news-site" {
		t.Fatalf("feed after mute = %+v, want the muted site listed and no readable site", feed)
	}

	json.Unmarshal(putJSON(t, server.URL+"/admin/site-news/sites/"+itoa(site.ID), map[string]any{"enabled": true}), &toggled)
	if toggled.SiteID != site.ID || !toggled.Enabled {
		t.Fatalf("resume response = %+v, want enabled site %d", toggled, site.ID)
	}
	feed.DisabledSites = nil
	json.Unmarshal(get(t, server.URL+"/admin/site-news"), &feed)
	if feed.Sites.Readable != 1 || len(feed.DisabledSites) != 0 {
		t.Fatalf("feed after resume = %+v, want one readable site and no muted sites", feed)
	}

	if status := putStatus(t, server.URL+"/admin/site-news/sites/999999", map[string]any{"enabled": false}); status != http.StatusNotFound {
		t.Fatalf("missing site status = %d, want 404", status)
	}
}
