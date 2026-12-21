package admin

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"citytop/internal/domain"
	"citytop/internal/httpx"
	"citytop/internal/media"
	"citytop/internal/render"
	"citytop/internal/store"
)

// Option is a generic select option.
type Option struct {
	Value string
	Label string
}

var stockOptions = []Option{
	{store.StockReady, "Ready Stock"},
	{store.StockPreorder, "Pre-Order"},
	{store.StockOut, "Habis / Out of Stock"},
}

// ProductRowVM is one row in the admin product table (and dashboard lists).
type ProductRowVM struct {
	ID           int64
	Name         string
	SKU          string
	CategoryName string
	ThumbURL     string
	PriceText    string
	CompareText  string
	Stock        string
	StockLabel   string
	StockClass   string
	IsPublished  bool
	IsFeatured   bool
	HasVariants  bool
	VariantCount int
	EditURL      string
	ViewURL      string
	UpdatedText  string
	RowError     string
	CSRF         string
	ReturnTo     string
}

func adminProductRows(products []store.Product, settings map[string]string, baseURL string) []ProductRowVM {
	out := make([]ProductRowVM, 0, len(products))
	for _, p := range products {
		card := render.BuildCard(p, settings, baseURL, "admin")
		vc := p.VariantCount
		if len(p.Variants) > vc {
			vc = len(p.Variants)
		}
		row := ProductRowVM{
			ID: p.ID, Name: p.Name, SKU: p.SKU, CategoryName: p.CategoryName,
			ThumbURL: card.ImageURL, PriceText: card.PriceNowText, CompareText: card.CompareAtText,
			Stock: p.StockStatus, StockLabel: card.StockLabel, StockClass: card.StockClass,
			IsPublished: p.IsPublished, IsFeatured: p.IsFeatured,
			HasVariants: vc > 0, VariantCount: vc,
			EditURL: fmt.Sprintf("/admin/produk/%d", p.ID), ViewURL: "/p/" + p.Slug,
			UpdatedText: shortDate(p.UpdatedAt),
		}
		out = append(out, row)
	}
	return out
}

func shortDate(s string) string {
	t, err := time.Parse("2006-01-02 15:04:05", s)
	if err != nil {
		return s
	}
	return t.In(store.Jakarta).Format("02 Jan 2006 15:04")
}

func (h *Handler) rowVM(id int64) (ProductRowVM, error) {
	p, err := h.Store.ProductByID(id)
	if err != nil {
		return ProductRowVM{}, err
	}
	rows := adminProductRows([]store.Product{p}, h.settings(), h.BaseURL)
	return rows[0], nil
}

// ───────────────────────────── list ─────────────────────────────

// ProductsList renders GET /admin/produk.
func (h *Handler) ProductsList(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	query := strings.TrimSpace(q.Get("q"))
	status := q.Get("status")
	switch status {
	case "", "published", "draft", "out":
	default:
		status = ""
	}
	var catID int64
	if v, err := strconv.ParseInt(q.Get("cat"), 10, 64); err == nil && v > 0 {
		catID = v
	}
	page := 1
	if v, err := strconv.Atoi(q.Get("page")); err == nil && v > 1 {
		page = v
	}
	cats, err := h.Store.ListCategories(false)
	if err != nil {
		h.adminError(w, err)
		return
	}
	filter := store.ListFilter{Query: query, CategoryID: catID, Status: status, Page: page, PageSize: h.pages(), Sort: "newest"}
	products, total, err := h.Store.ListProducts(filter)
	if err != nil {
		h.adminError(w, err)
		return
	}
	totalPages := (total + h.pages() - 1) / h.pages()
	if totalPages < 1 {
		totalPages = 1
	}
	if page > totalPages {
		page = totalPages
		filter.Page = page
		products, total, _ = h.Store.ListProducts(filter)
	}

	// Preserve filters in pagination links.
	pq := map[string][]string{}
	for k, v := range q {
		if k == "page" || k == "ok" || k == "err" {
			continue
		}
		pq[k] = v
	}
	pag := render.BuildPagination("/admin/produk", pq, page, totalPages, total, h.pages())
	countText := "Belum ada produk"
	if total > 0 {
		countText = fmt.Sprintf("Menampilkan %d–%d dari %d produk", pag.From, pag.To, total)
	}

	statusOpts := []struct {
		Value    string
		Label    string
		Selected bool
	}{
		{"", "Semua status", status == ""},
		{"published", "Tayang", status == "published"},
		{"draft", "Draf", status == "draft"},
		{"out", "Stok habis", status == "out"},
	}
	catOpts := make([]struct {
		Value    string
		Label    string
		Selected bool
	}, 0, len(cats))
	for _, c := range cats {
		catOpts = append(catOpts, struct {
			Value    string
			Label    string
			Selected bool
		}{strconv.FormatInt(c.ID, 10), c.Name, c.ID == catID})
	}

	rows := adminProductRows(products, h.settings(), h.BaseURL)
	sess := sessionFrom(r)
	returnTo := r.URL.RequestURI()
	for i := range rows {
		rows[i].CSRF = sess.CSRFToken
		rows[i].ReturnTo = returnTo
	}
	data := h.base(r, "produk", "Produk")
	data["Rows"] = rows
	data["Pagination"] = pag
	data["CountText"] = countText
	data["Total"] = total
	data["Query"] = query
	data["Status"] = status
	data["CatID"] = catID
	data["StatusOpts"] = statusOpts
	data["CatOpts"] = catOpts
	data["StockOptions"] = stockOptions
	h.render(w, r, http.StatusOK, "admin_products_page", data)
}

