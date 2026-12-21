package sitenews_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/lan/meta-gateway/internal/domain"
	"github.com/lan/meta-gateway/internal/sitenews"
	"github.com/lan/meta-gateway/internal/store"
)

// mutableBoardServer lets a test publish a new announcement between rounds,
// proving that a muted site is not fetched (a new row never appears) and that
// resuming it collects the row.
type mutableBoardServer struct {
	mu            sync.Mutex
	announcements []map[string]any
	server        *httptest.Server
}

func newMutableBoardServer(t *testing.T, announcements []map[string]any) *mutableBoardServer {
	t.Helper()
	board := &mutableBoardServer{announcements: announcements}
	board.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/status" {
			http.NotFound(w, r)
			return
		}
		board.mu.Lock()
		found := append([]map[string]any(nil), board.announcements...)
		board.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"success": true,
			"data":    map[string]any{"announcements": found},
		})
	}))
	t.Cleanup(board.server.Close)
	return board
}

func (b *mutableBoardServer) publish(announcements []map[string]any) {
	b.mu.Lock()
	b.announcements = announcements
	b.mu.Unlock()
}

func newsConnection(t *testing.T, db *store.DB, siteID int64) int64 {
	t.Helper()
	channelID, err := db.Channel.Create(&domain.Channel{
		SiteID: &siteID, Name: "news-conn", Status: domain.StatusEnabled,
	})
	if err != nil {
		t.Fatal(err)
	}
	return channelID
}

func TestRefreshSkipsSiteAfterItsLastConnectionIsDeleted(t *testing.T) {
	db := openNewsDB(t)
	board := newMutableBoardServer(t, []map[string]any{
		{"id": 1, "content": "first notice", "publishDate": "2026-10-01T00:00:00Z"},
	})
	siteID := newAPISite(t, db, "mutable-site", board.server.URL, "new-api")
	channelID := newsConnection(t, db, siteID)

	service := sitenews.NewService(db, nil, nil)
	first, err := service.Refresh(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if first.Sites != 1 || first.Added != 1 {
		t.Fatalf("first round = %+v, want 1 site and 1 added", first)
	}

	// The site publishes something new; deleting the last connection must stop
	// the poller before it ever sees it.
	board.publish([]map[string]any{
		{"id": 1, "content": "first notice", "publishDate": "2026-10-01T00:00:00Z"},
		{"id": 2, "content": "after the connection left", "publishDate": "2026-10-02T00:00:00Z"},
	})
	if err := db.Channel.Delete(channelID); err != nil {
		t.Fatal(err)
	}
	second, err := service.Refresh(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if second.Sites != 0 || second.Fetched != 0 || second.Added != 0 {
		t.Fatalf("round after deleting the last connection = %+v, want no sites read", second)
	}
	feed, err := service.Feed(10)
	if err != nil {
		t.Fatal(err)
	}
	if len(feed.Items) != 1 || feed.Sites.Readable != 0 {
		t.Fatalf("feed after deletion = %+v, want the stored notice and no readable site", feed)
	}

	// Re-adding a connection restores collection.
	newsConnection(t, db, siteID)
	third, err := service.Refresh(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if third.Sites != 1 || third.Added != 1 {
		t.Fatalf("round after re-adding a connection = %+v, want 1 site and the new notice", third)
	}
	feed, err = service.Feed(10)
	if err != nil {
		t.Fatal(err)
	}
	if len(feed.Items) != 2 {
		t.Fatalf("feed after re-adding = %d items, want 2", len(feed.Items))
	}
}

func TestMutedSiteIsListedForResumeAndNotPolled(t *testing.T) {
	db := openNewsDB(t)
	board := newMutableBoardServer(t, []map[string]any{
		{"id": 1, "content": "before mute", "publishDate": "2026-10-01T00:00:00Z"},
	})
	siteID := newAPISite(t, db, "muted-site", board.server.URL, "new-api")
	service := sitenews.NewService(db, nil, nil)
	if _, err := service.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	found, err := service.SetSiteEnabled(siteID, false)
	if err != nil || !found {
		t.Fatalf("mute: found=%v err=%v", found, err)
	}

	board.publish([]map[string]any{
		{"id": 1, "content": "before mute", "publishDate": "2026-10-01T00:00:00Z"},
		{"id": 2, "content": "while muted", "publishDate": "2026-10-02T00:00:00Z"},
	})
	result, err := service.Refresh(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if result.Sites != 0 || result.Added != 0 {
		t.Fatalf("round with the site muted = %+v, want no sites read", result)
	}
	feed, err := service.Feed(10)
	if err != nil {
		t.Fatal(err)
	}
	if len(feed.Items) != 1 {
		t.Fatalf("feed after mute = %d items, want the stored one only", len(feed.Items))
	}
	if len(feed.DisabledSites) != 1 || feed.DisabledSites[0].ID != siteID || feed.DisabledSites[0].Name != "muted-site" {
		t.Fatalf("disabled sites = %+v, want the muted site listed", feed.DisabledSites)
	}
	if feed.Sites.Readable != 0 || feed.Sites.Reported != 0 {
		t.Fatalf("coverage with the site muted = %+v, want nothing readable or reported", feed.Sites)
	}

	found, err = service.SetSiteEnabled(siteID, true)
	if err != nil || !found {
		t.Fatalf("resume: found=%v err=%v", found, err)
	}
	result, err = service.Refresh(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if result.Sites != 1 || result.Added != 1 {
		t.Fatalf("round after resume = %+v, want the missed notice collected", result)
	}
}
