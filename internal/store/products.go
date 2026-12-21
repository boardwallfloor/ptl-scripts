package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Product is a catalog product with its category, variants and images.
type Product struct {
	ID             int64
	CategoryID     int64
	CategoryName   string
	CategorySlug   string
	Name           string
	Slug           string
	SKU            string
	Summary        string
	PriceIDR       int64
	PromoPriceIDR  *int64
	Description    string
	StockStatus    string
	ShopeeURL      string
	IsPublished    bool
	IsFeatured     bool
	SEOTitle       string
	SEODescription string
	CreatedAt      string
	UpdatedAt      string
	PublishedAt    *string
	Variants       []Variant
	Images         []Image
	VariantCount   int
}

// Variant is a product variant (label, SKU, optional price override, stock).
type Variant struct {
	ID               int64
	ProductID        int64
	Label            string
	SKU              string
	PriceOverrideIDR *int64
	StockStatus      string
	SortOrder        int
}

// Image is an uploaded product image. FilePath is the derivative base path
// (e.g. "12/ab12cd") from which -1200.webp, -400.webp and -og.jpg are derived.
type Image struct {
	ID        int64
	ProductID int64
	FilePath  string
	AltText   string
	SortOrder int
	IsPrimary bool
	Width     int
	Height    int
}

// Sentinel errors for product mutations (English: developer/API errors; admin handlers
// translate them into Indonesian messages for the UI).
var (
	ErrInvalidStock             = errors.New("invalid stock status")
	ErrStockDerivedFromVariants = errors.New("stock is derived from variants")
	ErrUnknownField             = errors.New("unknown toggle field")
)

// StockStatus values.
const (
	StockReady    = "ready"
	StockPreorder = "preorder"
	StockOut      = "out"
)

// EffectivePrice returns promo price when set, otherwise the base price.
func (p *Product) EffectivePrice() int64 {
	if p.PromoPriceIDR != nil {
		return *p.PromoPriceIDR
	}
	return p.PriceIDR
}

// CompareAt returns the strike-through price (0 when there is no promo).
func (p *Product) CompareAt() int64 {
	if p.PromoPriceIDR != nil && *p.PromoPriceIDR < p.PriceIDR {
		return p.PriceIDR
	}
	return 0
}

// DiscountPct returns the rounded discount percentage (0 when no promo).
func (p *Product) DiscountPct() int {
	if c := p.CompareAt(); c > 0 {
		return int((c - p.EffectivePrice()) * 100 / c)
	}
	return 0
}

// PriceFor returns the displayed price (now, strike-through was, discount %)
// for the given variant (nil = product default).
// Rules: variant override wins and never shows a strike-through; otherwise the
// product promo applies.
func (p *Product) PriceFor(v *Variant) (now, was int64, pct int) {
	if v != nil && v.PriceOverrideIDR != nil {
		return *v.PriceOverrideIDR, 0, 0
	}
	if p.PromoPriceIDR != nil && *p.PromoPriceIDR < p.PriceIDR {
		now, was = *p.PromoPriceIDR, p.PriceIDR
		return now, was, int((was - now) * 100 / was)
	}
	return p.PriceIDR, 0, 0
}

// PrimaryImage returns the first image flagged primary, else the first image.
func (p *Product) PrimaryImage() *Image {
	for i := range p.Images {
		if p.Images[i].IsPrimary {
			return &p.Images[i]
		}
	}
	if len(p.Images) > 0 {
		return &p.Images[0]
	}
	return nil
}

// EffectiveStockFor returns the stock that applies for a variant (or product default).
func (p *Product) EffectiveStockFor(v *Variant) string {
	if v != nil {
		return v.StockStatus
	}
	return p.StockStatus
}

const productCols = `p.id, p.category_id, COALESCE(c.name, ''), COALESCE(c.slug, ''), p.name, p.slug, p.sku, p.summary,
	p.price_idr, p.promo_price_idr, p.description, p.stock_status, p.shopee_url, p.is_published, p.is_featured,
	p.seo_title, p.seo_description, p.created_at, p.updated_at, p.published_at,
	(SELECT COUNT(*) FROM product_variants v WHERE v.product_id = p.id)`

