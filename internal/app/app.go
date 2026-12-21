// Package app wires handlers, middleware and background jobs into one HTTP server.
package app

import (
	"context"
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"citytop"
	"citytop/internal/admin"
	"citytop/internal/catalog"
	"citytop/internal/config"
	"citytop/internal/httpx"
	"citytop/internal/media"
	"citytop/internal/render"
	"citytop/internal/store"
	"citytop/internal/track"
)

// App owns the server dependencies.
type App struct {
	Cfg      config.Config
	Store    *store.Store
	Log      *slog.Logger
	Renderer *render.Engine
	Media    *media.Service
	Tracker  *track.Tracker
	Catalog  *catalog.Handler
	Admin    *admin.Handler
	Track    *track.Handler
	limiter  *httpx.Limiter
	mux      *http.ServeMux
	handler  http.Handler
	bgCancel context.CancelFunc
}

// New builds the application from an opened + migrated store.
func New(cfg config.Config, st *store.Store, log *slog.Logger) (*App, error) {
	if err := os.MkdirAll(cfg.MediaDir, 0o750); err != nil {
		return nil, err
	}
	renderer, err := render.New(citytop.Assets)
	if err != nil {
		return nil, err
	}
	a := &App{
		Cfg: cfg, Store: st, Log: log, Renderer: renderer,
		Media:   media.New(cfg.MediaDir, cfg.MaxUploadBytes),
		Tracker: track.New(st, log),
		limiter: httpx.NewLimiter(),
	}
	bgCtx, bgCancel := context.WithCancel(context.Background())
	a.bgCancel = bgCancel
	a.Tracker.Start(bgCtx)
	a.Catalog = &catalog.Handler{
		Store: st, Renderer: renderer, BaseURL: cfg.BaseURL,
		PageSize: cfg.PageSize, TrustedProxy: cfg.TrustedProxy, Log: log,
	}
	a.Track = &track.Handler{Store: st, Tracker: a.Tracker, BaseURL: cfg.BaseURL, TrustedProxy: cfg.TrustedProxy, Log: log}
	a.Admin = &admin.Handler{
		Store: st, Renderer: renderer, Media: a.Media, BaseURL: cfg.BaseURL,
		CookieSecure: cfg.CookieSecure, TrustedProxy: cfg.TrustedProxy, PageSize: cfg.PageSize,
		Log: log, LoginLimiter: httpx.NewFailureLimiter(),
	}
	a.routes(http.NewServeMux())
	var h http.Handler = a.mux
	h = httpx.Recoverer(log, h)
	h = httpx.Logger(log, h)
	h = httpx.SecurityHeaders(h)
	a.handler = h
	return a, nil
}

// Handler returns the root HTTP handler.
func (a *App) Handler() http.Handler { return a.handler }

// Close stops the background tracker and flushes pending analytics events.
func (a *App) Close() {
	if a.bgCancel != nil {
		a.bgCancel()
	}
	a.Tracker.Wait()
}

// limited applies a per-IP fixed-window rate limit to a handler.
func (a *App) limited(key string, limit int, window time.Duration, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ip := httpx.ClientIP(r, a.Cfg.TrustedProxy)
		if !a.limiter.Allow(key+"|"+ip, limit, window) {
			w.Header().Set("Cache-Control", "no-store")
			http.Error(w, "Terlalu banyak permintaan. Silakan coba lagi sebentar lagi.", http.StatusTooManyRequests)
			return
		}
		next(w, r)
	}
}

