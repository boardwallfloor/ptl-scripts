// Package catalog implements the public storefront handlers.
package catalog

import (
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"html/template"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"citytop/internal/domain"
	"citytop/internal/httpx"
	"citytop/internal/media"
	"citytop/internal/render"
	"citytop/internal/secure"
	"citytop/internal/store"
)

// Handler serves all public catalog pages.
type Handler struct {
	Store        *store.Store
	Renderer     *render.Engine
	BaseURL      string
	PageSize     int
	TrustedProxy bool
	Log          *slog.Logger
}

const (
	sessionCookieName = "catalog_session"
	htmlCacheHeader   = "public, max-age=0, s-maxage=300"
)

// ───────────────────────────── shared helpers ─────────────────────────────

func (h *Handler) settings() map[string]string {
	s, err := h.Store.Settings()
	if err != nil {
		h.Log.Error("catalog: settings", "err", err)
		return store.DefaultSettings
	}
	return s
}

func (h *Handler) pages() int {
	if h.PageSize <= 0 {
		return 24
	}
	return h.PageSize
}

func (h *Handler) writeHTML(w http.ResponseWriter, r *http.Request, status int, name string, data map[string]any) {
	b, err := h.Renderer.Bytes(name, data)
	if err != nil {
		h.Log.Error("catalog: render failed", "template", name, "err", err)
		http.Error(w, "Terjadi kesalahan pada server.", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Vary", "HX-Request, HX-History-Restore-Request")
	if w.Header().Get("Cache-Control") == "" {
		w.Header().Set("Cache-Control", htmlCacheHeader)
	}
	w.WriteHeader(status)
	_, _ = w.Write(b)
}

func (h *Handler) isAdmin(r *http.Request) bool {
	c, err := r.Cookie(sessionCookieName)
	if err != nil || c.Value == "" {
		return false
	}
	_, err = h.Store.SessionByTokenHash(secure.HashToken(c.Value))
	return err == nil
}

func baseMeta(baseURL, title, desc, canonicalPath, robots, ogType, ogImage string) render.MetaVM {
	if robots == "" {
		robots = "index,follow"
	}
	if ogType == "" {
		ogType = "website"
	}
	if ogImage == "" {
		ogImage = baseURL + "/static/img/og-default.jpg"
	}
	return render.MetaVM{
		Title: title, Description: desc, Canonical: baseURL + canonicalPath,
		Robots: robots, OGType: ogType, OGImage: ogImage,
		PriceCurrency: "IDR", Locale: "id_ID",
	}
}

func paramInt(r *http.Request, key string, def int) int {
	n, err := strconv.Atoi(r.URL.Query().Get(key))
	if err != nil || n < 1 {
		return def
	}
	return n
}

// ───────────────────────────── home ─────────────────────────────

// Home renders GET /.
func (h *Handler) Home(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		h.NotFound(w, r)
		return
	}
	settings := h.settings()
	cats, err := h.Store.ListCategories(true)
	if err != nil {
		h.serverError(w, err)
		return
	}
	total, ready, err := h.Store.PublicCounts()
	if err != nil {
		h.serverError(w, err)
		return
	}
	site := render.BuildSite(settings, h.BaseURL, cats, "")
	site.CurrentPath = "/"

	featured, _, err := h.Store.ListProducts(store.ListFilter{PublishedOnly: true, FeaturedOnly: true, PageSize: 6, Sort: "newest"})
	if err != nil {
		h.serverError(w, err)
		return
	}
	if len(featured) < 6 {
		// Fill with newest published products when fewer than 6 are flagged featured.
		seen := map[int64]bool{}
		for _, p := range featured {
			seen[p.ID] = true
		}
		all, _, err := h.Store.ListProducts(store.ListFilter{PublishedOnly: true, PageSize: 12, Sort: "newest"})
		if err == nil {
			for _, p := range all {
				if len(featured) >= 6 {
					break
				}
				if !seen[p.ID] {
					seen[p.ID] = true
					featured = append(featured, p)
				}
			}
		}
	}
	cards := render.BuildCards(featured, settings, h.BaseURL, "home")

	title := strings.TrimSpace(settings["seo_default_title"])
	if title == "" {
		title = fmt.Sprintf("%s — %s | Pesan via WhatsApp atau %s", site.StoreName, firstNonEmpty(site.Tagline, "Katalog Produk Online"), site.MarketplaceName)
	}
	desc := strings.TrimSpace(settings["seo_default_description"])
	if desc == "" {
		desc = fmt.Sprintf("Jelajahi %d produk pilihan di katalog resmi %s. Cek harga, status stok, dan varian, lalu pesan via WhatsApp atau beli di %s.", total, site.LegalName, site.MarketplaceName)
	}
	meta := baseMeta(h.BaseURL, title+"", domain.Excerpt(desc, 160), "/", "index,follow", "website", site.OGDefaultImage)
	meta.JSONLD = template.JS(render.JSONLD(map[string]any{
		"@context":   "https://schema.org",
		"@type":      "WebSite",
		"name":       site.StoreName,
		"url":        h.BaseURL + "/",
		"inLanguage": "id-ID",
		"potentialAction": map[string]any{
			"@type":       "SearchAction",
			"target":      h.BaseURL + "/produk?q={search_term_string}",
			"query-input": "required name=search_term_string",
		},
	}))

	data := map[string]any{
		"Site": site, "Meta": meta, "Page": "home",
		"Featured": cards, "Tiles": site.Categories,
		"TotalProducts": total, "ReadyCount": ready, "CategoryCount": len(cats),
		"Benefits": DefaultBenefits, "Steps": DefaultSteps, "FAQs": DefaultFAQs,
		"HeroImage": "/static/img/hero.svg",
	}
	h.writeHTML(w, r, http.StatusOK, "home_page", data)
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func (h *Handler) serverError(w http.ResponseWriter, err error) {
	h.Log.Error("catalog: internal error", "err", err)
	http.Error(w, "Terjadi kesalahan pada server.", http.StatusInternalServerError)
}

// ───────────────────────────── listing ─────────────────────────────

// SortOption is one <option> in the sort select.
type SortOption struct {
	Value    string
	Label    string
	Selected bool
}

// ChipVM is an active filter chip.
type ChipVM struct {
	Label string
	URL   string
}

// ListingVM is the catalog listing view model.
type ListingVM struct {
	Mode               string // "all" | "category"
	Heading            string
	Lead               string
	BasePath           string
	ResetURL           string
	Categories         []render.CategoryVM
	CategoryMode       bool
	Query              string
	OnlyReady          bool
	Sort               string
	SortOptions        []SortOption
	Total              int
	CountText          string
	Cards              []render.ProductCardVM
	Chips              []ChipVM
	Pagination         render.PaginationVM
	Empty              bool
	ReadyCount         int
	TotalPublished     int
	CategoryCount      int
	ActiveCategory     string
	ActiveCategoryName string
	NoIndex            bool
	ResultsURL         string
}

var sortOptions = []struct{ Value, Label string }{
	{"newest", "Terbaru"},
	{"price-asc", "Harga Terendah"},
	{"price-desc", "Harga Tertinggi"},
}

func validSort(s string) string {
	switch s {
	case "price-asc", "price-desc":
		return s
	default:
		return "newest"
	}
}

func copyQuery(v url.Values) url.Values {
	out := url.Values{}
	for k, vs := range v {
		for _, val := range vs {
			out.Add(k, val)
		}
	}
	return out
}

func urlWith(base string, v url.Values) string {
	enc := v.Encode()
	if enc == "" {
		return base
	}
	return base + "?" + enc
}

// AllProducts renders GET /produk.
func (h *Handler) AllProducts(w http.ResponseWriter, r *http.Request) {
	h.renderListing(w, r, "")
}

// Category renders GET /c/{slug}.
func (h *Handler) Category(w http.ResponseWriter, r *http.Request) {
	h.renderListing(w, r, r.PathValue("slug"))
}

func (h *Handler) renderListing(w http.ResponseWriter, r *http.Request, categorySlug string) {
	settings := h.settings()
	q := r.URL.Query()
	query := strings.TrimSpace(q.Get("q"))
	if rs := []rune(query); len(rs) > 80 {
		query = string(rs[:80])
	}
	onlyReady := q.Get("stock") == "ready"
	sortKey := validSort(q.Get("sort"))
	page := paramInt(r, "page", 1)

	cats, err := h.Store.ListCategories(true)
	if err != nil {
		h.serverError(w, err)
		return
	}
	totalPublished, readyCount, err := h.Store.PublicCounts()
	if err != nil {
		h.serverError(w, err)
		return
	}

	// Resolve category: from path (/c/{slug}) or from ?cat= slug on /produk.
	var activeCat *store.Category
	if categorySlug != "" {
		for i := range cats {
			if cats[i].Slug == categorySlug {
				c := cats[i]
				activeCat = &c
				break
			}
		}
		if activeCat == nil {
			h.NotFound(w, r)
			return
		}
	} else if cq := strings.TrimSpace(q.Get("cat")); cq != "" {
		for i := range cats {
			if cats[i].Slug == cq {
				c := cats[i]
				activeCat = &c
				break
			}
		}
	}
	categoryMode := categorySlug != ""
	basePath := "/produk"
	if categoryMode {
		basePath = "/c/" + categorySlug
	}

	filter := store.ListFilter{
		Query: query, OnlyReady: onlyReady, Sort: sortKey,
		Page: page, PageSize: h.pages(), PublishedOnly: true,
	}
	if activeCat != nil {
		filter.CategoryID = activeCat.ID
	}
	products, total, err := h.Store.ListProducts(filter)
	if err != nil {
		h.serverError(w, err)
		return
	}
	totalPages := (total + h.pages() - 1) / h.pages()
	if totalPages < 1 {
		totalPages = 1
	}
	if page > totalPages {
		page = totalPages
		filter.Page = page
		products, total, err = h.Store.ListProducts(filter)
		if err != nil {
			h.serverError(w, err)
			return
		}
	}

	// Query parameters preserved in pagination/chips (cat only in all-products mode).
	base := url.Values{}
	if query != "" {
		base.Set("q", query)
	}
	if activeCat != nil && !categoryMode {
		base.Set("cat", activeCat.Slug)
	}
	if onlyReady {
		base.Set("stock", "ready")
	}
	if sortKey != "newest" {
		base.Set("sort", sortKey)
	}

	cards := render.BuildCards(products, settings, h.BaseURL, "katalog")
	pag := render.BuildPagination(basePath, base, page, totalPages, total, h.pages())

	// Active filter chips (each removes one filter; page resets).
	var chips []ChipVM
	if query != "" {
		v := copyQuery(base)
		v.Del("q")
		chips = append(chips, ChipVM{Label: "Kata kunci: “" + query + "”", URL: urlWith(basePath, v)})
	}
	if activeCat != nil && !categoryMode {
		v := copyQuery(base)
		v.Del("cat")
		chips = append(chips, ChipVM{Label: "Kategori: " + activeCat.Name, URL: urlWith(basePath, v)})
	}
	if onlyReady {
		v := copyQuery(base)
		v.Del("stock")
		chips = append(chips, ChipVM{Label: "Hanya Ready Stock", URL: urlWith(basePath, v)})
	}
	resetURL := basePath
	if len(chips) > 1 {
		chips = append(chips, ChipVM{Label: "Hapus semua", URL: resetURL})
	}

	// Category navigation in filter rail (links in category mode, radio inputs in all mode).
	catVMs := make([]render.CategoryVM, 0, len(cats))
	for _, c := range cats {
		vm := render.CategoryVM{
			ID: c.ID, Name: c.Name, Slug: c.Slug, Icon: c.Icon, Blurb: c.Blurb,
			ProductCount: c.ProductCount, URL: "/c/" + c.Slug,
			Active: activeCat != nil && activeCat.ID == c.ID,
		}
		if categoryMode {
			// Preserve q/stock/sort when switching category via link.
			linkQ := url.Values{}
			if query != "" {
				linkQ.Set("q", query)
			}
			if onlyReady {
				linkQ.Set("stock", "ready")
			}
			if sortKey != "newest" {
				linkQ.Set("sort", sortKey)
			}
			vm.URL = urlWith("/c/"+c.Slug, linkQ)
		}
		catVMs = append(catVMs, vm)
	}

	heading := "Semua Produk"
	lead := fmt.Sprintf("Temukan produk yang Anda butuhkan dari %d item dalam %d kategori. Gunakan filter kategori, pencarian nama atau SKU, dan tombol Hanya Ready Stock untuk melihat produk yang langsung tersedia.", totalPublished, len(cats))
	canonicalPath := "/produk"
	title := fmt.Sprintf("Semua Produk — %s | Katalog Online", firstNonEmpty(settings["store_name"], domain.BrandPlaceholder))
	desc := fmt.Sprintf("Cari produk berdasarkan kategori, nama, atau SKU. Filter hanya Ready Stock dan urutkan berdasarkan harga terbaru di katalog %s.", firstNonEmpty(settings["store_name"], domain.BrandPlaceholder))
	if activeCat != nil {
		heading = activeCat.Name
		if strings.TrimSpace(activeCat.Blurb) != "" {
			lead = activeCat.Blurb
		} else {
			lead = fmt.Sprintf("Lihat semua produk dalam kategori %s di katalog %s.", activeCat.Name, firstNonEmpty(settings["store_name"], domain.BrandPlaceholder))
		}
		canonicalPath = "/c/" + activeCat.Slug
		title = fmt.Sprintf("%s — %s | Katalog Online", activeCat.Name, firstNonEmpty(settings["store_name"], domain.BrandPlaceholder))
		if strings.TrimSpace(activeCat.Blurb) != "" {
			desc = activeCat.Blurb
		}
	}

	countText := "Tidak ada produk yang cocok"
	if total > 0 {
		countText = fmt.Sprintf("Menampilkan %d–%d dari %d produk", pag.From, pag.To, total)
	}

	robots := "index,follow"
	noIndex := query != ""
	if noIndex {
		robots = "noindex,follow"
	}

	site := render.BuildSite(settings, h.BaseURL, cats, "")
	if activeCat != nil {
		site.ActiveCategory = activeCat.Slug
	}
	site.CurrentPath = basePath
	meta := baseMeta(h.BaseURL, title, domain.Excerpt(desc, 160), canonicalPath, robots, "website", site.OGDefaultImage)
	if noIndex {
		meta.Canonical = h.BaseURL + canonicalPath
	}
	meta.JSONLD = template.JS(render.JSONLD(map[string]any{
		"@context": "https://schema.org", "@type": "CollectionPage", "name": heading,
		"url":      h.BaseURL + canonicalPath,
		"isPartOf": map[string]any{"@type": "WebSite", "name": site.StoreName, "url": h.BaseURL + "/"},
	}))

	sorts := make([]SortOption, 0, len(sortOptions))
	for _, s := range sortOptions {
		sorts = append(sorts, SortOption{Value: s.Value, Label: s.Label, Selected: s.Value == sortKey})
	}

	listing := ListingVM{
		Mode:    map[bool]string{true: "category", false: "all"}[categoryMode],
		Heading: heading, Lead: lead, BasePath: basePath, ResetURL: resetURL,
		Categories: catVMs, CategoryMode: categoryMode,
		Query: query, OnlyReady: onlyReady, Sort: sortKey, SortOptions: sorts,
		Total: total, CountText: countText, Cards: cards, Chips: chips, Pagination: pag,
		Empty: total == 0, ReadyCount: readyCount, TotalPublished: totalPublished,
		CategoryCount: len(cats), NoIndex: noIndex, ResultsURL: basePath,
	}
	if activeCat != nil {
		listing.ActiveCategory = activeCat.Slug
		listing.ActiveCategoryName = activeCat.Name
	}
	data := map[string]any{
		"Site": site, "Meta": meta, "Page": "catalog", "Listing": listing,
		"Crumbs": []render.Crumb{{Label: "Beranda", URL: "/"}, {Label: "Semua Produk", URL: "/produk"}},
	}
	if categoryMode {
		crumbs := []render.Crumb{{Label: "Beranda", URL: "/"}, {Label: "Semua Produk", URL: "/produk"}, {Label: activeCat.Name}}
		data["Crumbs"] = crumbs
	} else if activeCat != nil {
		// /produk?cat=slug keeps canonical/heading as the category; breadcrumb reflects it.
		data["Crumbs"] = []render.Crumb{{Label: "Beranda", URL: "/"}, {Label: "Semua Produk", URL: "/produk"}, {Label: activeCat.Name, URL: "/c/" + activeCat.Slug}}
	}
	// htmx partial swap: only the results region is returned.
	if httpx.IsHTMX(r) && r.Header.Get("HX-History-Restore-Request") != "true" {
		w.Header().Set("Cache-Control", "no-store")
		h.writeHTML(w, r, http.StatusOK, "catalog_results", data)
		return
	}
	h.writeHTML(w, r, http.StatusOK, "catalog_page", data)
}

// ───────────────────────────── product detail ─────────────────────────────

// GalleryImageVM is one product image in the PDP gallery.
type GalleryImageVM struct {
	Src     string
	Thumb   string
	Srcset  string
	Alt     string
	Width   int
	Height  int
	Primary bool
}

// VariantVM is a variant pill.
type VariantVM struct {
	ID          int64
	Label       string
	SKU         string
	Stock       string
	StockLabel  string
	Price       int64
	PriceText   string
	HasOverride bool
	Selected    bool
}

// PDPSpec is a spec-table row.
type PDPSpec struct {
	Label string
	Value string
	ID    string // optional element id for JS-updated cells
}

// ProductPageVM is the product detail view model.
type ProductPageVM struct {
	ID              int64
	Name            string
	Slug            string
	SKU             string
	Summary         string
	Paragraphs      []string
	CategoryName    string
	CategorySlug    string
	CategoryURL     string
	Stock           string
	StockLabel      string
	StockClass      string
	PriceNow        int64
	PriceNowText    string
	CompareAt       int64
	CompareAtText   string
	SaveText        string
	DiscountPct     int
	HasPromo        bool
	HasShopee       bool
	ShopeeURL       string
	MarketplaceName string
	Gallery         []GalleryImageVM
	Variants        []VariantVM
	HasVariants     bool
	SelectedLabel   string
	SelectedSKU     string
	WAHref          string
	WAButtonLabel   string
	Hint            string
	ShopeeHref      string
	KeySpecs        []PDPSpec
	Specs           []PDPSpec
	ShareWAURL      string
	CopyURL         string
	OGImage         string
	PDPJSON         template.JS
	UpdatedText     string
	IsPreview       bool
	AttrSrc         string
}

var blankLineRe = regexp.MustCompile(`\n\s*\n`)

func paragraphs(text string) []string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	parts := blankLineRe.Split(strings.TrimSpace(text), -1)
	var out []string
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func hintFor(stock string) string {
	switch stock {
	case store.StockReady:
		return "Biasanya dikirim dalam 1–2 hari kerja setelah pembayaran dikonfirmasi."
	case store.StockPreorder:
		return "Estimasi pre-order 7–14 hari kerja setelah pembayaran dikonfirmasi."
	default:
		return "Stok sedang habis. Hubungi kami via WhatsApp untuk informasi restock."
	}
}

func waLabelFor(stock string) string {
	if stock == store.StockOut {
		return "Tanya Ketersediaan via WhatsApp"
	}
	return "Pesan via WhatsApp"
}

func formatDateID(s string) string {
	t, err := time.Parse("2006-01-02 15:04:05", s)
	if err != nil {
		return s
	}
	bulan := []string{"Jan", "Feb", "Mar", "Apr", "Mei", "Jun", "Jul", "Agu", "Sep", "Okt", "Nov", "Des"}
	return fmt.Sprintf("%d %s %d", t.Day(), bulan[int(t.Month())-1], t.Year())
}

type pdpVariantJSON struct {
	ID    int64  `json:"id"`
	Label string `json:"label"`
	SKU   string `json:"sku"`
	Price *int64 `json:"price"`
	Stock string `json:"stock"`
}

// Product renders GET /p/{slug}.
func (h *Handler) Product(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	settings := h.settings()
	preview := false
	p, err := h.Store.ProductBySlug(slug, true)
	if errors.Is(err, store.ErrNotFound) {
		if newSlug, ok, _ := h.Store.ProductSlugRedirect(slug); ok {
			target := "/p/" + newSlug
			if r.URL.RawQuery != "" {
				target += "?" + r.URL.RawQuery
			}
			http.Redirect(w, r, target, http.StatusMovedPermanently)
			return
		}
		if r.URL.Query().Get("preview") == "1" && h.isAdmin(r) {
			if pp, e2 := h.Store.ProductBySlug(slug, false); e2 == nil {
				p, err, preview = pp, nil, true
			}
		}
	}
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			h.NotFound(w, r)
			return
		}
		h.serverError(w, err)
		return
	}

	cfg := render.WAConfig(settings, h.BaseURL)
	rawSrc := strings.TrimSpace(r.URL.Query().Get("src"))
	attrSrc := ""
	if rawSrc != "" {
		attrSrc = domain.NormalizeSource(rawSrc)
	}
	waSrc := attrSrc
	if waSrc == "" {
		waSrc = "wa"
	}
	shopeeSrc := attrSrc
	if shopeeSrc == "" {
		shopeeSrc = "shopee"
	}

	var defVariant *store.Variant
	if len(p.Variants) > 0 {
		defVariant = &p.Variants[0]
	}
	defStock := p.EffectiveStockFor(defVariant)
	now, was, pct := p.PriceFor(defVariant)
	defSKU := p.SKU
	if defVariant != nil {
		defSKU = defVariant.SKU
	}

	// Gallery
	var gallery []GalleryImageVM
	if len(p.Images) == 0 {
		gallery = append(gallery, GalleryImageVM{Src: "/static/img/placeholder.svg", Thumb: "/static/img/placeholder.svg", Alt: p.Name, Width: 800, Height: 600, Primary: true})
	} else {
		for i, im := range p.Images {
			alt := im.AltText
			if alt == "" {
				alt = p.Name
			}
			u1200 := media.URL(im.FilePath, "1200")
			u400 := media.URL(im.FilePath, "400")
			gallery = append(gallery, GalleryImageVM{
				Src: u1200, Thumb: u400, Srcset: u400 + " 400w, " + u1200 + " 1200w",
				Alt: alt, Width: im.Width, Height: im.Height, Primary: im.IsPrimary || i == 0,
			})
		}
	}

	// Variants
	var variants []VariantVM
	for i, v := range p.Variants {
		vNow, _, _ := p.PriceFor(&v)
		variants = append(variants, VariantVM{
			ID: v.ID, Label: v.Label, SKU: v.SKU, Stock: v.StockStatus,
			StockLabel: domain.StockLabel(v.StockStatus),
			Price:      vNow, PriceText: domain.FormatIDR(vNow),
			HasOverride: v.PriceOverrideIDR != nil, Selected: i == 0,
		})
	}
	selectedLabel, selectedSKU := "", p.SKU
	if defVariant != nil {
		selectedLabel, selectedSKU = defVariant.Label, defVariant.SKU
	}

	// Gallery JSON for JS
	galleryJSON := make([]map[string]any, 0, len(gallery))
	for _, g := range gallery {
		galleryJSON = append(galleryJSON, map[string]any{"src": g.Src, "alt": g.Alt})
	}
	variantJSON := make([]pdpVariantJSON, 0, len(p.Variants))
	for _, v := range p.Variants {
		variantJSON = append(variantJSON, pdpVariantJSON{ID: v.ID, Label: v.Label, SKU: v.SKU, Price: v.PriceOverrideIDR, Stock: v.StockStatus})
	}
	var defVariantID int64
	if defVariant != nil {
		defVariantID = defVariant.ID
	}
	pdpData := map[string]any{
		"slug": p.Slug, "name": p.Name, "sku": p.SKU,
		"price": p.PriceIDR, "promo": p.PromoPriceIDR, "stock": p.StockStatus,
		"variants": variantJSON, "defaultVariant": defVariantID,
		"waBase": "/go/wa/" + p.Slug, "waSrc": waSrc,
		"images": galleryJSON,
		"hints": map[string]string{
			store.StockReady: hintFor(store.StockReady), store.StockPreorder: hintFor(store.StockPreorder), store.StockOut: hintFor(store.StockOut),
		},
		"waLabels": map[string]string{
			store.StockReady: waLabelFor(store.StockReady), store.StockPreorder: waLabelFor(store.StockPreorder), store.StockOut: waLabelFor(store.StockOut),
		},
	}
	pdpJSONBytes, _ := json.Marshal(pdpData)

	waHref := "/go/wa/" + p.Slug + "?src=" + url.QueryEscape(waSrc)
	if defVariant != nil {
		waHref += "&v=" + strconv.FormatInt(defVariant.ID, 10)
	}
	hasShopee := p.ShopeeURL != ""
	shopeeHref := ""
	if hasShopee {
		shopeeHref = "/go/shopee/" + p.Slug + "?src=" + url.QueryEscape(shopeeSrc)
	}

	// Specs
	keySpecs := []PDPSpec{
		{Label: "SKU", Value: defSKU, ID: "spec-sku"},
		{Label: "Kategori", Value: p.CategoryName},
		{Label: "Ketersediaan", Value: domain.StockLabel(defStock), ID: "spec-stock"},
	}
	specs := []PDPSpec{
		{Label: "SKU Produk", Value: p.SKU},
		{Label: "Kategori", Value: p.CategoryName},
		{Label: "Harga", Value: domain.FormatIDR(p.PriceIDR)},
	}
	if p.PromoPriceIDR != nil {
		specs = append(specs, PDPSpec{Label: "Harga Promo", Value: domain.FormatIDR(*p.PromoPriceIDR)})
	}
	specs = append(specs, PDPSpec{Label: "Ketersediaan", Value: domain.StockLabel(defStock)})
	if len(p.Variants) > 0 {
		var parts []string
		for _, v := range p.Variants {
			line := fmt.Sprintf("%s — %s (%s)", v.Label, v.SKU, domain.StockLabel(v.StockStatus))
			if v.PriceOverrideIDR != nil {
				line += " · " + domain.FormatIDR(*v.PriceOverrideIDR)
			}
			parts = append(parts, line)
		}
		specs = append(specs, PDPSpec{Label: "Varian", Value: strings.Join(parts, "\n")})
	} else {
		specs = append(specs, PDPSpec{Label: "Varian", Value: "Tidak ada varian"})
	}
	specs = append(specs, PDPSpec{Label: "Terakhir Diperbarui", Value: formatDateID(p.UpdatedAt)})

	// Related products
	related, err := h.Store.ListRelated(p, 4)
	if err != nil {
		h.Log.Error("catalog: related", "err", err)
	}
	relatedCards := render.BuildCards(related, settings, h.BaseURL, "related")

	// Meta / SEO
	cats, _ := h.Store.ListCategories(true)
	site := render.BuildSite(settings, h.BaseURL, cats, p.CategorySlug)
	site.CurrentPath = "/p/" + p.Slug
	site.Preview = preview
	title := strings.TrimSpace(p.SEOTitle)
	if title == "" {
		title = fmt.Sprintf("%s — %s | %s", p.Name, p.CategoryName, site.StoreName)
	}
	descSrc := strings.TrimSpace(p.SEODescription)
	if descSrc == "" {
		descSrc = p.Summary
	}
	if descSrc == "" {
		descSrc = p.Description
	}
	ogImage := site.OGDefaultImage
	if im := p.PrimaryImage(); im != nil {
		ogImage = h.BaseURL + media.URL(im.FilePath, "og")
	}
	robots := "index,follow"
	if preview {
		robots = "noindex,nofollow"
	}
	meta := baseMeta(h.BaseURL, title, domain.Excerpt(descSrc, 160), "/p/"+p.Slug, robots, "product", ogImage)
	meta.PriceAmount = now
	meta.HasPrice = true
	meta.PriceCurrency = "IDR"
	meta.Availability = map[string]string{store.StockReady: "in stock", store.StockPreorder: "preorder", store.StockOut: "out of stock"}[defStock]
	meta.OGImageAlt = p.Name
	imagesAbs := make([]string, 0, len(gallery))
	for _, g := range gallery {
		imagesAbs = append(imagesAbs, h.BaseURL+g.Src)
	}
	if len(imagesAbs) == 0 {
		imagesAbs = append(imagesAbs, site.OGDefaultImage)
	}
	ldDesc := p.Summary
	if ldDesc == "" {
		ldDesc = domain.Excerpt(p.Description, 300)
	}
	meta.JSONLD = template.JS(render.JSONLD(map[string]any{
		"@context":    "https://schema.org",
		"@type":       "Product",
		"name":        p.Name,
		"image":       imagesAbs,
		"description": ldDesc,
		"sku":         p.SKU,
		"category":    p.CategoryName,
		"brand":       map[string]any{"@type": "Brand", "name": site.StoreName},
		"offers": map[string]any{
			"@type":         "Offer",
			"url":           h.BaseURL + "/p/" + p.Slug,
			"priceCurrency": "IDR",
			"price":         strconv.FormatInt(now, 10),
			"availability":  domain.AvailabilitySchema(defStock),
			"itemCondition": "https://schema.org/NewCondition",
			"seller":        map[string]any{"@type": "Organization", "name": site.LegalName},
		},
	}))

	shareText := fmt.Sprintf("Lihat produk ini: %s — %s %s/p/%s", p.Name, domain.FormatIDR(now), h.BaseURL, p.Slug)
	vm := ProductPageVM{
		ID: p.ID, Name: p.Name, Slug: p.Slug, SKU: p.SKU, Summary: p.Summary,
		Paragraphs:   paragraphs(p.Description),
		CategoryName: p.CategoryName, CategorySlug: p.CategorySlug, CategoryURL: "/c/" + p.CategorySlug,
		Stock: defStock, StockLabel: domain.StockLabel(defStock), StockClass: domain.StockClass(defStock),
		PriceNow: now, PriceNowText: domain.FormatIDR(now),
		CompareAt: was, DiscountPct: pct, HasPromo: was > 0,
		HasShopee: hasShopee, ShopeeURL: shopeeHref, MarketplaceName: site.MarketplaceName,
		Gallery: gallery, Variants: variants, HasVariants: len(variants) > 0,
		SelectedLabel: selectedLabel, SelectedSKU: selectedSKU,
		WAHref: waHref, WAButtonLabel: waLabelFor(defStock), Hint: hintFor(defStock),
		ShopeeHref: shopeeHref,
		KeySpecs:   keySpecs, Specs: specs,
		ShareWAURL: domain.GenericWAURL(cfg, shareText), CopyURL: h.BaseURL + "/p/" + p.Slug,
		OGImage: ogImage, PDPJSON: template.JS(pdpJSONBytes), UpdatedText: formatDateID(p.UpdatedAt),
		IsPreview: preview, AttrSrc: attrSrc,
	}
	if was > 0 {
		vm.CompareAtText = domain.FormatIDR(was)
		vm.SaveText = fmt.Sprintf("Hemat %s (%d%%)", domain.FormatIDR(was-now), pct)
	}

	meta.Title = title // keep explicit for clarity
	crumbs := []render.Crumb{
		{Label: "Beranda", URL: "/"},
		{Label: "Semua Produk", URL: "/produk"},
		{Label: p.CategoryName, URL: "/c/" + p.CategorySlug},
		{Label: p.Name},
	}
	data := map[string]any{
		"Site": site, "Meta": meta, "Page": "product", "Product": vm,
		"Related": relatedCards, "Crumbs": crumbs, "Benefits": DefaultBenefits,
	}
	if preview {
		w.Header().Set("Cache-Control", "no-store")
	}
	h.writeHTML(w, r, http.StatusOK, "product_page", data)
}

