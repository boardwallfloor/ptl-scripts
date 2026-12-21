// Package track records catalog analytics events and handles outbound redirects.
package track

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"citytop/internal/domain"
	"citytop/internal/httpx"
	"citytop/internal/secure"
	"citytop/internal/store"
)

// Tracker buffers click/view events and writes them in batches so page
// responses and redirects are never blocked by analytics.
type Tracker struct {
	store   *store.Store
	log     *slog.Logger
	ch      chan store.ClickEvent
	salt    string
	mu      sync.Mutex
	seen    map[string]time.Time
	wg      sync.WaitGroup
	dropped atomic.Int64
}

// New creates a tracker with a random per-process view de-duplication salt.
func New(st *store.Store, log *slog.Logger) *Tracker {
	return &Tracker{
		store: st, log: log,
		ch:   make(chan store.ClickEvent, 2048),
		salt: secure.RandomToken(16),
		seen: map[string]time.Time{},
	}
}

// Salt returns the per-process visitor hash salt.
func (t *Tracker) Salt() string { return t.salt }

// Start launches the background flush worker; cancel ctx to drain and stop.
func (t *Tracker) Start(ctx context.Context) {
	t.wg.Add(1)
	go func() {
		defer t.wg.Done()
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		batch := make([]store.ClickEvent, 0, 128)
		flush := func() {
			if len(batch) == 0 {
				return
			}
			if err := t.store.InsertEvents(batch); err != nil {
				t.log.Error("track: flush failed", "err", err, "events", len(batch))
			}
			batch = batch[:0]
		}
		for {
			select {
			case ev := <-t.ch:
				batch = append(batch, ev)
				if len(batch) >= 100 {
					flush()
				}
			case <-ticker.C:
				flush()
				t.pruneSeen()
			case <-ctx.Done():
				for {
					select {
					case ev := <-t.ch:
						batch = append(batch, ev)
					default:
						flush()
						return
					}
				}
			}
		}
	}()
}

// Wait blocks until the worker has flushed pending events.
func (t *Tracker) Wait() { t.wg.Wait() }

// Enqueue adds an event without ever blocking the request path.
func (t *Tracker) Enqueue(ev store.ClickEvent) {
	if ev.Day == "" {
		ev.Day = store.TodayWIB()
	}
	select {
	case t.ch <- ev:
	default:
		if n := t.dropped.Add(1); n == 1 || n%100 == 0 {
			t.log.Warn("track: buffer full, event dropped", "dropped_total", n)
		}
	}
}

// AllowView de-duplicates product views per visitor hash for 24 hours.
func (t *Tracker) AllowView(hash string) bool {
	now := time.Now()
	t.mu.Lock()
	defer t.mu.Unlock()
	if last, ok := t.seen[hash]; ok && now.Sub(last) < 24*time.Hour {
		return false
	}
	t.seen[hash] = now
	return true
}

func (t *Tracker) pruneSeen() {
	cutoff := time.Now().Add(-24 * time.Hour)
	t.mu.Lock()
	defer t.mu.Unlock()
	for k, v := range t.seen {
		if v.Before(cutoff) {
			delete(t.seen, k)
		}
	}
}

// Handler serves /go/wa/{slug}, /go/shopee/{slug} and the /api/e view beacon.
type Handler struct {
	Store        *store.Store
	Tracker      *Tracker
	BaseURL      string
	TrustedProxy bool
	Log          *slog.Logger
}

func (h *Handler) settings() map[string]string {
	s, err := h.Store.Settings()
	if err != nil {
		h.Log.Error("track: settings", "err", err)
		return store.DefaultSettings
	}
	return s
}