func safeReturnTo(v string) string {
	if strings.HasPrefix(v, "/admin") && !strings.HasPrefix(v, "//") {
		return v
	}
	return "/admin/produk"
}

// ProductToggle handles POST /admin/produk/{id}/toggle (HTMX inline toggles + no-JS fallback).
func (h *Handler) ProductToggle(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		h.notFound(w, r)
		return
	}
	field := r.PostFormValue("field")
	value := r.PostFormValue("value")
	returnTo := safeReturnTo(r.PostFormValue("return_to"))
	err = h.Store.ToggleProductField(id, field, value)
	if err != nil {
		h.Log.Warn("admin: toggle product failed", "id", id, "field", field, "value", value, "err", err)
	}
	if httpx.IsHTMX(r) {
		row, e2 := h.rowVM(id)
		if e2 != nil {
			h.notFound(w, r)
			return
		}
		if err != nil {
			row.RowError = toggleErrorMessage(err)
		}
		row.CSRF = sessionFrom(r).CSRFToken
		row.ReturnTo = returnTo
		b, e3 := h.Renderer.Bytes("admin_product_row", row)
		if e3 != nil {
			h.adminError(w, e3)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(b)
		return
	}
	if err != nil {
		h.redirectMsg(w, r, returnTo, "", toggleErrorMessage(err))
		return
	}
	h.redirectMsg(w, r, returnTo, "Status produk diperbarui.", "")
}

// toggleErrorMessage maps internal toggle errors to Indonesian messages for the admin UI.
func toggleErrorMessage(err error) string {
	switch {
	case errors.Is(err, store.ErrStockDerivedFromVariants):
		return "Produk memiliki varian; ubah stok per varian di halaman edit."
	case errors.Is(err, store.ErrInvalidStock):
		return "Status stok tidak valid."
	case errors.Is(err, store.ErrUnknownField):
		return "Kolom tersebut tidak dapat diubah."
	case errors.Is(err, store.ErrNotFound):
		return "Produk tidak ditemukan."
	default:
		return "Gagal memperbarui produk. Silakan coba lagi."
	}
}

// ───────────────────────────── form ─────────────────────────────

// VariantFormVM is one editable variant row.
type VariantFormVM struct {
	ID    int64
	Label string
	SKU   string
	Price string
	Stock string
}

// ImageAdminVM is one uploaded image in the product editor.
type ImageAdminVM struct {
	ID        int64
	MainURL   string
	ThumbURL  string
	Alt       string
	IsPrimary bool
	Width     int
	Height    int
	Position  int
	Count     int
}

// ProductFormVM is the product create/edit form view model.
type ProductFormVM struct {
	ID             int64
	IsNew          bool
	Name           string
	Slug           string
	SKU            string
	Summary        string
	Description    string
	CategoryID     int64
	Price          string
	Promo          string
	Stock          string
	ShopeeURL      string
	IsPublished    bool
	IsFeatured     bool
	SEOTitle       string
	SEODescription string
	Variants       []VariantFormVM
	Images         []ImageAdminVM
	Categories     []store.Category
	Errors         []string
	HasVariants    bool
	StockLabel     string
	StockClass     string
	UpdatedText    string
	PublishedText  string
	ViewURL        string
	PreviewURL     string
	CopyURL        string
	Caption        string
	QRPNG          string
	QRSVG          string
	FormAction     string
	DeleteURL      string
}

