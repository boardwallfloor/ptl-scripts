// Package admin implements the authenticated back-office (/admin).
package admin

import (
	"context"
	"crypto/subtle"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"citytop/internal/httpx"
	"citytop/internal/media"
	"citytop/internal/render"
	"citytop/internal/secure"
	"citytop/internal/store"
)

const (
	sessionCookieName = "catalog_session"
	loginCSRFCookie   = "catalog_login_csrf"
	sessionTTL        = 7 * 24 * time.Hour
	loginWindow       = 15 * time.Minute
	loginMaxPerUser   = 5
	loginMaxPerIP     = 20
)

// Handler serves all /admin routes.
type Handler struct {
	Store        *store.Store
	Renderer     *render.Engine
	Media        *media.Service
	BaseURL      string
	CookieSecure bool
	TrustedProxy bool
	PageSize     int
	Log          *slog.Logger
	LoginLimiter *httpx.FailureLimiter
}

type ctxKey int

const sessionKey ctxKey = 1

func sessionFrom(r *http.Request) store.Session {
	s, _ := r.Context().Value(sessionKey).(store.Session)
	return s
}

func (h *Handler) pages() int {
	if h.PageSize <= 0 {
		return 24
	}
	return h.PageSize
}

func (h *Handler) settings() map[string]string {
	s, err := h.Store.Settings()
	if err != nil {
		h.Log.Error("admin: settings", "err", err)
		return store.DefaultSettings
	}
	return s
}

// RequireAuth enforces a valid session cookie and, for state-changing requests, a CSRF token.
func (h *Handler) RequireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Robots-Tag", "noindex, nofollow")
		c, err := r.Cookie(sessionCookieName)
		if err != nil || c.Value == "" {
			h.clearSessionCookie(w)
			http.Redirect(w, r, "/admin/masuk?next="+url.QueryEscape(r.URL.RequestURI()), http.StatusSeeOther)
			return
		}
		sess, err := h.Store.SessionByTokenHash(secure.HashToken(c.Value))
		if err != nil {
			h.clearSessionCookie(w)
			http.Redirect(w, r, "/admin/masuk?next="+url.QueryEscape(r.URL.RequestURI()), http.StatusSeeOther)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			// Bound request bodies (uploads need headroom; individual handlers add tighter limits).
			r.Body = http.MaxBytesReader(w, r.Body, 128<<20)
			token := r.Header.Get("X-CSRF-Token")
			if token == "" {
				token = r.PostFormValue("_csrf")
			}
			if subtle.ConstantTimeCompare([]byte(token), []byte(sess.CSRFToken)) != 1 {
				http.Error(w, "Sesi formulir tidak valid (CSRF). Muat ulang halaman lalu coba lagi.", http.StatusForbidden)
				return
			}
		}
		next(w, r.WithContext(context.WithValue(r.Context(), sessionKey, sess)))
	}
}

func (h *Handler) setSessionCookie(w http.ResponseWriter, token string) {
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookieName, Value: token, Path: "/", HttpOnly: true,
		Secure: h.CookieSecure, SameSite: http.SameSiteLaxMode, MaxAge: int(sessionTTL.Seconds()),
	})
}

func (h *Handler) clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookieName, Value: "", Path: "/", HttpOnly: true,
		Secure: h.CookieSecure, SameSite: http.SameSiteLaxMode, MaxAge: -1,
	})
}