// WA records a wa_click event and redirects to the pre-filled wa.me URL.
// The destination is always built from DB data/settings (never user input).
func (h *Handler) WA(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	slug := r.PathValue("slug")
	p, err := h.Store.ProductBySlug(slug, true)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.Error(w, "Produk tidak ditemukan.", http.StatusNotFound)
			return
		}
		http.Error(w, "Terjadi kesalahan pada server.", http.StatusInternalServerError)
		return
	}
	var variant *store.Variant
	if vid, err := strconv.ParseInt(r.URL.Query().Get("v"), 10, 64); err == nil && vid > 0 {
		for i := range p.Variants {
			if p.Variants[i].ID == vid {
				variant = &p.Variants[i]
				break
			}
		}
	}
	// Links from listing cards carry no variant id: fall back to the default (first) variant
	// so the merchant receives a complete order message.
	if variant == nil && len(p.Variants) > 0 {
		variant = &p.Variants[0]
	}
	rawSrc := strings.TrimSpace(r.URL.Query().Get("src"))
	src := domain.NormalizeSource(rawSrc)
	if rawSrc == "" {
		src = "wa" // links without explicit attribution are WhatsApp CTA clicks
	}
	settings := h.settings()
	cfg := domain.WAConfig{
		Number:   settings["wa_number"],
		Brand:    settings["store_name"],
		Greeting: settings["wa_greeting"],
		BaseURL:  h.BaseURL,
	}
	dest := domain.WAURL(cfg, p, variant, src)
	h.Tracker.Enqueue(store.ClickEvent{ProductID: p.ID, EventType: store.EventWAClick, Source: src})
	http.Redirect(w, r, dest, http.StatusFound)
}

// Shopee records a shopee_click event and redirects to the product's marketplace URL.
func (h *Handler) Shopee(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	slug := r.PathValue("slug")
	p, err := h.Store.ProductBySlug(slug, true)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.Error(w, "Produk tidak ditemukan.", http.StatusNotFound)
			return
		}
		http.Error(w, "Terjadi kesalahan pada server.", http.StatusInternalServerError)
		return
	}
	dest, ok := domain.ValidShopeeURL(p.ShopeeURL)
	if !ok || dest == "" {
		http.Redirect(w, r, "/p/"+p.Slug, http.StatusFound)
		return
	}
	src := domain.NormalizeSource(r.URL.Query().Get("src"))
	h.Tracker.Enqueue(store.ClickEvent{ProductID: p.ID, EventType: store.EventShopeeClick, Source: src})
	http.Redirect(w, r, dest, http.StatusFound)
}

// Beacon handles navigator.sendBeacon view events: POST /api/e {"s":"slug","src":"qr"}.
func (h *Handler) Beacon(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	defer r.Body.Close()
	body := http.MaxBytesReader(w, r.Body, 2048)
	var payload struct {
		S   string `json:"s"`
		Src string `json:"src"`
	}
	if err := json.NewDecoder(body).Decode(&payload); err != nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	slug := strings.TrimSpace(payload.S)
	ua := r.UserAgent()
	if slug == "" || len(slug) > 120 || ua == "" || looksLikeBot(ua) || isPrefetch(r) {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	id, published, err := h.Store.ProductIDBySlug(slug)
	if err != nil || !published || id == 0 {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	ip := httpx.ClientIP(r, h.TrustedProxy)
	hash := secure.HashVisitor(h.Tracker.Salt(), ip, ua, slug)
	if !h.Tracker.AllowView(hash) {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	h.Tracker.Enqueue(store.ClickEvent{
		ProductID: id, EventType: store.EventView,
		Source: domain.NormalizeSource(payload.Src), VisitorHash: hash,
	})
	w.WriteHeader(http.StatusNoContent)
}

func isPrefetch(r *http.Request) bool {
	return strings.Contains(strings.ToLower(r.Header.Get("Sec-Purpose")), "prefetch") ||
		strings.Contains(strings.ToLower(r.Header.Get("Purpose")), "prefetch")
}

func looksLikeBot(ua string) bool {
	u := strings.ToLower(ua)
	for _, s := range []string{"bot", "crawler", "spider", "slurp", "facebookexternalhit", "curl/", "wget", "python-requests", "go-http-client"} {
		if strings.Contains(u, s) {
			return true
		}
	}
	return false
}