func (a *App) routes(m *http.ServeMux) {
	a.mux = m
	ad := a.Admin
	// Public catalog
	m.HandleFunc("GET /{$}", a.Catalog.Home)
	m.HandleFunc("GET /produk", a.Catalog.AllProducts)
	m.HandleFunc("GET /c/{slug}", a.Catalog.Category)
	m.HandleFunc("GET /p/{slug}", a.Catalog.Product)
	m.HandleFunc("GET /sitemap.xml", a.Catalog.Sitemap)
	m.HandleFunc("GET /robots.txt", a.Catalog.Robots)
	m.HandleFunc("GET /healthz", a.Catalog.Healthz)

	// Tracked outbound redirects + view beacon (rate limited per IP, never cached)
	m.HandleFunc("GET /go/wa/{slug}", a.limited("wa", 60, time.Minute, a.Track.WA))
	m.HandleFunc("GET /go/shopee/{slug}", a.limited("shopee", 60, time.Minute, a.Track.Shopee))
	m.HandleFunc("POST /api/e", a.limited("beacon", 120, time.Minute, a.Track.Beacon))

	// Static + media
	m.HandleFunc("GET /static/{path...}", a.serveStatic)
	m.HandleFunc("GET /media/{path...}", a.serveMedia)
	m.HandleFunc("GET /favicon.ico", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/static/img/favicon.svg", http.StatusMovedPermanently)
	})

	// Admin auth
	m.HandleFunc("GET /admin/masuk", ad.LoginPage)
	m.HandleFunc("POST /admin/masuk", ad.Login)
	m.HandleFunc("POST /admin/keluar", ad.RequireAuth(ad.Logout))

	// Admin (session + CSRF protected)
	m.HandleFunc("GET /admin/{$}", ad.RequireAuth(ad.Dashboard))
	m.HandleFunc("GET /admin/produk", ad.RequireAuth(ad.ProductsList))
	m.HandleFunc("GET /admin/produk/baru", ad.RequireAuth(ad.ProductNewPage))
	m.HandleFunc("POST /admin/produk/baru", ad.RequireAuth(ad.ProductCreate))
	m.HandleFunc("GET /admin/produk/{id}", ad.RequireAuth(ad.ProductEditPage))
	m.HandleFunc("POST /admin/produk/{id}", ad.RequireAuth(ad.ProductUpdate))
	m.HandleFunc("POST /admin/produk/{id}/toggle", ad.RequireAuth(ad.ProductToggle))
	m.HandleFunc("POST /admin/produk/{id}/duplikat", ad.RequireAuth(ad.ProductDuplicate))
	m.HandleFunc("POST /admin/produk/{id}/hapus", ad.RequireAuth(ad.ProductDelete))
	m.HandleFunc("POST /admin/produk/{id}/gambar", ad.RequireAuth(ad.ImageUpload))
	m.HandleFunc("POST /admin/produk/{id}/gambar/{imageID}/utama", ad.RequireAuth(ad.ImagePrimary))
	m.HandleFunc("POST /admin/produk/{id}/gambar/{imageID}/urut", ad.RequireAuth(ad.ImageMove))
	m.HandleFunc("POST /admin/produk/{id}/gambar/{imageID}/hapus", ad.RequireAuth(ad.ImageDelete))
	m.HandleFunc("POST /admin/produk/{id}/gambar/{imageID}/alt", ad.RequireAuth(ad.ImageAlt))
	m.HandleFunc("GET /admin/kategori", ad.RequireAuth(ad.CategoriesPage))
	m.HandleFunc("POST /admin/kategori/baru", ad.RequireAuth(ad.CategoryCreate))
	m.HandleFunc("POST /admin/kategori/{id}", ad.RequireAuth(ad.CategoryUpdate))
	m.HandleFunc("POST /admin/kategori/{id}/urut", ad.RequireAuth(ad.CategoryMove))
	m.HandleFunc("POST /admin/kategori/{id}/hapus", ad.RequireAuth(ad.CategoryDelete))
	m.HandleFunc("GET /admin/pengaturan", ad.RequireAuth(ad.SettingsPage))
	m.HandleFunc("POST /admin/pengaturan", ad.RequireAuth(ad.SettingsSave))
	m.HandleFunc("GET /admin/impor-ekspor", ad.RequireAuth(ad.ImportPage))
	m.HandleFunc("GET /admin/ekspor.csv", ad.RequireAuth(ad.ExportCSV))
	m.HandleFunc("GET /admin/ekspor.xlsx", ad.RequireAuth(ad.ExportXLSX))
	m.HandleFunc("POST /admin/impor", ad.RequireAuth(ad.ImportUpload))
	m.HandleFunc("POST /admin/impor/terapkan", ad.RequireAuth(ad.ImportApply))
	m.HandleFunc("GET /admin/analitik", ad.RequireAuth(ad.AnalyticsPage))
	m.HandleFunc("GET /admin/analitik.csv", ad.RequireAuth(ad.AnalyticsCSV))
	m.HandleFunc("GET /admin/qr/{name}", ad.RequireAuth(ad.QR))

	// Fallback: custom 404 for GET/HEAD, 405 otherwise.
	m.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "Metode tidak diizinkan.", http.StatusMethodNotAllowed)
			return
		}
		a.Catalog.NotFound(w, r)
	})
}

