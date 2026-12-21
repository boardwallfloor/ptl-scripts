package app_test

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"citytop"
	"citytop/internal/app"
	"citytop/internal/config"
	"citytop/internal/media"
	"citytop/internal/seed"
	"citytop/internal/store"
)

var csrfRe = regexp.MustCompile(`name="_csrf" value="([^"]+)"`)

func newTestApp(t *testing.T) (*httptest.Server, *store.Store, *app.App) {
	t.Helper()
	dir := t.TempDir()
	cfg := config.Config{
		BaseURL: "https://contoh.id", DBPath: filepath.Join(dir, "catalog.db"), MediaDir: filepath.Join(dir, "media"),
		PageSize: 9, MaxUploadBytes: 10 << 20,
	}
	st, err := store.Open(cfg.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Migrate(citytop.Assets); err != nil {
		t.Fatal(err)
	}
	_ = st.SeedDefaultSettings()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	ms := media.New(cfg.MediaDir, cfg.MaxUploadBytes)
	if err := seed.SeedDemo(st, ms, "admin@test.local", "admin12345", true, log); err != nil {
		t.Fatal(err)
	}
	a, err := app.New(cfg, st, log)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(a.Handler())
	t.Cleanup(func() {
		srv.Close()
		a.Close()
		st.Close()
	})
	return srv, st, a
}

func noRedirectClient(t *testing.T) *http.Client {
	t.Helper()
	jar, _ := cookiejar.New(nil)
	return &http.Client{Jar: jar, CheckRedirect: func(req *http.Request, via []*http.Request) error { return http.ErrUseLastResponse }}
}

func get(t *testing.T, c *http.Client, u string, headers map[string]string) (*http.Response, string) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, u, nil)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, string(b)
}