func (h *Handler) newProductForm(cats []store.Category) ProductFormVM {
	return ProductFormVM{
		IsNew: true, Stock: store.StockReady, IsPublished: true, CategoryID: 0,
		Categories: cats, Variants: []VariantFormVM{{Stock: store.StockReady}},
		StockLabel: domain.StockLabel(store.StockReady), StockClass: domain.StockClass(store.StockReady),
		FormAction: "/admin/produk/baru",
	}
}

func (h *Handler) formFromProduct(p store.Product, cats []store.Category) ProductFormVM {
	settings := h.settings()
	form := ProductFormVM{
		ID: p.ID, Name: p.Name, Slug: p.Slug, SKU: p.SKU, Summary: p.Summary, Description: p.Description,
		CategoryID: p.CategoryID, Price: strconv.FormatInt(p.PriceIDR, 10), Stock: p.StockStatus,
		ShopeeURL: p.ShopeeURL, IsPublished: p.IsPublished, IsFeatured: p.IsFeatured,
		SEOTitle: p.SEOTitle, SEODescription: p.SEODescription, Categories: cats,
		HasVariants: len(p.Variants) > 0,
		StockLabel:  domain.StockLabel(p.StockStatus), StockClass: domain.StockClass(p.StockStatus),
		UpdatedText: shortDate(p.UpdatedAt), ViewURL: "/p/" + p.Slug, PreviewURL: "/p/" + p.Slug + "?preview=1",
		CopyURL: h.BaseURL + "/p/" + p.Slug, FormAction: fmt.Sprintf("/admin/produk/%d", p.ID),
		DeleteURL: fmt.Sprintf("/admin/produk/%d/hapus", p.ID),
		QRPNG:     "/admin/qr/" + p.Slug + ".png", QRSVG: "/admin/qr/" + p.Slug + ".svg",
	}
	if p.PromoPriceIDR != nil {
		form.Promo = strconv.FormatInt(*p.PromoPriceIDR, 10)
	}
	if p.PublishedAt != nil {
		form.PublishedText = shortDate(*p.PublishedAt)
	}
	for _, v := range p.Variants {
		price := ""
		if v.PriceOverrideIDR != nil {
			price = strconv.FormatInt(*v.PriceOverrideIDR, 10)
		}
		form.Variants = append(form.Variants, VariantFormVM{ID: v.ID, Label: v.Label, SKU: v.SKU, Price: price, Stock: v.StockStatus})
	}
	for i, im := range p.Images {
		form.Images = append(form.Images, ImageAdminVM{
			ID: im.ID, MainURL: media.URL(im.FilePath, "1200"), ThumbURL: media.URL(im.FilePath, "400"),
			Alt: im.AltText, IsPrimary: im.IsPrimary, Width: im.Width, Height: im.Height, Position: i + 1, Count: len(p.Images),
		})
	}
	form.Caption = promoCaption(p, settings, h.BaseURL)
	return form
}

func promoCaption(p store.Product, settings map[string]string, baseURL string) string {
	now, was, pct := p.PriceFor(nil)
	var b strings.Builder
	b.WriteString("🔥 " + p.Name + "\n")
	if was > 0 {
		b.WriteString(fmt.Sprintf("Harga promo %s (normal %s, hemat %d%%)\n", domain.FormatIDR(now), domain.FormatIDR(was), pct))
	} else {
		b.WriteString(fmt.Sprintf("Harga %s\n", domain.FormatIDR(now)))
	}
	if p.Summary != "" {
		b.WriteString(p.Summary + "\n")
	}
	b.WriteString(fmt.Sprintf("Stok: %s | SKU: %s\n", domain.StockLabel(p.StockStatus), p.SKU))
	b.WriteString("Pesan sekarang: " + baseURL + "/p/" + p.Slug + "?src=wa\n")
	b.WriteString("#katalog #" + domain.Slugify(strings.ReplaceAll(settings["store_name"], " ", "")))
	return b.String()
}

func (h *Handler) productFormData(r *http.Request, form ProductFormVM, title string) map[string]any {
	data := h.base(r, "produk", title)
	data["Form"] = form
	data["StockOptions"] = stockOptions
	return data
}

