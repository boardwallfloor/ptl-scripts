package admin

import (
	"encoding/csv"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	qrcode "github.com/skip2/go-qrcode"

	"citytop/internal/domain"
	"citytop/internal/store"
)

// AnalyticsRowVM is one product row in the analytics table.
type AnalyticsRowVM struct {
	ProductID   int64
	Name        string
	Slug        string
	URL         string
	Views       int64
	WAClicks    int64
	ShopeeClick int64
	TotalClicks int64
	CTR         string
	IsPublished bool
	Deleted     bool
}

// SourceVM is one attribution source row.
type SourceVM struct {
	Source      string
	Label       string
	WAClicks    int64
	ShopeeClick int64
	Total       int64
}

// RangeTab is a date-range selector tab.
type RangeTab struct {
	Key    string
	Label  string
	URL    string
	Active bool
}

func normalizeRange(v string) string {
	switch v {
	case "30", "all":
		return v
	default:
		return "7"
	}
}

func rangeLabel(key string) string {
	switch key {
	case "30":
		return "30 hari terakhir"
	case "all":
		return "Semua waktu"
	default:
		return "7 hari terakhir"
	}
}

func sourceLabel(s string) string {
	switch s {
	case "qr":
		return "QR Code"
	case "wa":
		return "Tombol WhatsApp (PDP)"
	case "shopee":
		return "Tombol Shopee (PDP)"
	case "home":
		return "Beranda"
	case "katalog":
		return "Halaman Katalog"
	case "related":
		return "Produk Terkait"
	case "direct":
		return "Langsung / tanpa sumber"
	default:
		return s
	}
}

func (h *Handler) analyticsFor(rangeKey string) (store.AnalyticsTotals, []AnalyticsRowVM, []SourceVM, string) {
	now := time.Now()
	startDay := store.RangeStartDay(rangeKey, now)
	totals, rows, err := h.Store.Analytics(startDay)
	if err != nil {
		h.Log.Error("admin: analytics", "err", err)
	}
	vms := make([]AnalyticsRowVM, 0, len(rows))
	for _, r := range rows {
		total := r.WAClicks + r.ShopeeClick
		vm := AnalyticsRowVM{
			ProductID: r.ProductID, Name: r.Name, Slug: r.Slug, Views: r.Views,
			WAClicks: r.WAClicks, ShopeeClick: r.ShopeeClick, TotalClicks: total,
			CTR: fmt.Sprintf("%.1f%%", r.CTR()), IsPublished: r.IsPublished,
		}
		if r.Slug != "" {
			vm.URL = "/p/" + r.Slug
		} else {
			vm.Deleted = true
		}
		vms = append(vms, vm)
	}
	rawSrc, err := h.Store.SourceBreakdown(startDay)
	if err != nil {
		h.Log.Error("admin: source breakdown", "err", err)
	}
	sources := make([]SourceVM, 0, len(rawSrc))
	for s, v := range rawSrc {
		sources = append(sources, SourceVM{Source: s, Label: sourceLabel(s), WAClicks: v[0], ShopeeClick: v[1], Total: v[0] + v[1]})
	}
	sort.Slice(sources, func(i, j int) bool {
		if sources[i].Total != sources[j].Total {
			return sources[i].Total > sources[j].Total
		}
		return sources[i].Label < sources[j].Label
	})
	return totals, vms, sources, startDay
}

func ctrText(clicks, views int64) string {
	if views == 0 {
		return "0,0%"
	}
	return fmt.Sprintf("%.1f%%", float64(clicks)*100/float64(views))
}

