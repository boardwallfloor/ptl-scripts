package store_test

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"citytop"
	"citytop/internal/store"
)

func newStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Migrate(citytop.Assets); err != nil {
		t.Fatal(err)
	}
	if err := st.SeedDefaultSettings(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

func i64(v int64) *int64 { return &v }

func mustCategory(t *testing.T, st *store.Store, name, slug string) int64 {
	t.Helper()
	id, err := st.CreateCategory(store.Category{Name: name, Slug: slug, Icon: "bottle"})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func mustProduct(t *testing.T, st *store.Store, p store.Product) int64 {
	t.Helper()
	if err := st.CreateProduct(&p); err != nil {
		t.Fatal(err)
	}
	return p.ID
}

func TestSettingsDefaultsAndSave(t *testing.T) {
	st := newStore(t)
	s, err := st.Settings()
	if err != nil {
		t.Fatal(err)
	}
	if s["store_name"] != "TOKO" || s["wa_number"] == "" || s["marketplace_name"] != "Shopee" {
		t.Fatalf("unexpected defaults: %v", s)
	}
	if err := st.SaveSettings(map[string]string{"store_name": "Toko Baru", "wa_number": "628111"}); err != nil {
		t.Fatal(err)
	}
	s, _ = st.Settings()
	if s["store_name"] != "Toko Baru" || s["wa_number"] != "628111" || s["tagline"] == "" {
		t.Errorf("settings not merged correctly: %v", s)
	}
}

func TestCategoryLifecycle(t *testing.T) {
	st := newStore(t)
	a := mustCategory(t, st, "Alat Dapur", "alat-dapur")
	b := mustCategory(t, st, "Rumah", "rumah")
	c := mustCategory(t, st, "Gadget", "gadget")
	cats, _ := st.ListCategories(false)
	if len(cats) != 3 || cats[0].ID != a || cats[1].ID != b || cats[2].ID != c {
		t.Fatalf("unexpected order: %+v", cats)
	}
	if err := st.MoveCategory(c, -1); err != nil {
		t.Fatal(err)
	}
	cats, _ = st.ListCategories(false)
	if cats[1].ID != c || cats[2].ID != b {
		t.Errorf("MoveCategory up failed: %+v", cats)
	}
	if err := st.MoveCategory(a, -5); err != nil {
		t.Errorf("moving past start should be a no-op, got %v", err)
	}
	if taken, _ := st.CategorySlugTaken("rumah", 0); !taken {
		t.Error("duplicate slug not detected")
	}
	if taken, _ := st.CategorySlugTaken("rumah", b); taken {
		t.Error("own slug should not count as taken")
	}
	// delete guard
	mustProduct(t, st, store.Product{CategoryID: a, Name: "P", Slug: "p", SKU: "P-1", PriceIDR: 1000, StockStatus: store.StockReady})
	if err := st.DeleteCategory(a); err == nil {
		t.Error("deleting a category with products must fail")
	}
	if err := st.DeleteCategory(b); err != nil {
		t.Errorf("deleting an empty category failed: %v", err)
	}
}

func TestProductDerivedStockAndPriceRules(t *testing.T) {
	st := newStore(t)
	cat := mustCategory(t, st, "Kategori", "kategori")
	p := store.Product{
		CategoryID: cat, Name: "Botol", Slug: "botol", SKU: "BT-1", PriceIDR: 100000, PromoPriceIDR: i64(80000),
		StockStatus: store.StockOut, // will be overridden by variant derivation
		IsPublished: true,
		Variants: []store.Variant{
			{Label: "Hitam", SKU: "BT-1-HTM", StockStatus: store.StockOut},
			{Label: "Krem", SKU: "BT-1-KRM", StockStatus: store.StockPreorder},
		},
	}
	if err := st.CreateProduct(&p); err != nil {
		t.Fatal(err)
	}
	got, _ := st.ProductByID(p.ID)
	if got.StockStatus != store.StockPreorder {
		t.Errorf("derived stock = %q, want preorder (out + preorder)", got.StockStatus)
	}
	if got.PublishedAt == nil {
		t.Error("publishing should set published_at")
	}
	// Price rules
	now, was, pct := got.PriceFor(nil)
	if now != 80000 || was != 100000 || pct != 20 {
		t.Errorf("PriceFor(default) = %d,%d,%d", now, was, pct)
	}
	v := got.Variants[1]
	v.PriceOverrideIDR = i64(120000)
	now, was, pct = got.PriceFor(&v)
	if now != 120000 || was != 0 || pct != 0 {
		t.Errorf("PriceFor(override) = %d,%d,%d (override must win and hide promo)", now, was, pct)
	}
	// Make one variant ready -> product becomes ready
	got.Variants[0].StockStatus = store.StockReady
	if err := st.UpdateProduct(&got); err != nil {
		t.Fatal(err)
	}
	got, _ = st.ProductByID(p.ID)
	if got.StockStatus != store.StockReady {
		t.Errorf("derived stock = %q, want ready", got.StockStatus)
	}
	// All out -> out
	for i := range got.Variants {
		got.Variants[i].StockStatus = store.StockOut
	}
	_ = st.UpdateProduct(&got)
	got, _ = st.ProductByID(p.ID)
	if got.StockStatus != store.StockOut {
		t.Errorf("derived stock = %q, want out", got.StockStatus)
	}
	// Inline stock toggle must be rejected for variant products
	if err := st.ToggleProductField(p.ID, "stock_status", "ready"); err == nil {
		t.Error("stock toggle on variant product should fail")
	}
	// Remove all variants -> explicit product stock allowed
	got.Variants = nil
	if err := st.UpdateProduct(&got); err != nil {
		t.Fatal(err)
	}
	if err := st.ToggleProductField(p.ID, "stock_status", "ready"); err != nil {
		t.Errorf("stock toggle on simple product failed: %v", err)
	}
	got, _ = st.ProductByID(p.ID)
	if got.StockStatus != store.StockReady {
		t.Errorf("stock after toggle = %q", got.StockStatus)
	}
	// Publish toggle keeps the original published_at
	origPub := *got.PublishedAt
	if err := st.ToggleProductField(p.ID, "is_published", "0"); err != nil {
		t.Fatal(err)
	}
	got, _ = st.ProductByID(p.ID)
	if got.IsPublished || got.PublishedAt == nil || *got.PublishedAt != origPub {
		t.Error("unpublish should keep published_at")
	}
	if err := st.ToggleProductField(p.ID, "is_published", "1"); err != nil {
		t.Fatal(err)
	}
	got, _ = st.ProductByID(p.ID)
	if !got.IsPublished || *got.PublishedAt != origPub {
		t.Error("re-publish should keep the first publish date")
	}
	if err := st.ToggleProductField(p.ID, "is_featured", "1"); err != nil {
		t.Fatal(err)
	}
	got, _ = st.ProductByID(p.ID)
	if !got.IsFeatured {
		t.Error("featured toggle failed")
	}
	if err := st.ToggleProductField(p.ID, "stock_status", "bogus"); err == nil {
		t.Error("invalid stock value accepted")
	}
	if err := st.ToggleProductField(p.ID, "name", "x"); err == nil {
		t.Error("unknown field accepted")
	}
	if err := st.ToggleProductField(99999, "is_featured", "1"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("missing product toggle err = %v", err)
	}
}

func TestProductConstraintsAndSlugHistory(t *testing.T) {
	st := newStore(t)
	cat := mustCategory(t, st, "Kategori", "kategori")
	a := mustProduct(t, st, store.Product{CategoryID: cat, Name: "A", Slug: "a", SKU: "SKU-A", PriceIDR: 1000, StockStatus: store.StockReady, IsPublished: true})
	// promo >= price violates CHECK
	bad := store.Product{CategoryID: cat, Name: "Bad", Slug: "bad", SKU: "SKU-BAD", PriceIDR: 1000, PromoPriceIDR: i64(1000), StockStatus: store.StockReady}
	if err := st.CreateProduct(&bad); err == nil {
		t.Error("promo >= price should violate CHECK constraint")
	}
	// duplicate SKU / slug
	dup := store.Product{CategoryID: cat, Name: "A2", Slug: "a2", SKU: "SKU-A", PriceIDR: 1000, StockStatus: store.StockReady}
	if err := st.CreateProduct(&dup); err == nil {
		t.Error("duplicate product SKU accepted")
	}
	// duplicate variant SKU
	vp := store.Product{CategoryID: cat, Name: "V", Slug: "v", SKU: "SKU-V", PriceIDR: 1000, StockStatus: store.StockReady,
		Variants: []store.Variant{{Label: "X", SKU: "DUP-V", StockStatus: store.StockReady}}}
	mustProduct(t, st, vp)
	dupV := store.Product{CategoryID: cat, Name: "V2", Slug: "v2", SKU: "SKU-V2", PriceIDR: 1000, StockStatus: store.StockReady,
		Variants: []store.Variant{{Label: "Y", SKU: "DUP-V", StockStatus: store.StockReady}}}
	if err := st.CreateProduct(&dupV); err == nil {
		t.Error("duplicate variant SKU accepted")
	}

	// Slug rename records history and redirects old -> new
	p, _ := st.ProductByID(a)
	p.Slug = "a-baru"
	if err := st.UpdateProduct(&p); err != nil {
		t.Fatal(err)
	}
	if newSlug, ok, _ := st.ProductSlugRedirect("a"); !ok || newSlug != "a-baru" {
		t.Errorf("slug redirect = %q,%v", newSlug, ok)
	}
	if _, err := st.ProductBySlug("a", false); !errors.Is(err, store.ErrNotFound) {
		t.Error("old slug should no longer resolve directly")
	}
	if _, err := st.ProductBySlug("a-baru", true); err != nil {
		t.Errorf("new slug should resolve: %v", err)
	}
	// Renaming back removes the stale redirect for the new slug
	p.Slug = "a"
	if err := st.UpdateProduct(&p); err != nil {
		t.Fatal(err)
	}
	if newSlug, ok, _ := st.ProductSlugRedirect("a-baru"); !ok || newSlug != "a" {
		t.Errorf("redirect for a-baru = %q,%v", newSlug, ok)
	}
	if _, ok, _ := st.ProductSlugRedirect("a"); ok {
		t.Error("redirect for current slug should not exist")
	}
}

func TestDuplicateDeleteAndSharedImages(t *testing.T) {
	st := newStore(t)
	cat := mustCategory(t, st, "Kategori", "kategori")
	p := store.Product{CategoryID: cat, Name: "Produk", Slug: "produk", SKU: "PRD-1", PriceIDR: 50000, StockStatus: store.StockReady, IsPublished: true, IsFeatured: true,
		Variants: []store.Variant{{Label: "Merah", SKU: "PRD-1-M", StockStatus: store.StockReady}}}
	id := mustProduct(t, st, p)
	imgID, err := st.AddImage(id, "1/abc123", "alt", 1200, 900)
	if err != nil {
		t.Fatal(err)
	}
	_ = imgID

	dupID, err := st.DuplicateProduct(id)
	if err != nil {
		t.Fatal(err)
	}
	dup, _ := st.ProductByID(dupID)
	if dup.Slug != "produk-salinan" || dup.SKU != "PRD-1-COPY" || dup.IsPublished || dup.IsFeatured || dup.PublishedAt != nil {
		t.Errorf("duplicate mismatch: slug=%q sku=%q pub=%v feat=%v", dup.Slug, dup.SKU, dup.IsPublished, dup.IsFeatured)
	}
	if len(dup.Variants) != 1 || dup.Variants[0].SKU != "PRD-1-M-COPY" || dup.Variants[0].Label != "Merah" {
		t.Errorf("duplicate variants: %+v", dup.Variants)
	}
	if len(dup.Images) != 1 || dup.Images[0].FilePath != "1/abc123" || !dup.Images[0].IsPrimary {
		t.Errorf("duplicate images: %+v", dup.Images)
	}
	dup2ID, _ := st.DuplicateProduct(id)
	dup2, _ := st.ProductByID(dup2ID)
	if dup2.Slug != "produk-salinan-2" || dup2.SKU != "PRD-1-COPY-2" {
		t.Errorf("second duplicate: slug=%q sku=%q", dup2.Slug, dup2.SKU)
	}

	// Deleting a duplicate with a shared image must not orphan the file
	orphans, err := st.DeleteProduct(dupID)
	if err != nil {
		t.Fatal(err)
	}
	if len(orphans) != 0 {
		t.Errorf("shared image must not be orphaned, got %v", orphans)
	}
	_, _ = st.DeleteProduct(dup2ID)
	// Deleting the original now orphans the file
	orphans, err = st.DeleteProduct(id)
	if err != nil {
		t.Fatal(err)
	}
	if len(orphans) != 1 || orphans[0] != "1/abc123" {
		t.Errorf("orphans = %v, want [1/abc123]", orphans)
	}
	if _, err := st.ProductByID(id); !errors.Is(err, store.ErrNotFound) {
		t.Error("deleted product still resolves")
	}
}

func TestImageOperations(t *testing.T) {
	st := newStore(t)
	cat := mustCategory(t, st, "Kategori", "kategori")
	id := mustProduct(t, st, store.Product{CategoryID: cat, Name: "P", Slug: "p", SKU: "P-1", PriceIDR: 1000, StockStatus: store.StockReady})
	a, _ := st.AddImage(id, "1/a", "A", 1200, 900)
	b, _ := st.AddImage(id, "1/b", "B", 1200, 900)
	c, _ := st.AddImage(id, "1/c", "C", 1200, 900)
	p, _ := st.ProductByID(id)
	if p.PrimaryImage().ID != a {
		t.Error("first image should be primary")
	}
	if err := st.SetPrimaryImage(id, b); err != nil {
		t.Fatal(err)
	}
	p, _ = st.ProductByID(id)
	if p.PrimaryImage().ID != b {
		t.Error("SetPrimaryImage failed")
	}
	if err := st.SetPrimaryImage(id, 999); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("SetPrimaryImage missing err = %v", err)
	}
	// order is a, b, c -> move c up one → a, c, b
	if err := st.MoveImage(id, c, -1); err != nil {
		t.Fatal(err)
	}
	p, _ = st.ProductByID(id)
	if p.Images[0].ID != a || p.Images[1].ID != c || p.Images[2].ID != b {
		t.Errorf("MoveImage order wrong: %d %d %d", p.Images[0].ID, p.Images[1].ID, p.Images[2].ID)
	}
	if err := st.MoveImage(id, a, 1); err != nil {
		t.Fatal(err)
	}
	p, _ = st.ProductByID(id)
	if p.Images[0].ID != c || p.Images[1].ID != a || p.Images[2].ID != b {
		t.Errorf("MoveImage down wrong: %d %d %d", p.Images[0].ID, p.Images[1].ID, p.Images[2].ID)
	}
	if err := st.UpdateImageAlt(id, c, "alt baru"); err != nil {
		t.Fatal(err)
	}
	// delete primary (b) → next first image (c) becomes primary; path returned since unique
	path, err := st.DeleteImage(id, b)
	if err != nil || path != "1/b" {
		t.Errorf("DeleteImage primary = %q, %v", path, err)
	}
	p, _ = st.ProductByID(id)
	if len(p.Images) != 2 || !p.Images[0].IsPrimary || p.Images[0].ID != c || p.Images[0].AltText != "alt baru" {
		t.Errorf("after delete primary: %+v", p.Images)
	}
	if _, err := st.DeleteImage(id, 999); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("delete missing image err = %v", err)
	}
}