var mimeByExt = map[string]string{
	".css":   "text/css; charset=utf-8",
	".js":    "text/javascript; charset=utf-8",
	".svg":   "image/svg+xml",
	".woff2": "font/woff2",
	".jpg":   "image/jpeg",
	".jpeg":  "image/jpeg",
	".png":   "image/png",
	".webp":  "image/webp",
	".ico":   "image/x-icon",
	".txt":   "text/plain; charset=utf-8",
}

func contentTypeFor(p string) string {
	ext := strings.ToLower(filepath.Ext(p))
	if ct, ok := mimeByExt[ext]; ok {
		return ct
	}
	if ct := mime.TypeByExtension(ext); ct != "" {
		return ct
	}
	return "application/octet-stream"
}

func (a *App) serveStatic(w http.ResponseWriter, r *http.Request) {
	p := strings.TrimPrefix(r.URL.Path, "/static/")
	if p == "" || strings.HasSuffix(p, "/") || strings.Contains(p, "..") {
		http.Error(w, "Berkas tidak ditemukan.", http.StatusNotFound)
		return
	}
	data, err := fs.ReadFile(a.Renderer.StaticFS(), p)
	if err != nil {
		http.Error(w, "Berkas tidak ditemukan.", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", contentTypeFor(p))
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	_, _ = w.Write(data)
}

func (a *App) serveMedia(w http.ResponseWriter, r *http.Request) {
	rel := r.PathValue("path")
	abs, ok := a.Media.Resolve(rel)
	if !ok {
		http.Error(w, "Berkas tidak ditemukan.", http.StatusNotFound)
		return
	}
	f, err := os.Open(abs)
	if err != nil {
		http.Error(w, "Berkas tidak ditemukan.", http.StatusNotFound)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.IsDir() {
		http.Error(w, "Berkas tidak ditemukan.", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", contentTypeFor(abs))
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	http.ServeContent(w, r, abs, st.ModTime(), f)
}

// StartMaintenance runs periodic cleanup: expired sessions and raw analytics pruning.
func (a *App) StartMaintenance(ctx context.Context) {
	go func() {
		// Run once shortly after boot, then hourly.
		timer := time.NewTimer(30 * time.Second)
		defer timer.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
				a.runMaintenance()
				timer.Reset(time.Hour)
			}
		}
	}()
}

func (a *App) runMaintenance() {
	if err := a.Store.DeleteExpiredSessions(); err != nil {
		a.Log.Error("maintenance: sessions", "err", err)
	}
	settings, err := a.Store.Settings()
	if err != nil {
		return
	}
	days, _ := strconv.Atoi(settings["analytics_retention_days"])
	if days < 7 {
		days = 90
	}
	cutoff := time.Now().In(store.Jakarta).AddDate(0, 0, -days).Format("2006-01-02")
	if n, err := a.Store.PruneEvents(cutoff); err != nil {
		a.Log.Error("maintenance: prune events", "err", err)
	} else if n > 0 {
		a.Log.Info("maintenance: pruned raw analytics events", "rows", n, "before", cutoff)
	}
}