// AnalyticsPage renders GET /admin/analitik.
func (h *Handler) AnalyticsPage(w http.ResponseWriter, r *http.Request) {
	rangeKey := normalizeRange(r.URL.Query().Get("range"))
	totals, rows, sources, startDay := h.analyticsFor(rangeKey)
	totalClicks := totals.WAClicks + totals.ShopeeClick
	tabs := make([]RangeTab, 0, 3)
	for _, t := range []struct{ Key, Label string }{{"7", "7 Hari"}, {"30", "30 Hari"}, {"all", "Semua Waktu"}} {
		tabs = append(tabs, RangeTab{Key: t.Key, Label: t.Label, URL: "/admin/analitik?range=" + t.Key, Active: t.Key == rangeKey})
	}
	data := h.base(r, "analitik", "Analitik")
	data["Range"] = rangeKey
	data["RangeLabel"] = rangeLabel(rangeKey)
	data["Tabs"] = tabs
	data["Totals"] = totals
	data["TotalClicks"] = totalClicks
	data["TotalViewsText"] = domain.FormatIDR(totals.Views)
	data["CTRText"] = ctrText(totalClicks, totals.Views)
	data["Rows"] = rows
	data["Sources"] = sources
	data["HasData"] = len(rows) > 0
	data["Since"] = startDay
	data["ExportURL"] = "/admin/analitik.csv?range=" + rangeKey
	data["PRDTriggerNote"] = "Pantau rasio klik (WA + Shopee) terhadap kunjungan. Jika minat pesan langsung konsisten tinggi, pertimbangkan Phase 2 (checkout sendiri)."
	h.render(w, r, http.StatusOK, "admin_analytics_page", data)
}

// AnalyticsCSV handles GET /admin/analitik.csv.
func (h *Handler) AnalyticsCSV(w http.ResponseWriter, r *http.Request) {
	rangeKey := normalizeRange(r.URL.Query().Get("range"))
	totals, rows, _, _ := h.analyticsFor(rangeKey)
	var b strings.Builder
	cw := csv.NewWriter(&b)
	cw.Write([]string{"product_id", "nama_produk", "slug", "views", "wa_clicks", "shopee_clicks", "total_clicks", "ctr"})
	for _, row := range rows {
		_ = cw.Write([]string{strconv.FormatInt(row.ProductID, 10), row.Name, row.Slug, strconv.FormatInt(row.Views, 10), strconv.FormatInt(row.WAClicks, 10), strconv.FormatInt(row.ShopeeClick, 10), strconv.FormatInt(row.TotalClicks, 10), row.CTR})
	}
	_ = cw.Write([]string{"", "TOTAL", "", strconv.FormatInt(totals.Views, 10), strconv.FormatInt(totals.WAClicks, 10), strconv.FormatInt(totals.ShopeeClick, 10), strconv.FormatInt(totals.WAClicks+totals.ShopeeClick, 10), ctrText(totals.WAClicks+totals.ShopeeClick, totals.Views)})
	cw.Flush()
	filename := fmt.Sprintf("analitik-%s-%s.csv", rangeKey, time.Now().In(store.Jakarta).Format("20060102"))
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+filename+`"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte("\xEF\xBB\xBF" + b.String()))
}

// QR handles GET /admin/qr/{name} where name is "<slug>.png|svg" or "home.png|svg".
func (h *Handler) QR(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	ext := strings.ToLower(filepath.Ext(name))
	base := strings.TrimSuffix(name, filepath.Ext(name))
	var target, filename string
	if base == "home" {
		target = h.BaseURL + "/?src=qr"
		filename = "qr-home"
	} else {
		p, err := h.Store.ProductBySlug(base, false)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				h.notFound(w, r)
				return
			}
			h.adminError(w, err)
			return
		}
		target = h.BaseURL + "/p/" + p.Slug + "?src=qr"
		filename = "qr-" + p.Slug
	}
	switch ext {
	case ".png":
		png, err := qrcode.Encode(target, qrcode.Medium, 768)
		if err != nil {
			h.adminError(w, err)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Content-Disposition", `attachment; filename="`+filename+`.png"`)
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(png)
	case ".svg":
		q, err := qrcode.New(target, qrcode.Medium)
		if err != nil {
			h.adminError(w, err)
			return
		}
		bm := q.Bitmap()
		n := len(bm)
		var b strings.Builder
		fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" width="768" height="768" shape-rendering="crispEdges"><rect width="%d" height="%d" fill="#ffffff"/><path fill="#000000" d="`, n, n, n, n)
		for y := 0; y < n; y++ {
			for x := 0; x < n; x++ {
				if bm[y][x] {
					fmt.Fprintf(&b, "M%d %dh1v1h-1z", x, y)
				}
			}
		}
		b.WriteString(`"/></svg>`)
		w.Header().Set("Content-Type", "image/svg+xml")
		w.Header().Set("Content-Disposition", `attachment; filename="`+filename+`.svg"`)
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write([]byte(b.String()))
	default:
		h.notFound(w, r)
	}
}