func (h *Handler) render(w http.ResponseWriter, r *http.Request, status int, name string, data map[string]any) {
	b, err := h.Renderer.Bytes(name, data)
	if err != nil {
		h.Log.Error("admin: render failed", "template", name, "err", err)
		http.Error(w, "Terjadi kesalahan pada server.", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	w.WriteHeader(status)
	_, _ = w.Write(b)
}

// base builds the common template data for admin pages.
func (h *Handler) base(r *http.Request, active, title string) map[string]any {
	settings := h.settings()
	site := render.BuildSite(settings, h.BaseURL, nil, "")
	sess := sessionFrom(r)
	data := map[string]any{
		"Site": site,
		"Admin": map[string]any{
			"Active": active, "Email": sess.Email, "CSRF": sess.CSRFToken, "Title": title,
		},
		"Notice": r.URL.Query().Get("ok"),
		"Error":  r.URL.Query().Get("err"),
	}
	// Keep a one-shot flash visible only on the first render (query params are re-shown on reload otherwise).
	return data
}

func appendQuery(path string, q url.Values) string {
	enc := q.Encode()
	if enc == "" {
		return path
	}
	// Keep any #fragment at the very end (query string must come before it).
	frag := ""
	if i := strings.IndexByte(path, '#'); i >= 0 {
		frag = path[i:]
		path = path[:i]
	}
	sep := "?"
	if strings.Contains(path, "?") {
		sep = "&"
	}
	return path + sep + enc + frag
}

func (h *Handler) redirectMsg(w http.ResponseWriter, r *http.Request, path, okMsg, errMsg string) {
	q := url.Values{}
	if okMsg != "" {
		q.Set("ok", okMsg)
	}
	if errMsg != "" {
		q.Set("err", errMsg)
	}
	http.Redirect(w, r, appendQuery(path, q), http.StatusSeeOther)
}

// ───────────────────────────── auth ─────────────────────────────

// LoginPage renders the login form (GET /admin/masuk) and issues a double-submit CSRF cookie.
func (h *Handler) LoginPage(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookieName); err == nil && c.Value != "" {
		if _, err := h.Store.SessionByTokenHash(secure.HashToken(c.Value)); err == nil {
			http.Redirect(w, r, "/admin", http.StatusSeeOther)
			return
		}
	}
	token := ""
	if c, err := r.Cookie(loginCSRFCookie); err == nil && len(c.Value) >= 20 {
		token = c.Value
	}
	if token == "" {
		token = secure.RandomToken(24)
		http.SetCookie(w, &http.Cookie{Name: loginCSRFCookie, Value: token, Path: "/admin/masuk", HttpOnly: true, Secure: h.CookieSecure, SameSite: http.SameSiteLaxMode, MaxAge: 1800})
	}
	h.render(w, r, http.StatusOK, "admin_login_page", map[string]any{
		"Site": render.BuildSite(h.settings(), h.BaseURL, nil, ""),
		"CSRF": token, "Next": httpx.SafeNext(r.URL.Query().Get("next")),
		"Error": "", "Email": "",
	})
}

// Login handles POST /admin/masuk.
func (h *Handler) Login(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Permintaan tidak valid.", http.StatusBadRequest)
		return
	}
	renderErr := func(status int, msg, email string) {
		c, _ := r.Cookie(loginCSRFCookie)
		if c == nil || c.Value == "" {
			http.Redirect(w, r, "/admin/masuk", http.StatusSeeOther)
			return
		}
		h.render(w, r, status, "admin_login_page", map[string]any{
			"Site": render.BuildSite(h.settings(), h.BaseURL, nil, ""),
			"CSRF": c.Value, "Next": httpx.SafeNext(r.FormValue("next")),
			"Error": msg, "Email": email,
		})
	}
	c, err := r.Cookie(loginCSRFCookie)
	if err != nil || c.Value == "" || subtle.ConstantTimeCompare([]byte(c.Value), []byte(r.FormValue("_csrf"))) != 1 {
		renderErr(http.StatusForbidden, "Sesi formulir kedaluwarsa. Muat ulang halaman lalu coba lagi.", "")
		return
	}
	email := strings.ToLower(strings.TrimSpace(r.FormValue("email")))
	password := r.FormValue("password")
	ip := httpx.ClientIP(r, h.TrustedProxy)
	keyUser := ip + "|" + email
	keyIP := "ip|" + ip
	target := httpx.SafeNext(r.FormValue("next"))
	if email == "" || password == "" {
		renderErr(http.StatusBadRequest, "Email dan kata sandi wajib diisi.", email)
		return
	}
	if !h.LoginLimiter.Allowed(keyUser, loginMaxPerUser, loginWindow) || !h.LoginLimiter.Allowed(keyIP, loginMaxPerIP, loginWindow) {
		renderErr(http.StatusTooManyRequests, "Terlalu banyak percobaan login. Silakan coba lagi dalam 15 menit.", email)
		return
	}
	admin, err := h.Store.AdminByEmail(email)
	if err != nil {
		if !errors.Is(err, store.ErrNotFound) {
			h.Log.Error("admin: lookup admin", "err", err)
		}
		secure.BurnTime(password)
		h.LoginLimiter.Fail(keyUser, loginWindow)
		h.LoginLimiter.Fail(keyIP, loginWindow)
		renderErr(http.StatusUnauthorized, "Email atau kata sandi salah.", email)
		return
	}
	if !secure.VerifyPassword(admin.PasswordHash, password) {
		h.LoginLimiter.Fail(keyUser, loginWindow)
		h.LoginLimiter.Fail(keyIP, loginWindow)
		renderErr(http.StatusUnauthorized, "Email atau kata sandi salah.", email)
		return
	}
	h.LoginLimiter.Reset(keyUser)
	token := secure.RandomToken(32)
	csrf := secure.RandomToken(24)
	if err := h.Store.CreateSession(secure.HashToken(token), admin.ID, csrf, sessionTTL); err != nil {
		h.Log.Error("admin: create session", "err", err)
		http.Error(w, "Terjadi kesalahan pada server.", http.StatusInternalServerError)
		return
	}
	_ = h.Store.DeleteExpiredSessions()
	h.setSessionCookie(w, token)
	http.SetCookie(w, &http.Cookie{Name: loginCSRFCookie, Value: "", Path: "/admin/masuk", MaxAge: -1, HttpOnly: true, Secure: h.CookieSecure, SameSite: http.SameSiteLaxMode})
	http.Redirect(w, r, target, http.StatusSeeOther)
}