// ProductNewPage renders GET /admin/produk/baru.
func (h *Handler) ProductNewPage(w http.ResponseWriter, r *http.Request) {
	cats, err := h.Store.ListCategories(false)
	if err != nil {
		h.adminError(w, err)
		return
	}
	form := h.newProductForm(cats)
	if len(cats) > 0 {
		form.CategoryID = cats[0].ID
	}
	h.render(w, r, http.StatusOK, "admin_product_form_page", h.productFormData(r, form, "Tambah Produk"))
}

// ProductEditPage renders GET /admin/produk/{id}.
func (h *Handler) ProductEditPage(w http.ResponseWriter, r *http.Request) {
	p, err := h.productFromPath(r)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			h.notFound(w, r)
			return
		}
		h.adminError(w, err)
		return
	}
	cats, err := h.Store.ListCategories(false)
	if err != nil {
		h.adminError(w, err)
		return
	}
	form := h.formFromProduct(p, cats)
	h.render(w, r, http.StatusOK, "admin_product_form_page", h.productFormData(r, form, "Ubah Produk"))
}

func (h *Handler) productFromPath(r *http.Request) (store.Product, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		return store.Product{}, store.ErrNotFound
	}
	return h.Store.ProductByID(id)
}

func parseMoneyInput(s string) (int64, bool) {
	raw := strings.TrimSpace(s)
	if raw == "" {
		return 0, false
	}
	var b strings.Builder
	for _, r := range raw {
		switch {
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '.' || r == ',' || r == ' ' || r == 'R' || r == 'r' || r == 'p' || r == 'P':
			// allowed separators / currency prefix
		default:
			return 0, false
		}
	}
	if b.Len() == 0 || b.Len() > 12 {
		return 0, false
	}
	n, err := strconv.ParseInt(b.String(), 10, 64)
	if err != nil {
		return 0, false
	}
	return n, true
}

func formVal(r *http.Request, key string) string { return strings.TrimSpace(r.PostFormValue(key)) }

func at(vals []string, i int) string {
	if i < 0 || i >= len(vals) {
		return ""
	}
	return strings.TrimSpace(vals[i])
}