func scanProduct(row interface{ Scan(...any) error }) (Product, error) {
	var p Product
	var promo sql.NullInt64
	var published sql.NullString
	err := row.Scan(&p.ID, &p.CategoryID, &p.CategoryName, &p.CategorySlug, &p.Name, &p.Slug, &p.SKU, &p.Summary,
		&p.PriceIDR, &promo, &p.Description, &p.StockStatus, &p.ShopeeURL, &p.IsPublished, &p.IsFeatured,
		&p.SEOTitle, &p.SEODescription, &p.CreatedAt, &p.UpdatedAt, &published, &p.VariantCount)
	if errors.Is(err, sql.ErrNoRows) {
		return p, ErrNotFound
	}
	if err != nil {
		return p, err
	}
	if promo.Valid {
		v := promo.Int64
		p.PromoPriceIDR = &v
	}
	if published.Valid {
		v := published.String
		p.PublishedAt = &v
	}
	return p, nil
}

// ListFilter controls product listing (public catalog and admin table).
type ListFilter struct {
	Query         string
	CategoryID    int64
	OnlyReady     bool
	FeaturedOnly  bool
	Sort          string // newest | price-asc | price-desc
	Page          int
	PageSize      int
	PublishedOnly bool
	Status        string // admin: "", published, draft, out
}

func likePattern(q string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return "%" + r.Replace(q) + "%"
}

func listWhere(f ListFilter) (string, []any) {
	var where []string
	var args []any
	if f.PublishedOnly {
		where = append(where, "p.is_published = 1")
	}
	if f.CategoryID > 0 {
		where = append(where, "p.category_id = ?")
		args = append(args, f.CategoryID)
	}
	if f.OnlyReady {
		where = append(where, "p.stock_status = 'ready'")
	}
	if f.FeaturedOnly {
		where = append(where, "p.is_featured = 1")
	}
	switch f.Status {
	case "published":
		where = append(where, "p.is_published = 1")
	case "draft":
		where = append(where, "p.is_published = 0")
	case "out":
		where = append(where, "p.stock_status = 'out'")
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		pat := likePattern(q)
		where = append(where, `(p.name LIKE ? ESCAPE '\' OR p.sku LIKE ? ESCAPE '\' OR EXISTS (
			SELECT 1 FROM product_variants v WHERE v.product_id = p.id AND (v.sku LIKE ? ESCAPE '\' OR v.label LIKE ? ESCAPE '\')))`)
		args = append(args, pat, pat, pat, pat)
	}
	if len(where) == 0 {
		return "", nil
	}
	return " WHERE " + strings.Join(where, " AND "), args
}

func orderBy(sortKey string) string {
	switch sortKey {
	case "price-asc":
		return " ORDER BY COALESCE(p.promo_price_idr, p.price_idr) ASC, p.id DESC"
	case "price-desc":
		return " ORDER BY COALESCE(p.promo_price_idr, p.price_idr) DESC, p.id DESC"
	default:
		return " ORDER BY COALESCE(p.published_at, p.created_at) DESC, p.id DESC"
	}
}