// ───────────────────────────── 404 / sitemap / robots / health ─────────────────────────────

// NotFound renders the custom 404 page.
func (h *Handler) NotFound(w http.ResponseWriter, r *http.Request) {
	settings := h.settings()
	cats, _ := h.Store.ListCategories(true)
	site := render.BuildSite(settings, h.BaseURL, cats, "")
	meta := baseMeta(h.BaseURL, "Halaman tidak ditemukan — "+site.StoreName, "Halaman yang Anda cari tidak tersedia atau sudah dipindahkan.", "/404", "noindex,follow", "website", site.OGDefaultImage)
	w.Header().Set("Cache-Control", "no-store")
	h.writeHTML(w, r, http.StatusNotFound, "notfound_page", map[string]any{"Site": site, "Meta": meta, "Page": "404"})
}

type sitemapURL struct {
	Loc        string `xml:"loc"`
	LastMod    string `xml:"lastmod,omitempty"`
	ChangeFreq string `xml:"changefreq,omitempty"`
	Priority   string `xml:"priority,omitempty"`
}

type sitemapURLSet struct {
	XMLName xml.Name     `xml:"urlset"`
	Xmlns   string       `xml:"xmlns,attr"`
	URLs    []sitemapURL `xml:"url"`
}

// Sitemap renders /sitemap.xml from published content.
func (h *Handler) Sitemap(w http.ResponseWriter, r *http.Request) {
	products, err := h.Store.PublishedProductSlugs()
	if err != nil {
		h.serverError(w, err)
		return
	}
	cats, err := h.Store.ListCategories(true)
	if err != nil {
		h.serverError(w, err)
		return
	}
	now := time.Now().In(store.Jakarta)
	lastmod := now.Format("2006-01-02")
	if len(products) > 0 {
		if t, err := time.Parse("2006-01-02 15:04:05", products[0].UpdatedAt); err == nil {
			lastmod = t.In(store.Jakarta).Format("2006-01-02")
		}
	}
	set := sitemapURLSet{Xmlns: "http://www.sitemaps.org/schemas/sitemap/0.9"}
	set.URLs = append(set.URLs,
		sitemapURL{Loc: h.BaseURL + "/", LastMod: lastmod, ChangeFreq: "weekly", Priority: "1.0"},
		sitemapURL{Loc: h.BaseURL + "/produk", LastMod: lastmod, ChangeFreq: "daily", Priority: "0.9"},
	)
	for _, c := range cats {
		if c.ProductCount == 0 {
			continue
		}
		set.URLs = append(set.URLs, sitemapURL{Loc: h.BaseURL + "/c/" + c.Slug, LastMod: lastmod, ChangeFreq: "daily", Priority: "0.8"})
	}
	for _, p := range products {
		lm := lastmod
		if t, err := time.Parse("2006-01-02 15:04:05", p.UpdatedAt); err == nil {
			lm = t.In(store.Jakarta).Format("2006-01-02")
		}
		set.URLs = append(set.URLs, sitemapURL{Loc: h.BaseURL + "/p/" + p.Slug, LastMod: lm, ChangeFreq: "weekly", Priority: "0.8"})
	}
	out, err := xml.MarshalIndent(set, "", "  ")
	if err != nil {
		h.serverError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=300, s-maxage=3600")
	_, _ = w.Write([]byte(xml.Header))
	_, _ = w.Write(out)
	_, _ = w.Write([]byte("\n"))
}

// Robots renders /robots.txt.
func (h *Handler) Robots(w http.ResponseWriter, r *http.Request) {
	body := fmt.Sprintf("User-agent: *\nAllow: /\nDisallow: /admin\nDisallow: /go/\nDisallow: /api/\n\nSitemap: %s/sitemap.xml\n", h.BaseURL)
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	_, _ = w.Write([]byte(body))
}

// Healthz reports process + database health for uptime monitors.
func (h *Handler) Healthz(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if err := h.Store.Health(); err != nil {
		h.Log.Error("healthz: db ping failed", "err", err)
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte("db: error\n"))
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("ok\ndb: ok\n"))
}