// parseProductForm validates the submitted form and builds store structs.
func (h *Handler) parseProductForm(r *http.Request, existing *store.Product, cats []store.Category) (store.Product, ProductFormVM, []string) {
	form := ProductFormVM{
		Name: formVal(r, "name"), Slug: formVal(r, "slug"), SKU: strings.ToUpper(formVal(r, "sku")),
		Summary: formVal(r, "summary"), Description: strings.TrimSpace(r.PostFormValue("description")),
		Price: formVal(r, "price"), Promo: formVal(r, "promo"), Stock: formVal(r, "stock"),
		ShopeeURL: formVal(r, "shopee_url"), SEOTitle: formVal(r, "seo_title"), SEODescription: formVal(r, "seo_description"),
		IsPublished: r.PostFormValue("is_published") != "", IsFeatured: r.PostFormValue("is_featured") != "",
		Categories: cats, FormAction: "/admin/produk/baru",
	}
	if existing != nil {
		form.ID = existing.ID
		form.FormAction = fmt.Sprintf("/admin/produk/%d", existing.ID)
		form.ViewURL = "/p/" + existing.Slug
		form.CopyURL = h.BaseURL + "/p/" + existing.Slug
		form.QRPNG = "/admin/qr/" + existing.Slug + ".png"
		form.QRSVG = "/admin/qr/" + existing.Slug + ".svg"
		form.DeleteURL = fmt.Sprintf("/admin/produk/%d/hapus", existing.ID)
		form.Images = h.formFromProduct(*existing, cats).Images
	}
	if cid, err := strconv.ParseInt(formVal(r, "category_id"), 10, 64); err == nil {
		form.CategoryID = cid
	}

	var errs []string
	p := store.Product{
		CategoryID: form.CategoryID, Name: form.Name, Summary: form.Summary, Description: form.Description,
		StockStatus: store.StockReady, ShopeeURL: form.ShopeeURL,
		IsPublished: form.IsPublished, IsFeatured: form.IsFeatured,
		SEOTitle: form.SEOTitle, SEODescription: form.SEODescription,
	}
	var existingID int64
	if existing != nil {
		p.ID = existing.ID
		existingID = existing.ID
	}

	if l := len([]rune(form.Name)); l < 2 || l > 160 {
		errs = append(errs, "Nama produk wajib diisi (2–160 karakter).")
	}
	// Category must exist.
	catOK := false
	for _, c := range cats {
		if c.ID == form.CategoryID {
			catOK = true
			break
		}
	}
	if !catOK {
		errs = append(errs, "Pilih kategori produk.")
	}
	// Slug
	slugSrc := form.Slug
	if slugSrc == "" {
		slugSrc = form.Name
	}
	p.Slug = domain.Slugify(slugSrc)
	form.Slug = p.Slug
	if p.Slug != "" && form.Name != "" {
		if taken, err := h.Store.ProductSlugTaken(p.Slug, existingID); err == nil && taken {
			errs = append(errs, fmt.Sprintf("Slug %q sudah dipakai produk lain. Gunakan slug yang berbeda.", p.Slug))
		}
	}
	// SKU
	p.SKU = strings.ToUpper(strings.TrimSpace(form.SKU))
	if p.SKU == "" || len(p.SKU) > 60 || strings.ContainsAny(p.SKU, " \t\n") {
		errs = append(errs, "SKU wajib diisi, tanpa spasi, maksimal 60 karakter.")
	} else if p.SKU != "" {
		if taken, err := h.Store.ProductSKUTaken(p.SKU, existingID); err == nil && taken {
			errs = append(errs, fmt.Sprintf("SKU %q sudah dipakai. Gunakan SKU lain.", p.SKU))
		}
	}
	// Prices
	if n, ok := parseMoneyInput(form.Price); !ok || n <= 0 {
		errs = append(errs, "Harga wajib diisi dengan angka rupiah lebih dari 0 (contoh: 129000).")
	} else {
		p.PriceIDR = n
	}
	if form.Promo != "" {
		if n, ok := parseMoneyInput(form.Promo); !ok || n <= 0 {
			errs = append(errs, "Harga promo harus berupa angka lebih dari 0, atau kosongkan bila tidak ada promo.")
		} else if p.PriceIDR > 0 && n >= p.PriceIDR {
			errs = append(errs, "Harga promo harus lebih kecil dari harga normal.")
		} else {
			p.PromoPriceIDR = &n
		}
	}
	// Stock
	if st, ok := domain.NormalizeStock(form.Stock); ok {
		p.StockStatus = st
	} else {
		errs = append(errs, "Status stok tidak valid.")
	}
	// Shopee URL
	if u, ok := domain.ValidShopeeURL(form.ShopeeURL); !ok {
		errs = append(errs, "URL Shopee/marketplace harus diawali http:// atau https://, atau kosongkan.")
	} else {
		p.ShopeeURL = u
	}
	if l := len([]rune(form.Summary)); l > 300 {
		errs = append(errs, "Ringkasan maksimal 300 karakter.")
	}
	if l := len([]rune(form.SEOTitle)); l > 120 {
		errs = append(errs, "SEO judul maksimal 120 karakter.")
	}
	if l := len([]rune(form.SEODescription)); l > 300 {
		errs = append(errs, "SEO deskripsi maksimal 300 karakter.")
	}

	// Variants
	ids := r.PostForm["variant_id"]
	labels := r.PostForm["variant_label"]
	skus := r.PostForm["variant_sku"]
	prices := r.PostForm["variant_price"]
	stocks := r.PostForm["variant_stock"]
	n := len(labels)
	if len(skus) > n {
		n = len(skus)
	}
	if len(ids) > n {
		n = len(ids)
	}
	seenSKU := map[string]bool{}
	for i := 0; i < n; i++ {
		label := at(labels, i)
		sku := strings.ToUpper(at(skus, i))
		priceRaw := at(prices, i)
		stockRaw := at(stocks, i)
		if label == "" && sku == "" && priceRaw == "" {
			continue
		}
		var id int64
		if v := at(ids, i); v != "" {
			id, _ = strconv.ParseInt(v, 10, 64)
		}
		vf := VariantFormVM{ID: id, Label: label, SKU: sku, Price: priceRaw, Stock: stockRaw}
		form.Variants = append(form.Variants, vf)
		rowNo := len(form.Variants)
		if label == "" {
			errs = append(errs, fmt.Sprintf("Varian baris %d: label wajib diisi.", rowNo))
		}
		if sku == "" {
			errs = append(errs, fmt.Sprintf("Varian baris %d: SKU wajib diisi.", rowNo))
		} else if seenSKU[sku] {
			errs = append(errs, fmt.Sprintf("Varian baris %d: SKU %s duplikat di daftar varian.", rowNo, sku))
		} else if p.SKU != "" && sku == p.SKU {
			errs = append(errs, fmt.Sprintf("Varian baris %d: SKU varian tidak boleh sama dengan SKU produk.", rowNo))
		} else if taken, err := h.Store.VariantSKUTaken(sku, id); err == nil && taken {
			errs = append(errs, fmt.Sprintf("Varian baris %d: SKU %s sudah dipakai.", rowNo, sku))
		}
		seenSKU[sku] = true
		var override *int64
		if priceRaw != "" {
			if v, ok := parseMoneyInput(priceRaw); !ok || v <= 0 {
				errs = append(errs, fmt.Sprintf("Varian baris %d: harga khusus harus berupa angka lebih dari 0 atau kosong.", rowNo))
			} else {
				override = &v
			}
		}
		st, ok := domain.NormalizeStock(stockRaw)
		if !ok {
			if stockRaw == "" {
				st = store.StockReady
			} else {
				errs = append(errs, fmt.Sprintf("Varian baris %d: status stok tidak valid.", rowNo))
			}
		}
		p.Variants = append(p.Variants, store.Variant{ID: id, Label: label, SKU: sku, PriceOverrideIDR: override, StockStatus: st})
	}

	// Derived stock preview
	if len(p.Variants) > 0 {
		derived := store.StockOut
		for _, v := range p.Variants {
			if v.StockStatus == store.StockReady {
				derived = store.StockReady
				break
			}
			if v.StockStatus == store.StockPreorder {
				derived = store.StockPreorder
			}
		}
		p.StockStatus = derived
	}
	form.Stock = p.StockStatus
	form.HasVariants = len(p.Variants) > 0
	form.StockLabel = domain.StockLabel(p.StockStatus)
	form.StockClass = domain.StockClass(p.StockStatus)
	form.Price = strconv.FormatInt(p.PriceIDR, 10)
	if p.PriceIDR == 0 {
		form.Price = formVal(r, "price")
	}
	if p.PromoPriceIDR != nil {
		form.Promo = strconv.FormatInt(*p.PromoPriceIDR, 10)
	}
	if len(form.Variants) == 0 {
		form.Variants = []VariantFormVM{{Stock: store.StockReady}}
	}
	form.Errors = errs
	return p, form, errs
}