// ListProducts returns a page of products (with primary image loaded) and the total count.
func (s *Store) ListProducts(f ListFilter) ([]Product, int, error) {
	whereSQL, args := listWhere(f)
	var total int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM products p`+whereSQL, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	pageSize := f.PageSize
	if pageSize <= 0 {
		pageSize = 24
	}
	page := f.Page
	if page < 1 {
		page = 1
	}
	q := `SELECT ` + productCols + ` FROM products p LEFT JOIN categories c ON c.id = p.category_id` + whereSQL + orderBy(f.Sort) + ` LIMIT ? OFFSET ?`
	qargs := append(append([]any{}, args...), pageSize, (page-1)*pageSize)
	rows, err := s.db.Query(q, qargs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []Product
	for rows.Next() {
		p, err := scanProduct(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	for i := range out {
		if err := s.loadImages(s.db, &out[i], true); err != nil {
			return nil, 0, err
		}
	}
	return out, total, nil
}

func (s *Store) loadImages(q dbtx, p *Product, primaryOnly bool) error {
	query := `SELECT id, product_id, file_path, alt_text, sort_order, is_primary, width, height FROM product_images WHERE product_id = ?`
	if primaryOnly {
		query += ` ORDER BY is_primary DESC, sort_order ASC, id ASC LIMIT 1`
	} else {
		query += ` ORDER BY sort_order ASC, id ASC`
	}
	rows, err := q.Query(query, p.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	p.Images = nil
	for rows.Next() {
		var im Image
		if err := rows.Scan(&im.ID, &im.ProductID, &im.FilePath, &im.AltText, &im.SortOrder, &im.IsPrimary, &im.Width, &im.Height); err != nil {
			return err
		}
		p.Images = append(p.Images, im)
	}
	return rows.Err()
}

func (s *Store) loadVariants(q dbtx, p *Product) error {
	rows, err := q.Query(`SELECT id, product_id, label, sku, price_override_idr, stock_status, sort_order FROM product_variants WHERE product_id = ? ORDER BY sort_order, id`, p.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	p.Variants = nil
	for rows.Next() {
		var v Variant
		var override sql.NullInt64
		if err := rows.Scan(&v.ID, &v.ProductID, &v.Label, &v.SKU, &override, &v.StockStatus, &v.SortOrder); err != nil {
			return err
		}
		if override.Valid {
			val := override.Int64
			v.PriceOverrideIDR = &val
		}
		p.Variants = append(p.Variants, v)
	}
	return rows.Err()
}

func (s *Store) productByQuery(where string, arg any) (Product, error) {
	row := s.db.QueryRow(`SELECT `+productCols+` FROM products p LEFT JOIN categories c ON c.id = p.category_id WHERE `+where, arg)
	p, err := scanProduct(row)
	if err != nil {
		return p, err
	}
	if err := s.loadVariants(s.db, &p); err != nil {
		return p, err
	}
	if err := s.loadImages(s.db, &p, false); err != nil {
		return p, err
	}
	return p, nil
}

// ProductBySlug loads a product by slug. When publishedOnly is true, drafts return ErrNotFound.
func (s *Store) ProductBySlug(slug string, publishedOnly bool) (Product, error) {
	if publishedOnly {
		return s.productByQuery("p.slug = ? AND p.is_published = 1", slug)
	}
	return s.productByQuery("p.slug = ?", slug)
}

// ProductByID loads a product by id (any publication state).
func (s *Store) ProductByID(id int64) (Product, error) {
	return s.productByQuery("p.id = ?", id)
}

// ProductSlugRedirect resolves an old slug to the product's current slug.
func (s *Store) ProductSlugRedirect(oldSlug string) (string, bool, error) {
	var slug string
	err := s.db.QueryRow(`SELECT p.slug FROM product_slugs s JOIN products p ON p.id = s.product_id WHERE s.old_slug = ?`, oldSlug).Scan(&slug)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return slug, true, nil
}

// slugOrSKUTaken helpers ------------------------------------------------------

func (s *Store) ProductSlugTaken(slug string, excludeID int64) (bool, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM products WHERE slug = ? AND id <> ?`, slug, excludeID).Scan(&n)
	return n > 0, err
}

func (s *Store) ProductSKUTaken(sku string, excludeID int64) (bool, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM products WHERE sku = ? COLLATE NOCASE AND id <> ?`, sku, excludeID).Scan(&n)
	return n > 0, err
}

// VariantSKUTaken checks both variant SKUs and product SKUs (all SKUs share a namespace).
func (s *Store) VariantSKUTaken(sku string, excludeVariantID int64) (bool, error) {
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM product_variants WHERE sku = ? COLLATE NOCASE AND id <> ?`, sku, excludeVariantID).Scan(&n); err != nil {
		return false, err
	}
	if n > 0 {
		return true, nil
	}
	err := s.db.QueryRow(`SELECT COUNT(*) FROM products WHERE sku = ? COLLATE NOCASE`).Scan(&n)
	return n > 0, err
}