func TestListFiltersSortAndSearch(t *testing.T) {
	st := newStore(t)
	catA := mustCategory(t, st, "Alat Dapur", "alat-dapur")
	catB := mustCategory(t, st, "Gadget", "gadget")
	mk := func(cat int64, name, slug, sku string, price int64, promo *int64, stock string, published, featured bool, date string, variants []store.Variant) {
		p := store.Product{CategoryID: cat, Name: name, Slug: slug, SKU: sku, PriceIDR: price, PromoPriceIDR: promo, StockStatus: stock, IsPublished: published, IsFeatured: featured, Variants: variants}
		id := mustProduct(t, st, p)
		_, _ = st.DB().Exec(`UPDATE products SET published_at = ?, created_at = ? WHERE id = ?`, date+" 10:00:00", date+" 09:00:00", id)
	}
	mk(catA, "Termos", "termos", "TKO-001", 100000, i64(80000), store.StockReady, true, true, "2026-12-10", []store.Variant{{Label: "Hitam", SKU: "TKO-001-HTM", StockStatus: store.StockReady}})
	mk(catA, "Sendok", "sendok", "TKO-002", 30000, nil, store.StockReady, true, false, "2026-11-01", nil)
	mk(catB, "Headphone", "headphone", "TKO-003", 300000, i64(250000), store.StockReady, true, true, "2026-12-12", []store.Variant{
		{Label: "Hitam", SKU: "TKO-003-HTM", StockStatus: store.StockReady},
		{Label: "Putih", SKU: "TKO-003-PTH", StockStatus: store.StockPreorder},
	})
	mk(catB, "Kabel", "kabel", "TKO-004", 40000, nil, store.StockPreorder, true, false, "2026-10-01", nil)
	mk(catB, "Powerbank", "powerbank", "TKO-005", 200000, nil, store.StockOut, true, false, "2026-09-01", nil)
	mk(catA, "Draf", "draf", "TKO-006", 50000, nil, store.StockReady, false, false, "2026-12-20", nil)

	// newest first, published only, pagination
	items, total, err := st.ListProducts(store.ListFilter{PublishedOnly: true, Sort: "newest", Page: 1, PageSize: 2})
	if err != nil || total != 5 || len(items) != 2 {
		t.Fatalf("total=%d len=%d err=%v", total, len(items), err)
	}
	if items[0].Slug != "headphone" || items[1].Slug != "termos" {
		t.Errorf("newest order: %s, %s", items[0].Slug, items[1].Slug)
	}
	if items[0].VariantCount != 2 {
		t.Errorf("VariantCount = %d, want 2", items[0].VariantCount)
	}
	// price asc uses effective (promo) price: Sendok 30k, Kabel 40k, Termos 80k, Powerbank 200k, Headphone 250k
	items, _, _ = st.ListProducts(store.ListFilter{PublishedOnly: true, Sort: "price-asc", Page: 1, PageSize: 10})
	wantAsc := []string{"sendok", "kabel", "termos", "powerbank", "headphone"}
	for i, w := range wantAsc {
		if items[i].Slug != w {
			t.Errorf("price-asc[%d] = %s, want %s", i, items[i].Slug, w)
		}
	}
	items, _, _ = st.ListProducts(store.ListFilter{PublishedOnly: true, Sort: "price-desc", Page: 1, PageSize: 10})
	if items[0].Slug != "headphone" || items[1].Slug != "powerbank" {
		t.Errorf("price-desc first two: %s, %s", items[0].Slug, items[1].Slug)
	}
	// category + only ready
	_, total, _ = st.ListProducts(store.ListFilter{PublishedOnly: true, CategoryID: catB, OnlyReady: true})
	if total != 1 {
		t.Errorf("gadget ready total = %d, want 1", total)
	}
	// search: name, product SKU, variant SKU, case-insensitive, LIKE wildcard escaped
	for q, want := range map[string]int{"termos": 1, "TKO-003": 1, "pth": 1, "tko-00": 5, "%": 0, "_": 0} {
		_, total, _ := st.ListProducts(store.ListFilter{PublishedOnly: true, Query: q, PageSize: 20})
		if total != want {
			t.Errorf("search %q total = %d, want %d", q, total, want)
		}
	}
	// featured only
	_, total, _ = st.ListProducts(store.ListFilter{PublishedOnly: true, FeaturedOnly: true})
	if total != 2 {
		t.Errorf("featured total = %d, want 2", total)
	}
	// admin statuses
	_, total, _ = st.ListProducts(store.ListFilter{Status: "draft"})
	if total != 1 {
		t.Errorf("draft total = %d, want 1", total)
	}
	_, total, _ = st.ListProducts(store.ListFilter{Status: "out"})
	if total != 1 {
		t.Errorf("out total = %d, want 1", total)
	}
	// PublicCounts excludes drafts
	pub, ready, _ := st.PublicCounts()
	if pub != 5 || ready != 3 {
		t.Errorf("PublicCounts = %d,%d want 5,3", pub, ready)
	}
	// Related prefers same category, excludes self & drafts
	hp, _ := st.ProductBySlug("headphone", true)
	rel, _ := st.ListRelated(hp, 4)
	if len(rel) != 4 {
		t.Fatalf("related len = %d, want 4 (3 same category + 1 fallback)", len(rel))
	}
	for i := 0; i < 2; i++ {
		if rel[i].CategoryID != catB {
			t.Errorf("related[%d] should be same category, got %s", i, rel[i].Slug)
		}
	}
	for i := 2; i < 4; i++ {
		if rel[i].CategoryID != catA {
			t.Errorf("related[%d] should be the cross-category fallback, got %s", i, rel[i].Slug)
		}
	}
	for _, r := range rel {
		if r.Slug == "headphone" || r.Slug == "draf" {
			t.Errorf("related contains invalid product %s", r.Slug)
		}
	}
}

