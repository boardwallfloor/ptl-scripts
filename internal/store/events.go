package store

import (
	"database/sql"
	"time"
)

// Event types recorded in click_events / click_daily.
const (
	EventView        = "view"
	EventWAClick     = "wa_click"
	EventShopeeClick = "shopee_click"
)

// ClickEvent is one outbound click or product view.
type ClickEvent struct {
	ProductID   int64
	EventType   string
	Source      string
	VisitorHash string
	Day         string // WIB date (YYYY-MM-DD) for rollups
}

// AnalyticsRow is a per-product aggregate for a date range.
type AnalyticsRow struct {
	ProductID   int64
	Name        string
	Slug        string
	IsPublished bool
	Views       int64
	WAClicks    int64
	ShopeeClick int64
}

// CTR returns clicks / views as a percentage (0 when no views).
func (r AnalyticsRow) CTR() float64 {
	if r.Views == 0 {
		return 0
	}
	return float64(r.WAClicks+r.ShopeeClick) * 100 / float64(r.Views)
}

// AnalyticsTotals summarises a date range.
type AnalyticsTotals struct {
	Views       int64
	WAClicks    int64
	ShopeeClick int64
	Products    int64
}

// Jakarta is the store timezone (WIB) used for day rollups.
var Jakarta = time.FixedZone("WIB", 7*3600)

// TodayWIB returns the current date in WIB.
func TodayWIB() string { return time.Now().In(Jakarta).Format("2006-01-02") }

// InsertEvent writes a single event and upserts the daily rollup (used for tests/CLI).
func (s *Store) InsertEvent(ev ClickEvent) error {
	return s.InsertEvents([]ClickEvent{ev})
}