func TestPublicRoutesAndRendering(t *testing.T) {
	srv, st, _ := newTestApp(t)
	c := noRedirectClient(t)

	resp, body := get(t, c, srv.URL+"/", nil)
	if resp.StatusCode != 200 || !strings.Contains(body, "Produk Favorit, Siap Dipesan Hari Ini.") {
		t.Fatalf("home: %d", resp.StatusCode)
	}
	if !strings.Contains(resp.Header.Get("Content-Security-Policy"), "default-src 'self'") {
		t.Error("missing CSP")
	}
	if !strings.Contains(resp.Header.Get("Vary"), "HX-Request") {
		t.Errorf("Vary header = %q", resp.Header.Get("Vary"))
	}
	if cc := resp.Header.Get("Cache-Control"); cc != "public, max-age=0, s-maxage=300" {
		t.Errorf("HTML cache-control = %q", cc)
	}

	resp, body = get(t, c, srv.URL+"/produk", nil)
	if resp.StatusCode != 200 || !strings.Contains(body, "Menampilkan 1–9 dari 20 produk") || strings.Count(body, `<article class="p-card`) != 9 {
		t.Errorf("catalog page 1 wrong (%d)", resp.StatusCode)
	}
	resp, body = get(t, c, srv.URL+"/produk?cat=alat-dapur&stock=ready", map[string]string{"HX-Request": "true"})
	if resp.StatusCode != 200 || strings.Contains(body, "<html") || !strings.Contains(body, `id="catalog-results"`) || !strings.Contains(body, "Menampilkan 1–4 dari 4 produk") {
		t.Errorf("htmx partial wrong")
	}
	if resp.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("partial cache-control = %q, want no-store", resp.Header.Get("Cache-Control"))
	}
	resp, body = get(t, c, srv.URL+"/produk?q=termos", nil)
	if !strings.Contains(body, `content="noindex,follow"`) || !strings.Contains(body, "Menampilkan 1–1 dari 1 produk") {
		t.Error("search page should be noindex and filtered")
	}
	resp, body = get(t, c, srv.URL+"/c/alat-dapur", nil)
	if resp.StatusCode != 200 || !strings.Contains(body, "<h1 class=\"page-title\">Alat Dapur</h1>") {
		t.Errorf("category page wrong (%d)", resp.StatusCode)
	}
	if resp, _ = get(t, c, srv.URL+"/c/tidak-ada", nil); resp.StatusCode != 404 {
		t.Errorf("unknown category = %d, want 404", resp.StatusCode)
	}

	resp, body = get(t, c, srv.URL+"/p/botol-minum-termos-500-ml", nil)
	if resp.StatusCode != 200 || !strings.Contains(body, `"@type":"Product"`) || !strings.Contains(body, "TKO-DP-001-HJA") {
		t.Errorf("PDP wrong (%d)", resp.StatusCode)
	}
	if strings.Contains(body, "fonts.googleapis") || strings.Contains(body, "fonts.gstatic") {
		t.Error("PDP must not reference third-party fonts")
	}
	_, body = get(t, c, srv.URL+"/p/sendok-takar-set-5", nil)
	if strings.Contains(body, `id="cta-shopee"`) {
		t.Error("product without shopee_url must hide Shopee CTA")
	}
	if resp, body = get(t, c, srv.URL+"/p/tidak-ada", nil); resp.StatusCode != 404 || !strings.Contains(body, "Halaman Tidak Ditemukan") {
		t.Errorf("404 page wrong (%d)", resp.StatusCode)
	}

	resp, body = get(t, c, srv.URL+"/sitemap.xml", nil)
	if resp.StatusCode != 200 || strings.Count(body, "<loc>") != 26 {
		t.Errorf("sitemap wrong (%d, %d locs)", resp.StatusCode, strings.Count(body, "<loc>"))
	}
	_, body = get(t, c, srv.URL+"/robots.txt", nil)
	if !strings.Contains(body, "Sitemap: https://contoh.id/sitemap.xml") || !strings.Contains(body, "Disallow: /admin") {
		t.Error("robots.txt wrong")
	}
	if resp, body = get(t, c, srv.URL+"/healthz", nil); resp.StatusCode != 200 || !strings.Contains(body, "ok") {
		t.Error("healthz wrong")
	}
	// static asset fingerprint + immutable cache
	_, home := get(t, c, srv.URL+"/", nil)
	m := regexp.MustCompile(`href="(/static/css/site\.css\?v=[a-f0-9]+)"`).FindStringSubmatch(home)
	if m == nil {
		t.Fatal("fingerprinted css link not found")
	}
	resp, _ = get(t, c, srv.URL+m[1], nil)
	if resp.StatusCode != 200 || !strings.Contains(resp.Header.Get("Cache-Control"), "immutable") || !strings.Contains(resp.Header.Get("Content-Type"), "text/css") {
		t.Errorf("static css headers wrong: %q %q", resp.Header.Get("Cache-Control"), resp.Header.Get("Content-Type"))
	}
	if resp, _ = get(t, c, srv.URL+"/static/../go.mod", nil); resp.StatusCode == 200 {
		t.Errorf("static traversal leaked a file: %d", resp.StatusCode)
	}
	if resp, _ = get(t, c, srv.URL+"/static/..%2Fgo.mod", nil); resp.StatusCode != 404 {
		t.Errorf("encoded static traversal = %d, want 404", resp.StatusCode)
	}

	// tracking redirects
	resp, _ = get(t, c, srv.URL+"/go/wa/kotak-makan-sekat-3?src=qr", nil)
	loc := resp.Header.Get("Location")
	if resp.StatusCode != 302 || !strings.HasPrefix(loc, "https://wa.me/6281234567890?text=") {
		t.Fatalf("/go/wa = %d %q", resp.StatusCode, loc)
	}
	u, _ := url.Parse(loc)
	if msg := u.Query().Get("text"); !strings.Contains(msg, "Varian: Krem") || !strings.Contains(msg, "?src=qr") {
		t.Errorf("WA message = %q", msg)
	}
	resp, _ = get(t, c, srv.URL+"/go/shopee/headphone-wireless-over-ear", nil)
	if resp.StatusCode != 302 || resp.Header.Get("Location") != "https://shopee.co.id/tokocontoh" {
		t.Errorf("/go/shopee = %d %q", resp.StatusCode, resp.Header.Get("Location"))
	}
	resp, _ = get(t, c, srv.URL+"/go/wa/tidak-ada", nil)
	if resp.StatusCode != 404 {
		t.Errorf("/go/wa unknown = %d", resp.StatusCode)
	}
	// beacon
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/e", strings.NewReader(`{"s":"botol-minum-termos-500-ml","src":"qr"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Mozilla/5.0 SmokeTest")
	breq, _ := c.Do(req)
	breq.Body.Close()
	if breq.StatusCode != 204 {
		t.Errorf("beacon = %d, want 204", breq.StatusCode)
	}
	_ = st
}