func TestImportPreviewAndApply(t *testing.T) {
	st := newStore(t)
	cat := mustCategory(t, st, "Kategori", "kategori")
	mustProduct(t, st, store.Product{CategoryID: cat, Name: "Termos", Slug: "termos", SKU: "TKO-001", PriceIDR: 100000, PromoPriceIDR: i64(80000), StockStatus: store.StockReady, IsPublished: true, ShopeeURL: "https://shopee.co.id/x",
		Variants: []store.Variant{{Label: "Hitam", SKU: "TKO-001-HTM", StockStatus: store.StockReady}}})
	mustProduct(t, st, store.Product{CategoryID: cat, Name: "Sendok", Slug: "sendok", SKU: "TKO-002", PriceIDR: 30000, StockStatus: store.StockReady, IsPublished: true})
	mustProduct(t, st, store.Product{CategoryID: cat, Name: "Garpu", Slug: "garpu", SKU: "TKO-003", PriceIDR: 50000, StockStatus: store.StockReady, IsPublished: true})

	all := map[string]bool{"sku": true, "parent_sku": true, "variant_label": true, "price_idr": true, "promo_price_idr": true, "stock_status": true, "shopee_url": true, "name": true, "summary": true}
	rows := []store.ImportRow{
		{Row: 2, Present: all, SKU: "TKO-001", PriceIDR: "110000", PromoPrice: "90000", StockStatus: "out", ShopeeURL: ""},                                // product row (stock ignored: has variants)
		{Row: 3, Present: all, SKU: "TKO-001-HTM", ParentSKU: "TKO-001", PriceIDR: "120000", StockStatus: "preorder"},                                     // variant row
		{Row: 4, Present: all, SKU: "TKO-002", PriceIDR: "30000", PromoPrice: "35000", StockStatus: "ready"},                                              // error: promo >= price
		{Row: 5, Present: all, SKU: "TKO-002", PriceIDR: "30000", PromoPrice: "", StockStatus: "out", ShopeeURL: "https://shopee.co.id/s"},                // update simple product
		{Row: 6, Present: all, SKU: "NOPE-1", PriceIDR: "1000"},                                                                                           // skip unknown
		{Row: 7, Present: map[string]bool{"sku": true, "price_idr": true, "stock_status": true}, SKU: "TKO-003", PriceIDR: "50000", StockStatus: "ready"}, // unchanged
	}
	preview := st.PreviewImport(rows)
	wantActions := []string{"update", "update", "error", "update", "skip", "unchanged"}
	for i, want := range wantActions {
		if preview[i].Action != want {
			t.Errorf("preview[%d] action = %s, want %s (%s)", i, preview[i].Action, want, preview[i].Message)
		}
	}
	if preview[0].Kind != "Produk" || preview[1].Kind != "Varian" {
		t.Errorf("kind mismatch: %s / %s", preview[0].Kind, preview[1].Kind)
	}

	results, applied, err := st.ApplyImport(rows)
	if err != nil {
		t.Fatal(err)
	}
	if applied != 3 {
		t.Errorf("applied = %d, want 3", applied)
	}
	errCount := 0
	for _, r := range results {
		if r.Action == "error" {
			errCount++
		}
	}
	if errCount != 1 {
		t.Errorf("error rows = %d, want 1", errCount)
	}

	p1, _ := st.ProductBySlug("tko-001", false)
	_ = p1
	p1, _ = st.ProductBySlug("termos", false)
	if p1.PriceIDR != 110000 || p1.PromoPriceIDR == nil || *p1.PromoPriceIDR != 90000 || p1.ShopeeURL != "" {
		t.Errorf("product update not applied: price=%d promo=%v shopee=%q", p1.PriceIDR, p1.PromoPriceIDR, p1.ShopeeURL)
	}
	if p1.StockStatus != store.StockPreorder {
		t.Errorf("derived stock = %s, want preorder (only variant is preorder)", p1.StockStatus)
	}
	v := p1.Variants[0]
	if v.PriceOverrideIDR == nil || *v.PriceOverrideIDR != 120000 || v.StockStatus != store.StockPreorder {
		t.Errorf("variant update not applied: %+v", v)
	}
	p2, _ := st.ProductBySlug("sendok", false)
	if p2.StockStatus != store.StockOut || p2.ShopeeURL != "https://shopee.co.id/s" {
		t.Errorf("simple product update not applied: %+v", p2)
	}

	// Clearing promo & shopee via explicit empty strings
	clearRows := []store.ImportRow{{Row: 2, Present: map[string]bool{"sku": true, "promo_price_idr": true, "shopee_url": true, "price_idr": true}, SKU: "TKO-001", PriceIDR: "110000", PromoPrice: "", ShopeeURL: ""}}
	_, applied, _ = st.ApplyImport(clearRows)
	p1, _ = st.ProductBySlug("termos", false)
	if applied != 1 || p1.PromoPriceIDR != nil || p1.ShopeeURL != "" {
		t.Errorf("clear promo/shopee failed: applied=%d promo=%v shopee=%q", applied, p1.PromoPriceIDR, p1.ShopeeURL)
	}

	// Variant row with wrong parent is an error
	wrongParent := []store.ImportRow{{Row: 2, Present: map[string]bool{"sku": true, "parent_sku": true}, SKU: "TKO-001-HTM", ParentSKU: "TKO-002", StockStatus: "ready"}}
	if res := st.PreviewImport(wrongParent); res[0].Action != "error" {
		t.Errorf("variant with wrong parent action = %s, want error", res[0].Action)
	}
}

