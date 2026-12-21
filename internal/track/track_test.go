package track_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"citytop"
	"citytop/internal/store"
	"citytop/internal/track"
)

type env struct {
	st      *store.Store
	tr      *track.Tracker
	h       *track.Handler
	cancel  context.CancelFunc
	flushed bool
}

func newEnv(t *testing.T) *env {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "track.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Migrate(citytop.Assets); err != nil {
		t.Fatal(err)
	}
	_ = st.SeedDefaultSettings()
	catID, _ := st.CreateCategory(store.Category{Name: "Kategori", Slug: "kategori"})
	override := int64(150000)
	botol := store.Product{
		CategoryID: catID, Name: "Botol Minum", Slug: "botol", SKU: "BT-1", PriceIDR: 100000, PromoPriceIDR: ptr(80000),
		StockStatus: store.StockReady, IsPublished: true, ShopeeURL: "https://shopee.co.id/botol",
		Variants: []store.Variant{
			{Label: "Hitam", SKU: "BT-1-HTM", StockStatus: store.StockReady},
			{Label: "Krem", SKU: "BT-1-KRM", PriceOverrideIDR: &override, StockStatus: store.StockOut},
		},
	}
	if err := st.CreateProduct(&botol); err != nil {
		t.Fatal(err)
	}
	sendok := store.Product{CategoryID: catID, Name: "Sendok", Slug: "sendok", SKU: "SD-1", PriceIDR: 30000, StockStatus: store.StockReady, IsPublished: true}
	if err := st.CreateProduct(&sendok); err != nil {
		t.Fatal(err)
	}
	// unpublished product must not be reachable
	draft := store.Product{CategoryID: catID, Name: "Draf", Slug: "draf", SKU: "DR-1", PriceIDR: 10000, StockStatus: store.StockReady, IsPublished: false}
	_ = st.CreateProduct(&draft)

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	tr := track.New(st, log)
	ctx, cancel := context.WithCancel(context.Background())
	tr.Start(ctx)
	e := &env{st: st, tr: tr, cancel: cancel, h: &track.Handler{Store: st, Tracker: tr, BaseURL: "https://contoh.id", Log: log}}
	t.Cleanup(func() {
		st.Close()
	})
	return e
}

func ptr(v int64) *int64 { return &v }

func (e *env) flush() {
	if e.flushed {
		return
	}
	e.flushed = true
	e.cancel()
	e.tr.Wait()
}

func waCall(e *env, slug, query string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, "/go/wa/"+slug+"?"+query, nil)
	req.SetPathValue("slug", slug)
	rec := httptest.NewRecorder()
	e.h.WA(rec, req)
	return rec
}

func waText(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	loc := rec.Header().Get("location")
	u, err := url.Parse(loc)
	if err != nil {
		t.Fatalf("bad location %q: %v", loc, err)
	}
	return u.Query().Get("text")
}

func TestWARedirectsAndMessageTemplates(t *testing.T) {
	e := newEnv(t)

	// 1) Out-of-stock variant with override price and qr source
	rec := waCall(e, "botol", "src=qr&v=2")
	if rec.Code != http.StatusFound {
		t.Fatalf("status = %d, want 302", rec.Code)
	}
	if cc := rec.Header().Get("cache-control"); cc != "no-store" {
		t.Errorf("cache-control = %q, want no-store", cc)
	}
	loc := rec.Header().Get("location")
	if !strings.HasPrefix(loc, "https://wa.me/6281234567890?text=") {
		t.Errorf("location = %q", loc)
	}
	msg := waText(t, rec)
	for _, want := range []string{
		"Halo TOKO, saya ingin bertanya ketersediaan produk berikut:",
		"• Produk: Botol Minum", "• Varian: Krem", "• SKU: BT-1-KRM", "• Harga: Rp150.000",
		"• Status: Habis / Out of Stock", "• Link: https://contoh.id/p/botol?src=qr",
	} {
		if !strings.Contains(msg, want) {
			t.Errorf("OOS message missing %q\n%s", want, msg)
		}
	}

	// 2) No variant id, no src -> first (default) variant, promo price, src=wa
	rec = waCall(e, "botol", "")
	msg = waText(t, rec)
	for _, want := range []string{"saya ingin memesan", "• Varian: Hitam", "• SKU: BT-1-HTM", "• Harga: Rp80.000", "• Status: Ready Stock", "?src=wa"} {
		if !strings.Contains(msg, want) {
			t.Errorf("order message missing %q\n%s", want, msg)
		}
	}

	// 3) Unknown variant id falls back to default variant
	rec = waCall(e, "botol", "v=999")
	if msg = waText(t, rec); !strings.Contains(msg, "• Varian: Hitam") {
		t.Errorf("unknown variant should fall back to default:\n%s", msg)
	}

	// 4) Product without variants
	rec = waCall(e, "sendok", "src=katalog")
	msg = waText(t, rec)
	if strings.Contains(msg, "• Varian:") || !strings.Contains(msg, "• SKU: SD-1") || !strings.Contains(msg, "• Harga: Rp30.000") {
		t.Errorf("no-variant message wrong:\n%s", msg)
	}

	// 5) Unknown slug / draft → 404
	if rec = waCall(e, "tidak-ada", ""); rec.Code != http.StatusNotFound {
		t.Errorf("unknown slug status = %d, want 404", rec.Code)
	}
	if rec = waCall(e, "draf", ""); rec.Code != http.StatusNotFound {
		t.Errorf("draft product status = %d, want 404", rec.Code)
	}

	e.flush()
	totals, rows, err := e.st.Analytics("")
	if err != nil {
		t.Fatal(err)
	}
	if totals.WAClicks != 4 {
		t.Errorf("wa clicks = %d, want 4", totals.WAClicks)
	}
	if len(rows) != 2 {
		t.Fatalf("analytics rows = %d, want 2", len(rows))
	}
	if rows[0].Slug != "botol" || rows[0].WAClicks != 3 || rows[1].Slug != "sendok" || rows[1].WAClicks != 1 {
		t.Errorf("unexpected analytics rows: %+v", rows)
	}
}