// ProductCreate handles POST /admin/produk/baru.
func (h *Handler) ProductCreate(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Formulir tidak valid.", http.StatusBadRequest)
		return
	}
	cats, err := h.Store.ListCategories(false)
	if err != nil {
		h.adminError(w, err)
		return
	}
	p, form, errs := h.parseProductForm(r, nil, cats)
	if len(errs) == 0 {
		if err := h.Store.CreateProduct(&p); err != nil {
			if strings.Contains(err.Error(), "UNIQUE") {
				errs = append(errs, "Gagal menyimpan: SKU atau slug sudah dipakai.")
			} else {
				h.Log.Error("admin: create product", "err", err)
				errs = append(errs, "Gagal menyimpan produk. Silakan coba lagi.")
			}
			form.Errors = errs
		} else {
			h.redirectMsg(w, r, fmt.Sprintf("/admin/produk/%d", p.ID), "Produk berhasil dibuat. Tambahkan foto agar tampil maksimal.", "")
			return
		}
	}
	h.render(w, r, http.StatusUnprocessableEntity, "admin_product_form_page", h.productFormData(r, form, "Tambah Produk"))
}

// ProductUpdate handles POST /admin/produk/{id}.
func (h *Handler) ProductUpdate(w http.ResponseWriter, r *http.Request) {
	existing, err := h.productFromPath(r)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			h.notFound(w, r)
			return
		}
		h.adminError(w, err)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Formulir tidak valid.", http.StatusBadRequest)
		return
	}
	cats, err := h.Store.ListCategories(false)
	if err != nil {
		h.adminError(w, err)
		return
	}
	p, form, errs := h.parseProductForm(r, &existing, cats)
	form.ID = existing.ID
	if len(errs) == 0 {
		if err := h.Store.UpdateProduct(&p); err != nil {
			if strings.Contains(err.Error(), "UNIQUE") {
				errs = append(errs, "Gagal menyimpan: SKU atau slug sudah dipakai.")
			} else {
				h.Log.Error("admin: update product", "err", err)
				errs = append(errs, "Gagal menyimpan produk. Silakan coba lagi.")
			}
			form.Errors = errs
		} else {
			h.redirectMsg(w, r, fmt.Sprintf("/admin/produk/%d", p.ID), "Perubahan produk disimpan.", "")
			return
		}
	}
	// Preserve existing images & meta on re-render.
	full := h.formFromProduct(existing, cats)
	form.Images = full.Images
	form.CopyURL, form.ViewURL, form.QRPNG, form.QRSVG, form.DeleteURL, form.PublishedText, form.UpdatedText = full.CopyURL, full.ViewURL, full.QRPNG, full.QRSVG, full.DeleteURL, full.PublishedText, full.UpdatedText
	h.render(w, r, http.StatusUnprocessableEntity, "admin_product_form_page", h.productFormData(r, form, "Ubah Produk"))
}