func TestAnalyticsRollupAndPrune(t *testing.T) {
	st := newStore(t)
	cat := mustCategory(t, st, "Kategori", "kategori")
	a := mustProduct(t, st, store.Product{CategoryID: cat, Name: "A", Slug: "a", SKU: "SKU-A", PriceIDR: 1000, StockStatus: store.StockReady})
	b := mustProduct(t, st, store.Product{CategoryID: cat, Name: "B", Slug: "b", SKU: "SKU-B", PriceIDR: 1000, StockStatus: store.StockReady})
	oldDay := time.Now().In(store.Jakarta).AddDate(0, 0, -20).Format("2006-01-02")
	today := store.TodayWIB()
	err := st.InsertEvents([]store.ClickEvent{
		{ProductID: a, EventType: store.EventView, Source: "direct", Day: today, VisitorHash: "v1"},
		{ProductID: a, EventType: store.EventView, Source: "direct", Day: today, VisitorHash: "v2"},
		{ProductID: a, EventType: store.EventWAClick, Source: "qr", Day: today},
		{ProductID: a, EventType: store.EventWAClick, Source: "qr", Day: today},
		{ProductID: b, EventType: store.EventShopeeClick, Source: "katalog", Day: today},
		{ProductID: b, EventType: store.EventView, Source: "direct", Day: oldDay},
		{ProductID: b, EventType: store.EventWAClick, Source: "wa", Day: oldDay},
	})
	if err != nil {
		t.Fatal(err)
	}
	// all time
	totals, rows, err := st.Analytics("")
	if err != nil {
		t.Fatal(err)
	}
	if totals.Views != 3 || totals.WAClicks != 3 || totals.ShopeeClick != 1 || totals.Products != 2 {
		t.Errorf("all-time totals = %+v", totals)
	}
	if len(rows) != 2 || rows[0].ProductID != a || rows[0].Views != 2 || rows[0].WAClicks != 2 || rows[0].CTR() != 100 {
		t.Errorf("rows[0] = %+v (want product A with 2 views, 2 WA, CTR 100)", rows[0])
	}
	if rows[1].ProductID != b || rows[1].Views != 1 || rows[1].WAClicks != 1 || rows[1].ShopeeClick != 1 {
		t.Errorf("rows[1] = %+v", rows[1])
	}
	// last 7 days excludes the old-day events (product B keeps only today's Shopee click)
	_, rows7, _ := st.Analytics(store.RangeStartDay("7", time.Now()))
	if len(rows7) != 2 || rows7[0].ProductID != a || rows7[0].Views != 2 || rows7[0].WAClicks != 2 {
		t.Errorf("7d rows = %+v", rows7)
	}
	if rows7[1].ProductID != b || rows7[1].Views != 0 || rows7[1].WAClicks != 0 || rows7[1].ShopeeClick != 1 {
		t.Errorf("7d product B row = %+v (old-day views/WA must be excluded)", rows7[1])
	}
	// last 30 days includes everything
	_, rows30, _ := st.Analytics(store.RangeStartDay("30", time.Now()))
	if len(rows30) != 2 {
		t.Errorf("30d rows = %d, want 2", len(rows30))
	}
	// source breakdown
	src, _ := st.SourceBreakdown("")
	if src["qr"] != [2]int64{2, 0} || src["katalog"] != [2]int64{0, 1} || src["wa"] != [2]int64{1, 0} {
		t.Errorf("source breakdown = %v", src)
	}
	// pruning removes raw events older than cutoff but keeps rollups
	// (backdate the two old-day raw events; created_at is stored in UTC)
	if _, err := st.DB().Exec(`UPDATE click_events SET created_at = ? WHERE id IN (SELECT id FROM click_events ORDER BY id DESC LIMIT 2)`, oldDay+" 01:00:00"); err != nil {
		t.Fatal(err)
	}
	cut := time.Now().In(store.Jakarta).AddDate(0, 0, -7).Format("2006-01-02")
	n, err := st.PruneEvents(cut)
	if err != nil || n != 2 {
		t.Errorf("PruneEvents = %d, %v (want 2 old raw events)", n, err)
	}
	totalsAfter, rowsAfter, _ := st.Analytics("")
	if totalsAfter.Views != 3 || len(rowsAfter) != 2 {
		t.Errorf("rollups must survive pruning: %+v", totalsAfter)
	}
}