// InsertEvents writes a batch of events and rollups in one transaction.
func (s *Store) InsertEvents(events []ClickEvent) error {
	if len(events) == 0 {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := nowUTC()
	evStmt, err := tx.Prepare(`INSERT INTO click_events(product_id, event_type, source, visitor_hash, created_at) VALUES (?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer evStmt.Close()
	dayStmt, err := tx.Prepare(`INSERT INTO click_daily(day, product_id, event_type, source, count) VALUES (?, ?, ?, ?, 1)
		ON CONFLICT(day, product_id, event_type, source) DO UPDATE SET count = count + 1`)
	if err != nil {
		return err
	}
	defer dayStmt.Close()
	for _, ev := range events {
		if ev.Day == "" {
			ev.Day = TodayWIB()
		}
		if ev.Source == "" {
			ev.Source = "direct"
		}
		var pid any
		if ev.ProductID > 0 {
			pid = ev.ProductID
		}
		if _, err := evStmt.Exec(pid, ev.EventType, ev.Source, ev.VisitorHash, now); err != nil {
			return err
		}
		if _, err := dayStmt.Exec(ev.Day, ev.ProductID, ev.EventType, ev.Source); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// RangeStartDay returns the first WIB day (inclusive) for a range key: 7, 30 or all ("").
func RangeStartDay(rangeKey string, now time.Time) string {
	wib := now.In(Jakarta)
	switch rangeKey {
	case "7":
		return wib.AddDate(0, 0, -6).Format("2006-01-02")
	case "30":
		return wib.AddDate(0, 0, -29).Format("2006-01-02")
	default:
		return ""
	}
}

// Analytics returns totals and per-product rows for events on/after startDay ("" = all time).
func (s *Store) Analytics(startDay string) (AnalyticsTotals, []AnalyticsRow, error) {
	var totals AnalyticsTotals
	where := ""
	args := []any{}
	if startDay != "" {
		where = " WHERE day >= ?"
		args = append(args, startDay)
	}
	err := s.db.QueryRow(`SELECT
		COALESCE(SUM(CASE WHEN event_type = 'view' THEN count ELSE 0 END), 0),
		COALESCE(SUM(CASE WHEN event_type = 'wa_click' THEN count ELSE 0 END), 0),
		COALESCE(SUM(CASE WHEN event_type = 'shopee_click' THEN count ELSE 0 END), 0),
		COUNT(DISTINCT CASE WHEN product_id > 0 THEN product_id END)
		FROM click_daily`+where, args...).Scan(&totals.Views, &totals.WAClicks, &totals.ShopeeClick, &totals.Products)
	if err != nil {
		return totals, nil, err
	}
	q := `SELECT d.product_id, COALESCE(p.name, '(produk dihapus)'), COALESCE(p.slug, ''), COALESCE(p.is_published, 0),
		COALESCE(SUM(CASE WHEN d.event_type = 'view' THEN d.count ELSE 0 END), 0) AS views,
		COALESCE(SUM(CASE WHEN d.event_type = 'wa_click' THEN d.count ELSE 0 END), 0) AS wa_clicks,
		COALESCE(SUM(CASE WHEN d.event_type = 'shopee_click' THEN d.count ELSE 0 END), 0) AS shopee_clicks
		FROM click_daily d LEFT JOIN products p ON p.id = d.product_id
		WHERE d.product_id > 0` + map[bool]string{true: " AND d.day >= ?", false: ""}[startDay != ""] + `
		GROUP BY d.product_id ORDER BY (wa_clicks + shopee_clicks) DESC, views DESC`
	qargs := []any{}
	if startDay != "" {
		qargs = append(qargs, startDay)
	}
	rows, err := s.db.Query(q, qargs...)
	if err != nil {
		return totals, nil, err
	}
	defer rows.Close()
	var out []AnalyticsRow
	for rows.Next() {
		var r AnalyticsRow
		if err := rows.Scan(&r.ProductID, &r.Name, &r.Slug, &r.IsPublished, &r.Views, &r.WAClicks, &r.ShopeeClick); err != nil {
			return totals, nil, err
		}
		out = append(out, r)
	}
	return totals, out, rows.Err()
}

// SourceBreakdown returns click counts grouped by source for a range.
func (s *Store) SourceBreakdown(startDay string) (map[string][2]int64, error) {
	where := " WHERE event_type IN ('wa_click','shopee_click')"
	args := []any{}
	if startDay != "" {
		where += " AND day >= ?"
		args = append(args, startDay)
	}
	rows, err := s.db.Query(`SELECT source,
		COALESCE(SUM(CASE WHEN event_type = 'wa_click' THEN count ELSE 0 END), 0),
		COALESCE(SUM(CASE WHEN event_type = 'shopee_click' THEN count ELSE 0 END), 0)
		FROM click_daily`+where+` GROUP BY source ORDER BY 2 DESC, 3 DESC`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][2]int64{}
	for rows.Next() {
		var src string
		var wa, sp int64
		if err := rows.Scan(&src, &wa, &sp); err != nil {
			return nil, err
		}
		out[src] = [2]int64{wa, sp}
	}
	return out, rows.Err()
}

// PruneEvents deletes raw click_events older than beforeDay (WIB date, exclusive of newer).
// Rollups in click_daily are kept forever.
func (s *Store) PruneEvents(beforeDay string) (int64, error) {
	// created_at is UTC "YYYY-MM-DD HH:MM:SS"; comparing date() against a WIB day is intentional and approximate by timezone offset.
	res, err := s.db.Exec(`DELETE FROM click_events WHERE date(created_at) < ?`, beforeDay)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// PublicCounts returns published/ready product counts for hero stats and filters.
func (s *Store) PublicCounts() (total, ready int, err error) {
	err = s.db.QueryRow(`SELECT COUNT(*), COALESCE(SUM(CASE WHEN stock_status = 'ready' THEN 1 ELSE 0 END), 0) FROM products WHERE is_published = 1`).
		Scan(&total, &ready)
	return total, ready, err
}

// AllImagePaths returns every distinct image base path (used by orphan cleanup).
func (s *Store) AllImagePaths() (map[string]bool, error) {
	rows, err := s.db.Query(`SELECT DISTINCT file_path FROM product_images`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		out[p] = true
	}
	return out, rows.Err()
}

// ProductIDBySlug returns the numeric product id for a slug (used by tracker/redirects).
func (s *Store) ProductIDBySlug(slug string) (int64, bool, error) {
	var id int64
	var published bool
	err := s.db.QueryRow(`SELECT id, is_published FROM products WHERE slug = ?`, slug).Scan(&id, &published)
	if err == sql.ErrNoRows {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	return id, published, nil
}