// CreateProduct inserts a product and its variants in one transaction and sets p.ID.
func (s *Store) CreateProduct(p *Product) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := nowUTC()
	var publishedAt any
	if p.IsPublished {
		publishedAt = now
	}
	res, err := tx.Exec(`INSERT INTO products(category_id, name, slug, sku, summary, price_idr, promo_price_idr, description,
		stock_status, shopee_url, is_published, is_featured, seo_title, seo_description, created_at, updated_at, published_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		p.CategoryID, p.Name, p.Slug, p.SKU, p.Summary, p.PriceIDR, nullable(p.PromoPriceIDR), p.Description,
		p.StockStatus, p.ShopeeURL, p.IsPublished, p.IsFeatured, p.SEOTitle, p.SEODescription, now, now, publishedAt)
	if err != nil {
		return err
	}
	p.ID, err = res.LastInsertId()
	if err != nil {
		return err
	}
	if err := syncVariants(tx, p.ID, p.Variants); err != nil {
		return err
	}
	if p.IsPublished {
		p.PublishedAt = &now
	}
	return tx.Commit()
}

func nullable(v *int64) any {
	if v == nil {
		return nil
	}
	return *v
}

// UpdateProduct updates the product, syncs variants, derives stock and records slug history.
func (s *Store) UpdateProduct(p *Product) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var oldSlug string
	var oldPublished sql.NullString
	if err := tx.QueryRow(`SELECT slug, published_at FROM products WHERE id = ?`, p.ID).Scan(&oldSlug, &oldPublished); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	if oldSlug != p.Slug {
		if _, err := tx.Exec(`INSERT INTO product_slugs(old_slug, product_id) VALUES (?, ?) ON CONFLICT(old_slug) DO UPDATE SET product_id = excluded.product_id`, oldSlug, p.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM product_slugs WHERE old_slug = ?`, p.Slug); err != nil {
			return err
		}
	}
	now := nowUTC()
	publishedAt := any(nil)
	if oldPublished.Valid {
		publishedAt = oldPublished.String
	} else if p.IsPublished {
		publishedAt = now
	}
	_, err = tx.Exec(`UPDATE products SET category_id = ?, name = ?, slug = ?, sku = ?, summary = ?, price_idr = ?, promo_price_idr = ?,
		description = ?, stock_status = ?, shopee_url = ?, is_published = ?, is_featured = ?, seo_title = ?, seo_description = ?,
		updated_at = ?, published_at = ? WHERE id = ?`,
		p.CategoryID, p.Name, p.Slug, p.SKU, p.Summary, p.PriceIDR, nullable(p.PromoPriceIDR),
		p.Description, p.StockStatus, p.ShopeeURL, p.IsPublished, p.IsFeatured, p.SEOTitle, p.SEODescription,
		now, publishedAt, p.ID)
	if err != nil {
		return err
	}
	if err := syncVariants(tx, p.ID, p.Variants); err != nil {
		return err
	}
	return tx.Commit()
}

// syncVariants inserts/updates/deletes variant rows so the DB matches variants.
func syncVariants(tx *sql.Tx, productID int64, variants []Variant) error {
	rows, err := tx.Query(`SELECT id FROM product_variants WHERE product_id = ?`, productID)
	if err != nil {
		return err
	}
	existing := map[int64]bool{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		existing[id] = true
	}
	rows.Close()

	keep := map[int64]bool{}
	for i := range variants {
		v := &variants[i]
		v.ProductID = productID
		v.SortOrder = i
		if v.ID > 0 && existing[v.ID] {
			if _, err := tx.Exec(`UPDATE product_variants SET label = ?, sku = ?, price_override_idr = ?, stock_status = ?, sort_order = ? WHERE id = ? AND product_id = ?`,
				v.Label, v.SKU, nullable(v.PriceOverrideIDR), v.StockStatus, v.SortOrder, v.ID, productID); err != nil {
				return err
			}
			keep[v.ID] = true
		} else {
			res, err := tx.Exec(`INSERT INTO product_variants(product_id, label, sku, price_override_idr, stock_status, sort_order) VALUES (?, ?, ?, ?, ?, ?)`,
				productID, v.Label, v.SKU, nullable(v.PriceOverrideIDR), v.StockStatus, v.SortOrder)
			if err != nil {
				return err
			}
			id, _ := res.LastInsertId()
			v.ID = id
			keep[id] = true
		}
	}
	for id := range existing {
		if !keep[id] {
			if _, err := tx.Exec(`DELETE FROM product_variants WHERE id = ? AND product_id = ?`, id, productID); err != nil {
				return err
			}
		}
	}
	return deriveProductStock(tx, productID)
}

// deriveProductStock sets products.stock_status from variants when variants exist:
// ready if any variant is ready, else preorder if any is preorder, else out.
func deriveProductStock(tx *sql.Tx, productID int64) error {
	var total, ready, preorder int
	err := tx.QueryRow(`SELECT COUNT(*),
		COALESCE(SUM(CASE WHEN stock_status = 'ready' THEN 1 ELSE 0 END), 0),
		COALESCE(SUM(CASE WHEN stock_status = 'preorder' THEN 1 ELSE 0 END), 0)
		FROM product_variants WHERE product_id = ?`, productID).Scan(&total, &ready, &preorder)
	if err != nil {
		return err
	}
	if total == 0 {
		return nil
	}
	stock := StockOut
	if ready > 0 {
		stock = StockReady
	} else if preorder > 0 {
		stock = StockPreorder
	}
	_, err = tx.Exec(`UPDATE products SET stock_status = ? WHERE id = ?`, stock, productID)
	return err
}