// ProductDuplicate handles POST /admin/produk/{id}/duplikat.
func (h *Handler) ProductDuplicate(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		h.notFound(w, r)
		return
	}
	newID, err := h.Store.DuplicateProduct(id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			h.notFound(w, r)
			return
		}
		h.Log.Error("admin: duplicate product", "id", id, "err", err)
		h.redirectMsg(w, r, "/admin/produk", "", "Gagal menduplikasi produk. Silakan coba lagi.")
		return
	}
	h.redirectMsg(w, r, fmt.Sprintf("/admin/produk/%d", newID), "Produk diduplikasi sebagai draf. Periksa slug dan SKU sebelum menayangkan.", "")
}

// ProductDelete handles POST /admin/produk/{id}/hapus.
func (h *Handler) ProductDelete(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		h.notFound(w, r)
		return
	}
	orphans, err := h.Store.DeleteProduct(id)
	if err != nil {
		h.Log.Error("admin: delete product", "id", id, "err", err)
		h.redirectMsg(w, r, "/admin/produk", "", "Gagal menghapus produk. Silakan coba lagi.")
		return
	}
	for _, base := range orphans {
		if err := h.Media.Delete(base); err != nil {
			h.Log.Warn("admin: delete media files", "base", base, "err", err)
		}
	}
	h.redirectMsg(w, r, "/admin/produk", "Produk dihapus.", "")
}

// ───────────────────────────── images ─────────────────────────────

// ImageUpload handles POST /admin/produk/{id}/gambar (multipart, multiple files).
func (h *Handler) ImageUpload(w http.ResponseWriter, r *http.Request) {
	p, err := h.productFromPath(r)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			h.notFound(w, r)
			return
		}
		h.adminError(w, err)
		return
	}
	back := fmt.Sprintf("/admin/produk/%d", p.ID)
	// Overall request cap: allow up to 6 files × 10MB + form overhead.
	r.Body = http.MaxBytesReader(w, r.Body, int64(6*h.Media.MaxUploadBytes+2<<20))
	if err := r.ParseMultipartForm(24 << 20); err != nil {
		h.redirectMsg(w, r, back, "", "Unggah gagal: ukuran permintaan terlalu besar atau format tidak valid.")
		return
	}
	files := r.MultipartForm.File["images"]
	if len(files) == 0 {
		h.redirectMsg(w, r, back, "", "Pilih minimal satu foto untuk diunggah.")
		return
	}
	if len(p.Images)+len(files) > 12 {
		h.redirectMsg(w, r, back, "", fmt.Sprintf("Maksimal 12 foto per produk (saat ini %d foto).", len(p.Images)))
		return
	}
	added := 0
	var problems []string
	for _, fh := range files {
		if fh.Size > h.Media.MaxUploadBytes {
			problems = append(problems, fmt.Sprintf("%s: ukuran melebihi %d MB", fh.Filename, h.Media.MaxUploadBytes>>20))
			continue
		}
		f, err := fh.Open()
		if err != nil {
			problems = append(problems, fmt.Sprintf("%s: gagal dibaca", fh.Filename))
			continue
		}
		stored, err := h.Media.SaveProductImage(p.ID, f)
		f.Close()
		if err != nil {
			problems = append(problems, fmt.Sprintf("%s: %s", fh.Filename, uploadErrMsg(err, h.Media.MaxUploadBytes)))
			continue
		}
		alt := p.Name
		if im := p.PrimaryImage(); im == nil && len(p.Images) > 0 {
			alt = p.Name
		}
		if _, err := h.Store.AddImage(p.ID, stored.BasePath, alt, stored.Width, stored.Height); err != nil {
			_ = h.Media.Delete(stored.BasePath)
			h.Log.Error("admin: add image row", "err", err)
			problems = append(problems, fmt.Sprintf("%s: gagal disimpan ke database", fh.Filename))
			continue
		}
		added++
	}
	if added > 0 {
		h.Store.TouchProduct(p.ID)
	}
	okMsg := ""
	if added > 0 {
		okMsg = fmt.Sprintf("%d foto berhasil diunggah dan dikonversi ke WebP (1200 px + 400 px) serta OG JPEG.", added)
	}
	errMsg := ""
	if len(problems) > 0 {
		errMsg = "Sebagian foto dilewati — " + strings.Join(problems, "; ")
		if okMsg != "" {
			okMsg += " " + errMsg
			errMsg = ""
		}
	}
	h.redirectMsg(w, r, back+"#foto", okMsg, errMsg)
}

