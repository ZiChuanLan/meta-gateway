-- Site news collection belongs to the connection: once a site's last channel is
-- deleted, the notice-board poller must stop reading that site. The switch is
-- per site (not per channel) because the board and stored announcements are
-- site-scoped, and it stays reversible from the console.
ALTER TABLE sites ADD COLUMN site_news_enabled INTEGER NOT NULL DEFAULT 1;

-- Backfill the same rule for sites whose connections were deleted before this
-- column existed. The external check-in family never has a channel by design,
-- so it is left alone, matching the check-in cleanup.
UPDATE sites
   SET site_news_enabled = 0
 WHERE platform <> 'external-checkin'
   AND id NOT IN (SELECT site_id FROM channels WHERE site_id IS NOT NULL);

-- Announcements written before cascade deletion existed can outlive their site.
DELETE FROM site_announcements
 WHERE site_id NOT IN (SELECT id FROM sites);