// Logout handles POST /admin/keluar (RequireAuth + CSRF protected).
func (h *Handler) Logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookieName); err == nil && c.Value != "" {
		_ = h.Store.DeleteSession(secure.HashToken(c.Value))
	}
	h.clearSessionCookie(w)
	http.Redirect(w, r, "/admin/masuk?ok="+url.QueryEscape("Anda telah keluar."), http.StatusSeeOther)
}

// ───────────────────────────── dashboard ─────────────────────────────

// Dashboard renders GET /admin.
func (h *Handler) Dashboard(w http.ResponseWriter, r *http.Request) {
	published, draft, out, err := h.Store.AdminCounts()
	if err != nil {
		h.adminError(w, err)
		return
	}
	startDay := store.RangeStartDay("7", time.Now())
	totals, topRows, err := h.Store.Analytics(startDay)
	if err != nil {
		h.adminError(w, err)
		return
	}
	if len(topRows) > 5 {
		topRows = topRows[:5]
	}
	settings := h.settings()
	recent, _, _ := h.Store.ListProducts(store.ListFilter{PageSize: 5, Sort: "newest"})
	outList, _, _ := h.Store.ListProducts(store.ListFilter{Status: "out", PageSize: 6})
	cats, _ := h.Store.ListCategories(false)
	featuredCount := 0
	for _, p := range recent {
		if p.IsFeatured {
			featuredCount++
		}
	}
	data := h.base(r, "dashboard", "Dashboard")
	data["Published"], data["Draft"], data["OutCount"], data["CategoryCount"] = published, draft, out, len(cats)
	data["Totals"] = totals
	data["TopRows"] = topRows
	data["Recent"] = adminProductRows(recent, settings, h.BaseURL)
	data["OutList"] = adminProductRows(outList, settings, h.BaseURL)
	data["QRHomePNG"] = "/admin/qr/home.png"
	data["QRHomeSVG"] = "/admin/qr/home.svg"
	data["CaptionURL"] = h.BaseURL + "/?src=wa"
	data["StoreURL"] = h.BaseURL + "/"
	h.render(w, r, http.StatusOK, "admin_dashboard_page", data)
}

// notFound writes an Indonesian 404 response for admin routes (dev-facing logs stay English).
func (h *Handler) notFound(w http.ResponseWriter, r *http.Request) {
	http.Error(w, "Data tidak ditemukan.", http.StatusNotFound)
}

func (h *Handler) adminError(w http.ResponseWriter, err error) {
	h.Log.Error("admin: internal error", "err", err)
	http.Error(w, "Terjadi kesalahan pada server.", http.StatusInternalServerError)
}