func uploadErrMsg(err error, maxBytes int64) string {
	switch {
	case errors.Is(err, media.ErrTooLarge):
		return fmt.Sprintf("ukuran melebihi %d MB", maxBytes>>20)
	case errors.Is(err, media.ErrUnsupported):
		return "format tidak didukung (hanya JPEG, PNG, WebP)"
	case errors.Is(err, media.ErrDimensions):
		return "dimensi gambar terlalu besar (maks 8000 px / 30 MP)"
	default:
		return "gagal diproses"
	}
}

func (h *Handler) imageAction(w http.ResponseWriter, r *http.Request, action string) {
	p, err := h.productFromPath(r)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			h.notFound(w, r)
			return
		}
		h.adminError(w, err)
		return
	}
	imageID, _ := strconv.ParseInt(r.PathValue("imageID"), 10, 64)
	if imageID <= 0 {
		h.notFound(w, r)
		return
	}
	back := fmt.Sprintf("/admin/produk/%d#foto", p.ID)
	var actErr error
	var okMsg string
	switch action {
	case "utama":
		actErr = h.Store.SetPrimaryImage(p.ID, imageID)
		okMsg = "Foto utama diperbarui."
	case "naik":
		actErr = h.Store.MoveImage(p.ID, imageID, -1)
		okMsg = "Urutan foto diperbarui."
	case "turun":
		actErr = h.Store.MoveImage(p.ID, imageID, +1)
		okMsg = "Urutan foto diperbarui."
	case "hapus":
		var path string
		path, actErr = h.Store.DeleteImage(p.ID, imageID)
		if actErr == nil && path != "" {
			_ = h.Media.Delete(path)
		}
		okMsg = "Foto dihapus."
	default:
		h.notFound(w, r)
		return
	}
	if actErr != nil {
		if errors.Is(actErr, store.ErrNotFound) {
			h.redirectMsg(w, r, back, "", "Foto tidak ditemukan.")
			return
		}
		h.Log.Error("admin: image action failed", "product_id", p.ID, "image_id", imageID, "action", action, "err", actErr)
		h.redirectMsg(w, r, back, "", "Gagal memproses foto. Silakan coba lagi.")
		return
	}
	h.Store.TouchProduct(p.ID)
	h.redirectMsg(w, r, back, okMsg, "")
}

// ImagePrimary, ImageMove, ImageDelete and ImageAlt are thin route adapters.
func (h *Handler) ImagePrimary(w http.ResponseWriter, r *http.Request) { h.imageAction(w, r, "utama") }
func (h *Handler) ImageMove(w http.ResponseWriter, r *http.Request) {
	dir := r.PostFormValue("dir")
	if dir == "up" {
		h.imageAction(w, r, "naik")
		return
	}
	h.imageAction(w, r, "turun")
}
func (h *Handler) ImageDelete(w http.ResponseWriter, r *http.Request) { h.imageAction(w, r, "hapus") }

// ImageAlt updates the alt text of one image.
func (h *Handler) ImageAlt(w http.ResponseWriter, r *http.Request) {
	p, err := h.productFromPath(r)
	if err != nil {
		h.notFound(w, r)
		return
	}
	imageID, _ := strconv.ParseInt(r.PathValue("imageID"), 10, 64)
	alt := domain.Truncate(strings.TrimSpace(r.PostFormValue("alt")), 160)
	if err := h.Store.UpdateImageAlt(p.ID, imageID, alt); err != nil {
		h.redirectMsg(w, r, fmt.Sprintf("/admin/produk/%d#foto", p.ID), "", "Gagal menyimpan teks alternatif foto.")
		return
	}
	h.Store.TouchProduct(p.ID)
	h.redirectMsg(w, r, fmt.Sprintf("/admin/produk/%d#foto", p.ID), "Teks alternatif foto disimpan.", "")
}
