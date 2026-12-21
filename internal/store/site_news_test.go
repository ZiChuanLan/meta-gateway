package store_test

import (
	"testing"
	"time"

	"github.com/lan/meta-gateway/internal/domain"
	"github.com/lan/meta-gateway/internal/store"
)

func newsSiteFixture(t *testing.T, db *store.DB, platform string) (siteID, credentialID int64) {
	t.Helper()
	siteID, err := db.Site.Create(&domain.Site{
		Name: "news-" + platform, BaseURL: "https://" + platform + ".example",
		Platform: platform, Status: domain.StatusEnabled,
	})
	if err != nil {
		t.Fatal(err)
	}
	credentialID, err = db.Credential.Create(&domain.Credential{
		SiteID: siteID, Kind: "api_key", SecretEnc: []byte("cipher"), Status: domain.StatusEnabled,
	})
	if err != nil {
		t.Fatal(err)
	}
	return siteID, credentialID
}

func siteNewsEnabled(t *testing.T, db *store.DB, siteID int64) bool {
	t.Helper()
	site, err := db.Site.GetByID(siteID)
	if err != nil || site == nil {
		t.Fatalf("site %d: %+v err=%v", siteID, site, err)
	}
	return site.SiteNewsEnabled
}

func TestChannelDeleteMutesSiteNewsAndRecreateRestores(t *testing.T) {
	db := openTestDB(t)
	siteID, credentialID := newsSiteFixture(t, db, "new-api")
	// Default on, and prime the site cache before the channel-driven flips.
	if !siteNewsEnabled(t, db, siteID) {
		t.Fatal("a new site should collect its notice board by default")
	}
	first := createChannel(t, db, siteID, credentialID)
	second := createChannel(t, db, siteID, credentialID)
	if err := db.Channel.Delete(first); err != nil {
		t.Fatal(err)
	}
	if !siteNewsEnabled(t, db, siteID) {
		t.Fatal("deleting one of two connections must leave site news on")
	}
	if err := db.Channel.Delete(second); err != nil {
		t.Fatal(err)
	}
	if siteNewsEnabled(t, db, siteID) {
		t.Fatal("deleting the last connection must mute site news")
	}
	// The site and its credential survive so a re-added connection reuses them.
	if site, err := db.Site.GetByID(siteID); err != nil || site == nil {
		t.Fatalf("site removed with the connection: %+v err=%v", site, err)
	}
	third := createChannel(t, db, siteID, credentialID)
	if !siteNewsEnabled(t, db, siteID) {
		t.Fatal("re-adding a connection must restore site news")
	}
	if err := db.Channel.Delete(third); err != nil {
		t.Fatal(err)
	}
	if siteNewsEnabled(t, db, siteID) {
		t.Fatal("deleting the last connection again must mute site news")
	}
}

func TestChannelDeleteLeavesExternalCheckinSiteNewsAlone(t *testing.T) {
	db := openTestDB(t)
	siteID, credentialID := newsSiteFixture(t, db, "external-checkin")
	channelID := createChannel(t, db, siteID, credentialID)
	if err := db.Channel.Delete(channelID); err != nil {
		t.Fatal(err)
	}
	if !siteNewsEnabled(t, db, siteID) {
		t.Fatal("external check-in sites have no channels by design; their site-news flag was flipped")
	}
}

func TestSetSiteNewsEnabledInvalidatesCache(t *testing.T) {
	db := openTestDB(t)
	siteID, _ := newsSiteFixture(t, db, "new-api")
	if !siteNewsEnabled(t, db, siteID) {
		t.Fatal("default site news should be on")
	}
	found, err := db.Site.SetSiteNewsEnabled(siteID, false)
	if err != nil || !found {
		t.Fatalf("disable: found=%v err=%v", found, err)
	}
	if siteNewsEnabled(t, db, siteID) {
		t.Fatal("cached site still reports site news on after disable")
	}
	if found, err = db.Site.SetSiteNewsEnabled(siteID, false); err != nil || !found {
		t.Fatalf("repeat disable: found=%v err=%v", found, err)
	}
	found, err = db.Site.SetSiteNewsEnabled(siteID, true)
	if err != nil || !found {
		t.Fatalf("enable: found=%v err=%v", found, err)
	}
	if !siteNewsEnabled(t, db, siteID) {
		t.Fatal("cached site still reports site news off after enable")
	}
	found, err = db.Site.SetSiteNewsEnabled(999999, false)
	if err != nil || found {
		t.Fatalf("missing site: found=%v err=%v", found, err)
	}
}

func TestSiteDeleteRemovesStoredAnnouncements(t *testing.T) {
	db := openTestDB(t)
	siteID := newsFixture(t, db, "delete-news")
	otherID := newsFixture(t, db, "keep-news")
	now := time.Now().UTC()
	if _, err := db.UpsertSiteAnnouncements(siteID, []store.SiteAnnouncement{
		{UpstreamID: "1", Content: "gone with the site", PublishedAt: "2026-10-01T00:00:00Z"},
	}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := db.UpsertSiteAnnouncements(otherID, []store.SiteAnnouncement{
		{UpstreamID: "1", Content: "kept", PublishedAt: "2026-10-01T00:00:00Z"},
	}, now); err != nil {
		t.Fatal(err)
	}
	if err := db.Site.Delete(siteID); err != nil {
		t.Fatal(err)
	}
	feed, err := db.SiteAnnouncements(10)
	if err != nil {
		t.Fatal(err)
	}
	if len(feed) != 1 || feed[0].SiteID != otherID {
		t.Fatalf("feed after site delete = %+v, want only the other site's notice", feed)
	}
}

func TestDeleteUnusedSiteRemovesStoredAnnouncements(t *testing.T) {
	db := openTestDB(t)
	siteID := newsFixture(t, db, "shell-news")
	if _, err := db.UpsertSiteAnnouncements(siteID, []store.SiteAnnouncement{
		{UpstreamID: "1", Content: "stale", PublishedAt: "2026-10-01T00:00:00Z"},
	}, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	removed, err := db.DeleteUnusedSite(siteID)
	if err != nil || !removed {
		t.Fatalf("prune: removed=%v err=%v", removed, err)
	}
	feed, err := db.SiteAnnouncements(10)
	if err != nil {
		t.Fatal(err)
	}
	if len(feed) != 0 {
		t.Fatalf("feed after pruning the shell site = %+v, want empty", feed)
	}
}