// DuplicateProduct copies a product (as a draft) with its variants and image references.
func (s *Store) DuplicateProduct(id int64) (int64, error) {
	orig, err := s.ProductByID(id)
	if err != nil {
		return 0, err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	baseSlug := orig.Slug + "-salinan"
	slug := baseSlug
	for i := 2; ; i++ {
		var n int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM products WHERE slug = ?`, slug).Scan(&n); err != nil {
			return 0, err
		}
		if n == 0 {
			break
		}
		slug = fmt.Sprintf("%s-%d", baseSlug, i)
	}
	baseSKU := orig.SKU + "-COPY"
	sku := baseSKU
	for i := 2; ; i++ {
		var n int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM products WHERE sku = ? OR EXISTS (SELECT 1 FROM product_variants WHERE sku = ?)`, sku, sku).Scan(&n); err != nil {
			return 0, err
		}
		if n == 0 {
			break
		}
		sku = fmt.Sprintf("%s-%d", baseSKU, i)
	}
	now := nowUTC()
	res, err := tx.Exec(`INSERT INTO products(category_id, name, slug, sku, summary, price_idr, promo_price_idr, description,
		stock_status, shopee_url, is_published, is_featured, seo_title, seo_description, created_at, updated_at, published_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, 0, ?, ?, ?, ?, NULL)`,
		orig.CategoryID, orig.Name+" (salinan)", slug, sku, orig.Summary, orig.PriceIDR, nullable(orig.PromoPriceIDR), orig.Description,
		orig.StockStatus, orig.ShopeeURL, orig.SEOTitle, orig.SEODescription, now, now)
	if err != nil {
		return 0, err
	}
	newID, _ := res.LastInsertId()
	for i, v := range orig.Variants {
		vsku := v.SKU + "-COPY"
		for j := 2; ; j++ {
			var n int
			if err := tx.QueryRow(`SELECT COUNT(*) FROM product_variants WHERE sku = ? OR EXISTS (SELECT 1 FROM products WHERE sku = ?)`, vsku, vsku).Scan(&n); err != nil {
				return 0, err
			}
			if n == 0 {
				break
			}
			vsku = fmt.Sprintf("%s-COPY-%d", v.SKU, j)
		}
		if _, err := tx.Exec(`INSERT INTO product_variants(product_id, label, sku, price_override_idr, stock_status, sort_order) VALUES (?, ?, ?, ?, ?, ?)`,
			newID, v.Label, vsku, nullable(v.PriceOverrideIDR), v.StockStatus, i); err != nil {
			return 0, err
		}
	}
	for _, im := range orig.Images {
		if _, err := tx.Exec(`INSERT INTO product_images(product_id, file_path, alt_text, sort_order, is_primary, width, height) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			newID, im.FilePath, im.AltText, im.SortOrder, im.IsPrimary, im.Width, im.Height); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return newID, nil
}

// DeleteProduct removes a product and returns image base paths no longer referenced.
func (s *Store) DeleteProduct(id int64) ([]string, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	rows, err := tx.Query(`SELECT DISTINCT file_path FROM product_images WHERE product_id = ?`, id)
	if err != nil {
		return nil, err
	}
	var paths []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			rows.Close()
			return nil, err
		}
		paths = append(paths, p)
	}
	rows.Close()
	if _, err := tx.Exec(`DELETE FROM products WHERE id = ?`, id); err != nil {
		return nil, err
	}
	var orphaned []string
	for _, p := range paths {
		var n int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM product_images WHERE file_path = ?`, p).Scan(&n); err != nil {
			return nil, err
		}
		if n == 0 {
			orphaned = append(orphaned, p)
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return orphaned, nil
}

// ToggleProductField updates a whitelisted field (used by inline admin toggles).
func (s *Store) ToggleProductField(id int64, field, value string) error {
	now := nowUTC()
	switch field {
	case "is_published":
		v := 0
		if value == "1" || value == "true" {
			v = 1
		}
		_, err := s.db.Exec(`UPDATE products SET is_published = ?, updated_at = ?,
			published_at = CASE WHEN ? = 1 THEN COALESCE(published_at, ?) ELSE published_at END WHERE id = ?`, v, now, v, now, id)
		return err
	case "is_featured":
		v := 0
		if value == "1" || value == "true" {
			v = 1
		}
		res, err := s.db.Exec(`UPDATE products SET is_featured = ?, updated_at = ? WHERE id = ?`, v, now, id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		return nil
	case "stock_status":
		switch value {
		case StockReady, StockPreorder, StockOut:
		default:
			return ErrInvalidStock
		}
		// Products with variants derive stock from variants (see PLAN §5.3).
		var nv int
		if err := s.db.QueryRow(`SELECT COUNT(*) FROM product_variants WHERE product_id = ?`, id).Scan(&nv); err != nil {
			return err
		}
		if nv > 0 {
			return fmt.Errorf("%w: change stock per variant on the edit page", ErrStockDerivedFromVariants)
		}
		res, err := s.db.Exec(`UPDATE products SET stock_status = ?, updated_at = ? WHERE id = ?`, value, now, id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		return nil
	}
	return ErrUnknownField
}

// ListRelated returns up to limit published related products (same category first).
func (s *Store) ListRelated(p Product, limit int) ([]Product, error) {
	if limit <= 0 {
		limit = 4
	}
	q := `SELECT ` + productCols + ` FROM products p LEFT JOIN categories c ON c.id = p.category_id
		WHERE p.is_published = 1 AND p.id <> ? AND p.category_id = ? ORDER BY COALESCE(p.published_at, p.created_at) DESC, p.id DESC LIMIT ?`
	rows, err := s.db.Query(q, p.ID, p.CategoryID, limit)
	if err != nil {
		return nil, err
	}
	var out []Product
	seen := map[int64]bool{p.ID: true}
	for rows.Next() {
		it, err := scanProduct(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		seen[it.ID] = true
		out = append(out, it)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(out) < limit {
		q2 := `SELECT ` + productCols + ` FROM products p LEFT JOIN categories c ON c.id = p.category_id
			WHERE p.is_published = 1 AND p.id <> ? ORDER BY COALESCE(p.published_at, p.created_at) DESC, p.id DESC LIMIT ?`
		rows2, err := s.db.Query(q2, p.ID, limit*2)
		if err != nil {
			return nil, err
		}
		for rows2.Next() && len(out) < limit {
			it, err := scanProduct(rows2)
			if err != nil {
				rows2.Close()
				return nil, err
			}
			if seen[it.ID] {
				continue
			}
			seen[it.ID] = true
			out = append(out, it)
		}
		rows2.Close()
	}
	for i := range out {
		if err := s.loadImages(s.db, &out[i], true); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// AllProductsForExport returns every product (with variants) ordered by id.
func (s *Store) AllProductsForExport() ([]Product, error) {
	rows, err := s.db.Query(`SELECT ` + productCols + ` FROM products p LEFT JOIN categories c ON c.id = p.category_id ORDER BY p.id`)
	if err != nil {
		return nil, err
	}
	var out []Product
	for rows.Next() {
		p, err := scanProduct(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, p)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		if err := s.loadVariants(s.db, &out[i]); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// AdminCounts returns published, draft and out-of-stock product counts.
func (s *Store) AdminCounts() (published, draft, out int, err error) {
	err = s.db.QueryRow(`SELECT
		COALESCE(SUM(CASE WHEN is_published = 1 THEN 1 ELSE 0 END), 0),
		COALESCE(SUM(CASE WHEN is_published = 0 THEN 1 ELSE 0 END), 0),
		COALESCE(SUM(CASE WHEN stock_status = 'out' THEN 1 ELSE 0 END), 0)
		FROM products`).Scan(&published, &draft, &out)
	return
}

// SlugDate is used by the sitemap.
type SlugDate struct {
	Slug      string
	UpdatedAt string
}

// PublishedProductSlugs returns slugs + lastmod for all published products.
func (s *Store) PublishedProductSlugs() ([]SlugDate, error) {
	rows, err := s.db.Query(`SELECT slug, COALESCE(published_at, updated_at) FROM products WHERE is_published = 1 ORDER BY COALESCE(published_at, created_at) DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SlugDate
	for rows.Next() {
		var sd SlugDate
		if err := rows.Scan(&sd.Slug, &sd.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, sd)
	}
	return out, rows.Err()
}

// Image/ordering operations -----------------------------------------------------

// AddImage appends an image to a product (first image becomes primary automatically).
func (s *Store) AddImage(productID int64, filePath, alt string, width, height int) (int64, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var count, maxOrder int
	if err := tx.QueryRow(`SELECT COUNT(*), COALESCE(MAX(sort_order), 0) FROM product_images WHERE product_id = ?`, productID).Scan(&count, &maxOrder); err != nil {
		return 0, err
	}
	primary := 0
	if count == 0 {
		primary = 1
	}
	res, err := tx.Exec(`INSERT INTO product_images(product_id, file_path, alt_text, sort_order, is_primary, width, height) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		productID, filePath, alt, maxOrder+1, primary, width, height)
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// DeleteImage removes an image row (reassigning primary if needed) and returns its path.
func (s *Store) DeleteImage(productID, imageID int64) (string, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	var path string
	var primary bool
	err = tx.QueryRow(`SELECT file_path, is_primary FROM product_images WHERE id = ? AND product_id = ?`, imageID, productID).Scan(&path, &primary)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", err
	}
	if _, err := tx.Exec(`DELETE FROM product_images WHERE id = ? AND product_id = ?`, imageID, productID); err != nil {
		return "", err
	}
	if primary {
		_, err = tx.Exec(`UPDATE product_images SET is_primary = 1 WHERE id = (SELECT id FROM product_images WHERE product_id = ? ORDER BY sort_order, id LIMIT 1)`, productID)
		if err != nil {
			return "", err
		}
	}
	var stillUsed int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM product_images WHERE file_path = ?`, path).Scan(&stillUsed); err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	if stillUsed == 0 {
		return path, nil
	}
	return "", nil
}

// SetPrimaryImage marks one image as primary.
func (s *Store) SetPrimaryImage(productID, imageID int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var n int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM product_images WHERE id = ? AND product_id = ?`, imageID, productID).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	if _, err := tx.Exec(`UPDATE product_images SET is_primary = 0 WHERE product_id = ?`, productID); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE product_images SET is_primary = 1 WHERE id = ? AND product_id = ?`, imageID, productID); err != nil {
		return err
	}
	return tx.Commit()
}

// MoveImage swaps an image with its previous (-1) or next (+1) sibling.
func (s *Store) MoveImage(productID, imageID int64, dir int) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	type row struct {
		id    int64
		order int
	}
	rows, err := tx.Query(`SELECT id, sort_order FROM product_images WHERE product_id = ? ORDER BY sort_order, id`, productID)
	if err != nil {
		return err
	}
	var list []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.id, &r.order); err != nil {
			rows.Close()
			return err
		}
		list = append(list, r)
	}
	rows.Close()
	idx := -1
	for i, r := range list {
		if r.id == imageID {
			idx = i
			break
		}
	}
	if idx < 0 {
		return ErrNotFound
	}
	j := idx + dir
	if j < 0 || j >= len(list) {
		return nil
	}
	list[idx], list[j] = list[j], list[idx]
	for i, r := range list {
		if _, err := tx.Exec(`UPDATE product_images SET sort_order = ? WHERE id = ?`, i, r.id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// UpdateImageAlt updates the alt text of an image.
func (s *Store) UpdateImageAlt(productID, imageID int64, alt string) error {
	res, err := s.db.Exec(`UPDATE product_images SET alt_text = ? WHERE id = ? AND product_id = ?`, alt, imageID, productID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// TouchProduct sets updated_at for a product (used after image changes).
func (s *Store) TouchProduct(productID int64) {
	_, _ = s.db.Exec(`UPDATE products SET updated_at = ? WHERE id = ?`, nowUTC(), productID)
}

// touchUpdated is kept as an internal alias.
func (s *Store) touchUpdated(productID int64) { s.TouchProduct(productID) }

// ParseNullableID parses an optional positive integer form field.
func ParseNullableID(s string) *int64 {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	var n int64
	if _, err := fmt.Sscanf(s, "%d", &n); err != nil || n <= 0 {
		return nil
	}
	return &n
}

// NowUTCString returns the current UTC timestamp in SQLite format.
func NowUTCString() string { return time.Now().UTC().Format("2006-01-02 15:04:05") }