func TestShopeeRedirect(t *testing.T) {
	e := newEnv(t)
	req := httptest.NewRequest(http.MethodGet, "/go/shopee/botol?src=katalog", nil)
	req.SetPathValue("slug", "botol")
	rec := httptest.NewRecorder()
	e.h.Shopee(rec, req)
	if rec.Code != http.StatusFound || rec.Header().Get("location") != "https://shopee.co.id/botol" {
		t.Errorf("shopee redirect = %d %q", rec.Code, rec.Header().Get("location"))
	}
	// product without URL falls back to its PDP and records nothing
	req = httptest.NewRequest(http.MethodGet, "/go/shopee/sendok", nil)
	req.SetPathValue("slug", "sendok")
	rec = httptest.NewRecorder()
	e.h.Shopee(rec, req)
	if rec.Code != http.StatusFound || rec.Header().Get("location") != "/p/sendok" {
		t.Errorf("fallback redirect = %d %q", rec.Code, rec.Header().Get("location"))
	}
	// unknown → 404
	req = httptest.NewRequest(http.MethodGet, "/go/shopee/nope", nil)
	req.SetPathValue("slug", "nope")
	rec = httptest.NewRecorder()
	e.h.Shopee(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Errorf("unknown shopee status = %d", rec.Code)
	}

	e.flush()
	totals, rows, _ := e.st.Analytics("")
	if totals.ShopeeClick != 1 || len(rows) != 1 || rows[0].Slug != "botol" {
		t.Errorf("shopee events: totals=%+v rows=%+v", totals, rows)
	}
	src, _ := e.st.SourceBreakdown("")
	if src["katalog"] != [2]int64{0, 1} {
		t.Errorf("source breakdown = %v", src)
	}
}

func beacon(e *env, method, body, ua string, extra map[string]string) int {
	req := httptest.NewRequest(method, "/api/e", strings.NewReader(body))
	req.RemoteAddr = "203.0.113.9:5555"
	req.Header.Set("Content-Type", "application/json")
	if ua != "" {
		req.Header.Set("User-Agent", ua)
	}
	for k, v := range extra {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	e.h.Beacon(rec, req)
	return rec.Code
}

func TestBeaconDedupeBotsAndValidation(t *testing.T) {
	e := newEnv(t)
	ua := "Mozilla/5.0 (Linux; Android 14) TestBrowser/1.0"
	body := `{"s":"botol","src":"qr"}`
	if code := beacon(e, http.MethodPost, body, ua, nil); code != http.StatusNoContent {
		t.Fatalf("first beacon = %d, want 204", code)
	}
	// duplicate from same visitor/product/day is de-duplicated
	if code := beacon(e, http.MethodPost, body, ua, nil); code != http.StatusNoContent {
		t.Fatalf("duplicate beacon = %d, want 204", code)
	}
	// different product counts separately
	if code := beacon(e, http.MethodPost, `{"s":"sendok"}`, ua, nil); code != http.StatusNoContent {
		t.Errorf("other product beacon = %d", code)
	}
	// bot user agents are ignored (still 204, but not counted)
	beacon(e, http.MethodPost, `{"s":"botol"}`, "Googlebot/2.1 (+http://www.google.com/bot.html)", nil)
	beacon(e, http.MethodPost, `{"s":"botol"}`, "facebookexternalhit/1.1", nil)
	// prefetch requests are ignored
	beacon(e, http.MethodPost, `{"s":"botol"}`, "Mozilla/5.0 Prefetch", map[string]string{"Sec-Purpose": "prefetch"})
	// unknown product / bad JSON / GET
	beacon(e, http.MethodPost, `{"s":"tidak-ada"}`, ua, nil)
	beacon(e, http.MethodPost, `not-json`, ua, nil)
	if code := beacon(e, http.MethodGet, "", ua, nil); code != http.StatusMethodNotAllowed {
		t.Errorf("GET beacon = %d, want 405", code)
	}
	// draft product views are ignored
	beacon(e, http.MethodPost, `{"s":"draf"}`, ua, nil)

	e.flush()
	totals, rows, _ := e.st.Analytics("")
	if totals.Views != 2 {
		t.Errorf("views = %d, want 2 (1 botol + 1 sendok; dedupe + bots + prefetch ignored)", totals.Views)
	}
	if totals.Products != 2 || len(rows) != 2 {
		t.Errorf("rows = %+v", rows)
	}
	src, _ := e.st.SourceBreakdown("")
	if len(src) != 0 {
		t.Errorf("views must not appear in click source breakdown: %v", src)
	}
}

func TestTrackerBufferDropDoesNotBlock(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	st, err := store.Open(filepath.Join(t.TempDir(), "drop.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	_ = st.Migrate(citytop.Assets)
	tr := track.New(st, log) // not started: buffer fills, extra events drop without blocking
	done := make(chan struct{})
	go func() {
		for i := 0; i < 5000; i++ {
			tr.Enqueue(store.ClickEvent{ProductID: 1, EventType: store.EventView})
		}
		close(done)
	}()
	<-done
}