func TestAdminAuthCSRFAndSettings(t *testing.T) {
	srv, st, _ := newTestApp(t)
	c := noRedirectClient(t)

	// unauthenticated access redirects to login
	resp, _ := get(t, c, srv.URL+"/admin/", nil)
	if resp.StatusCode != 303 || !strings.HasPrefix(resp.Header.Get("Location"), "/admin/masuk") {
		t.Fatalf("unauth /admin = %d %q", resp.StatusCode, resp.Header.Get("Location"))
	}
	// login page + CSRF cookie
	_, loginHTML := get(t, c, srv.URL+"/admin/masuk", nil)
	token := csrfRe.FindStringSubmatch(loginHTML)
	if token == nil {
		t.Fatal("login CSRF token not found")
	}
	base, _ := url.Parse(srv.URL)
	postLogin := func(email, password string) *http.Response {
		form := url.Values{"_csrf": {token[1]}, "email": {email}, "password": {password}, "next": {"/admin"}}
		resp, err := c.PostForm(srv.URL+"/admin/masuk", form)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp
	}
	// 5 failed attempts for a dummy email then 429
	for i := 0; i < 5; i++ {
		if r := postLogin("nobody@test.local", "wrong-password"); r.StatusCode != 401 {
			t.Fatalf("failed login attempt %d = %d, want 401", i+1, r.StatusCode)
		}
	}
	if r := postLogin("nobody@test.local", "wrong-password"); r.StatusCode != 429 {
		t.Fatalf("6th failed login = %d, want 429", r.StatusCode)
	}
	// real login succeeds (separate user key; IP failure count still below the IP cap)
	r := postLogin("admin@test.local", "admin12345")
	if r.StatusCode != 303 || r.Header.Get("Location") != "/admin" {
		t.Fatalf("login = %d %q", r.StatusCode, r.Header.Get("Location"))
	}
	var sessCookie *http.Cookie
	for _, ck := range r.Cookies() {
		if ck.Name == "catalog_session" {
			sessCookie = ck
		}
	}
	if sessCookie == nil || !sessCookie.HttpOnly || sessCookie.SameSite != http.SameSiteLaxMode {
		t.Fatalf("session cookie flags wrong: %+v", sessCookie)
	}
	dashResp, dash := get(t, c, srv.URL+"/admin/", nil)
	if dashResp.StatusCode != 200 || !strings.Contains(dash, "<h1>Dashboard</h1>") {
		t.Fatalf("dashboard = %d", dashResp.StatusCode)
	}
	if dashResp.Header.Get("X-Robots-Tag") == "" || dashResp.Header.Get("Cache-Control") != "no-store" {
		t.Error("admin pages must be no-store + noindex")
	}
	csrf := csrfRe.FindStringSubmatch(dash)
	if csrf == nil {
		t.Fatal("admin csrf token not found")
	}
	// POST without CSRF → 403
	r2, err := c.PostForm(srv.URL+"/admin/pengaturan", url.Values{"store_name": {"HACKED"}})
	if err != nil {
		t.Fatal(err)
	}
	r2.Body.Close()
	if r2.StatusCode != 403 {
		t.Errorf("POST without CSRF = %d, want 403", r2.StatusCode)
	}
	if s, _ := st.Settings(); s["store_name"] == "HACKED" {
		t.Error("settings changed without CSRF!")
	}
	// POST with CSRF → 303, settings saved and reflected on home
	r3, err := c.PostForm(srv.URL+"/admin/pengaturan", url.Values{"_csrf": {csrf[1]}, "store_name": {"TOKO UJI"}, "wa_number": {"628111222333"}, "hero_title": {"Judul Uji."}, "analytics_retention_days": {"30"}})
	if err != nil {
		t.Fatal(err)
	}
	r3.Body.Close()
	if r3.StatusCode != 303 || !strings.Contains(r3.Header.Get("Location"), "ok=") {
		t.Errorf("settings save = %d %q", r3.StatusCode, r3.Header.Get("Location"))
	}
	_, home := get(t, c, srv.URL+"/", nil)
	if !strings.Contains(home, "Judul Uji.") || !strings.Contains(home, "TOKO UJI") || !strings.Contains(home, "https://wa.me/628111222333") {
		t.Error("settings not reflected on home page")
	}
	// invalid settings → 422
	r4, err := c.PostForm(srv.URL+"/admin/pengaturan", url.Values{"_csrf": {csrf[1]}, "store_name": {"TOKO"}, "wa_number": {"abc"}, "analytics_retention_days": {"30"}})
	if err != nil {
		t.Fatal(err)
	}
	b4, _ := io.ReadAll(r4.Body)
	r4.Body.Close()
	if r4.StatusCode != 422 || !strings.Contains(string(b4), "Nomor WhatsApp harus 8–15 digit") {
		t.Errorf("invalid settings = %d", r4.StatusCode)
	}
	// logout
	r5, err := c.PostForm(srv.URL+"/admin/keluar", url.Values{"_csrf": {csrf[1]}})
	if err != nil {
		t.Fatal(err)
	}
	r5.Body.Close()
	if r5.StatusCode != 303 || !strings.HasPrefix(r5.Header.Get("Location"), "/admin/masuk") {
		t.Errorf("logout = %d %q", r5.StatusCode, r5.Header.Get("Location"))
	}
	if resp, _ = get(t, c, srv.URL+"/admin/produk", nil); resp.StatusCode != 303 {
		t.Errorf("admin after logout = %d, want 303", resp.StatusCode)
	}
	_ = base
}