func TestAdminUsersAndSessions(t *testing.T) {
	st := newStore(t)
	if n, _ := st.CountAdmins(); n != 0 {
		t.Fatalf("expected 0 admins, got %d", n)
	}
	id, err := st.CreateAdmin("Admin@Example.com", "hash1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateAdmin("admin@example.com", "hash2"); err == nil {
		t.Error("duplicate admin email (case-insensitive) accepted")
	}
	u, err := st.AdminByEmail("ADMIN@example.com")
	if err != nil || u.ID != id || u.PasswordHash != "hash1" {
		t.Errorf("AdminByEmail = %+v, %v", u, err)
	}
	if err := st.UpdateAdminPassword("admin@example.com", "hash3"); err != nil {
		t.Fatal(err)
	}
	if err := st.UpdateAdminPassword("missing@example.com", "x"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("update missing admin err = %v", err)
	}
	if err := st.CreateSession("tok1", id, "csrf1", time.Hour); err != nil {
		t.Fatal(err)
	}
	sess, err := st.SessionByTokenHash("tok1")
	if err != nil || sess.AdminID != id || sess.CSRFToken != "csrf1" || sess.Email != "Admin@Example.com" {
		t.Errorf("session = %+v, %v", sess, err)
	}
	// expired session is invisible
	_ = st.CreateSession("tokExpired", id, "csrf2", -time.Minute)
	if _, err := st.SessionByTokenHash("tokExpired"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("expired session err = %v", err)
	}
	_ = st.DeleteExpiredSessions()
	_ = st.DeleteSession("tok1")
	if _, err := st.SessionByTokenHash("tok1"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("deleted session err = %v", err)
	}
}
