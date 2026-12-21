package store

import (
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// ImportRow is one parsed spreadsheet row (all values kept as strings).
type ImportRow struct {
	Row          int               `json:"row"`
	Present      map[string]bool   `json:"present"`
	SKU          string            `json:"sku"`
	ParentSKU    string            `json:"parent_sku"`
	VariantLabel string            `json:"variant_label"`
	Name         string            `json:"name"`
	Category     string            `json:"category"`
	PriceIDR     string            `json:"price_idr"`
	PromoPrice   string            `json:"promo_price_idr"`
	StockStatus  string            `json:"stock_status"`
	ShopeeURL    string            `json:"shopee_url"`
	IsPublished  string            `json:"is_published"`
	IsFeatured   string            `json:"is_featured"`
	Summary      string            `json:"summary"`
	Description  string            `json:"description"`
	SEOTitle     string            `json:"seo_title"`
	SEODesc      string            `json:"seo_description"`
	Raw          map[string]string `json:"-"`
}

// ImportResult describes what happened (or would happen) to one row.
type ImportResult struct {
	Row       int    `json:"row"`
	SKU       string `json:"sku"`
	ParentSKU string `json:"parent_sku"`
	Kind      string `json:"kind"`   // Produk | Varian
	Action    string `json:"action"` // update | unchanged | skip | error
	Message   string `json:"message"`
}

type importPlan struct {
	sets      []string
	args      []any
	productID int64
	variantID int64
	deriveFor int64
	action    string
	message   string
}

func importMoney(s string) (int64, bool) {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		} else if r == '.' || r == ',' || r == ' ' || r == 'R' || r == 'r' || r == 'p' || r == 'P' {
			continue
		} else {
			return 0, false
		}
	}
	if b.Len() == 0 {
		return 0, false
	}
	n, err := strconv.ParseInt(b.String(), 10, 64)
	if err != nil {
		return 0, false
	}
	return n, true
}

func importStock(s string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "ready", "ready stock", "ready_stock", "in stock", "instock":
		return StockReady, true
	case "preorder", "pre-order", "pre_order", "pre order", "po":
		return StockPreorder, true
	case "out", "out of stock", "out_of_stock", "habis", "habis / out of stock", "habis/out of stock":
		return StockOut, true
	}
	return "", false
}

func importBool(s string) (bool, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "1", "true", "ya", "yes", "y":
		return true, true
	case "0", "false", "tidak", "no", "n":
		return false, true
	}
	return false, false
}

func validHTTPURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != ""
}

// PreviewImport classifies every row without writing anything.
func (s *Store) PreviewImport(rows []ImportRow) []ImportResult {
	out := make([]ImportResult, 0, len(rows))
	for _, row := range rows {
		plan, res := planImportRow(s.db, row)
		if plan.action == "update" {
			res.Action = "update"
			res.Message = plan.message
		}
		out = append(out, res)
	}
	return out
}

// ApplyImport re-validates and applies all valid rows inside one transaction.
func (s *Store) ApplyImport(rows []ImportRow) ([]ImportResult, int, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, 0, err
	}
	defer tx.Rollback()
	out := make([]ImportResult, 0, len(rows))
	applied := 0
	now := nowUTC()
	for _, row := range rows {
		plan, res := planImportRow(tx, row)
		if plan.action != "update" {
			out = append(out, res)
			continue
		}
		if len(plan.sets) > 0 {
			args := append(append([]any{}, plan.args...), now)
			var q string
			if plan.productID > 0 {
				q = `UPDATE products SET ` + strings.Join(plan.sets, ", ") + `, updated_at = ? WHERE id = ?`
				args = append(args, plan.productID)
			} else {
				q = `UPDATE product_variants SET ` + strings.Join(plan.sets, ", ") + ` WHERE id = ?`
				// variants have no updated_at column; drop the extra now arg
				args = append(append([]any{}, plan.args...), plan.variantID)
			}
			if _, err := tx.Exec(q, args...); err != nil {
				res.Action = "error"
				res.Message = "Gagal menyimpan: " + err.Error()
				out = append(out, res)
				continue
			}
		}
		if plan.deriveFor > 0 {
			if err := deriveProductStock(tx, plan.deriveFor); err != nil {
				res.Action = "error"
				res.Message = "Gagal menghitung stok: " + err.Error()
				out = append(out, res)
				continue
			}
		}
		res.Action = "update"
		res.Message = plan.message
		out = append(out, res)
		applied++
	}
	if err := tx.Commit(); err != nil {
		return nil, 0, err
	}
	return out, applied, nil
}

func planImportRow(q dbtx, row ImportRow) (importPlan, ImportResult) {
	plan := importPlan{}
	sku := strings.ToUpper(strings.TrimSpace(row.SKU))
	parent := strings.ToUpper(strings.TrimSpace(row.ParentSKU))
	res := ImportResult{Row: row.Row, SKU: sku, ParentSKU: parent, Kind: "Produk"}

	if parent != "" {
		res.Kind = "Varian"
		var productID int64
		err := q.QueryRow(`SELECT id FROM products WHERE sku = ? COLLATE NOCASE`, parent).Scan(&productID)
		if errors.Is(err, sql.ErrNoRows) {
			res.Action, res.Message = "skip", "Produk induk (parent_sku "+parent+") tidak ditemukan — dilewati"
			return plan, res
		}
		if err != nil {
			res.Action, res.Message = "error", err.Error()
			return plan, res
		}
		var vID, actualParent int64
		var label, vStock string
		var override sql.NullInt64
		err = q.QueryRow(`SELECT id, product_id, label, price_override_idr, stock_status FROM product_variants WHERE sku = ? COLLATE NOCASE`, sku).
			Scan(&vID, &actualParent, &label, &override, &vStock)
		if errors.Is(err, sql.ErrNoRows) {
			res.Action, res.Message = "skip", "SKU varian tidak ditemukan — dilewati"
			return plan, res
		}
		if err != nil {
			res.Action, res.Message = "error", err.Error()
			return plan, res
		}
		if actualParent != productID {
			res.Action, res.Message = "error", fmt.Sprintf("SKU varian %s bukan milik produk induk %s", sku, parent)
			return plan, res
		}
		var changed []string
		if row.Present["variant_label"] {
			if nl := strings.TrimSpace(row.VariantLabel); nl != "" && nl != label {
				plan.sets = append(plan.sets, "label = ?")
				plan.args = append(plan.args, nl)
				changed = append(changed, "label")
			}
		}
		if row.Present["price_idr"] {
			raw := strings.TrimSpace(row.PriceIDR)
			if raw == "" {
				if override.Valid {
					plan.sets = append(plan.sets, "price_override_idr = NULL")
					changed = append(changed, "harga varian (dihapus)")
				}
			} else {
				n, ok := importMoney(raw)
				if !ok || n <= 0 {
					res.Action, res.Message = "error", "price_idr varian tidak valid: "+raw
					return plan, res
				}
				if !override.Valid || override.Int64 != n {
					plan.sets = append(plan.sets, "price_override_idr = ?")
					plan.args = append(plan.args, n)
					changed = append(changed, "harga varian")
				}
			}
		}
		if row.Present["stock_status"] {
			if raw := strings.TrimSpace(row.StockStatus); raw != "" {
				st, ok := importStock(raw)
				if !ok {
					res.Action, res.Message = "error", "stock_status varian tidak valid: "+raw
					return plan, res
				}
				if st != vStock {
					plan.sets = append(plan.sets, "stock_status = ?")
					plan.args = append(plan.args, st)
					changed = append(changed, "stok varian")
				}
			}
		}
		plan.variantID = vID
		plan.deriveFor = productID
		if len(changed) == 0 {
			res.Action, res.Message = "unchanged", "Tidak ada perubahan"
			return plan, res
		}
		plan.action = "update"
		plan.message = "Perubahan: " + strings.Join(changed, ", ")
		return plan, res
	}

	// Product row -----------------------------------------------------------
	if sku == "" {
		res.Action, res.Message = "error", "SKU kosong"
		return plan, res
	}
	var pID, price int64
	var promo sql.NullInt64
	var stock, shopeeURL, name, summary, description, seoTitle, seoDesc string
	var published, featured bool
	err := q.QueryRow(`SELECT id, price_idr, promo_price_idr, stock_status, shopee_url, name, summary, description, seo_title, seo_description, is_published, is_featured
		FROM products WHERE sku = ? COLLATE NOCASE`, sku).
		Scan(&pID, &price, &promo, &stock, &shopeeURL, &name, &summary, &description, &seoTitle, &seoDesc, &published, &featured)
	if errors.Is(err, sql.ErrNoRows) {
		res.Action, res.Message = "skip", "SKU produk tidak ditemukan — dilewati (buat produk baru lewat admin)"
		return plan, res
	}
	if err != nil {
		res.Action, res.Message = "error", err.Error()
		return plan, res
	}
	var changed []string
	newPrice := price
	if row.Present["price_idr"] && strings.TrimSpace(row.PriceIDR) != "" {
		n, ok := importMoney(row.PriceIDR)
		if !ok || n <= 0 {
			res.Action, res.Message = "error", "price_idr tidak valid: "+row.PriceIDR
			return plan, res
		}
		newPrice = n
		if n != price {
			plan.sets = append(plan.sets, "price_idr = ?")
			plan.args = append(plan.args, n)
			changed = append(changed, "harga")
		}
	}
	if row.Present["promo_price_idr"] {
		raw := strings.TrimSpace(row.PromoPrice)
		if raw == "" {
			if promo.Valid {
				plan.sets = append(plan.sets, "promo_price_idr = NULL")
				changed = append(changed, "harga promo (dihapus)")
			}
		} else {
			n, ok := importMoney(raw)
			if !ok || n <= 0 {
				res.Action, res.Message = "error", "promo_price_idr tidak valid: "+raw
				return plan, res
			}
			if n >= newPrice {
				res.Action, res.Message = "error", fmt.Sprintf("promo_price_idr (%d) harus lebih kecil dari price_idr (%d)", n, newPrice)
				return plan, res
			}
			if !promo.Valid || promo.Int64 != n {
				plan.sets = append(plan.sets, "promo_price_idr = ?")
				plan.args = append(plan.args, n)
				changed = append(changed, "harga promo")
			}
		}
	}
	if row.Present["stock_status"] && strings.TrimSpace(row.StockStatus) != "" {
		st, ok := importStock(row.StockStatus)
		if !ok {
			res.Action, res.Message = "error", "stock_status tidak valid: "+row.StockStatus
			return plan, res
		}
		var variantCount int
		if err := q.QueryRow(`SELECT COUNT(*) FROM product_variants WHERE product_id = ?`, pID).Scan(&variantCount); err != nil {
			res.Action, res.Message = "error", err.Error()
			return plan, res
		}
		if variantCount > 0 {
			// Product stock is derived from variants; product-level stock rows are ignored for such products.
		} else if st != stock {
			plan.sets = append(plan.sets, "stock_status = ?")
			plan.args = append(plan.args, st)
			changed = append(changed, "stok")
		}
	}
	if row.Present["shopee_url"] {
		raw := strings.TrimSpace(row.ShopeeURL)
		if raw != "" && !validHTTPURL(raw) {
			res.Action, res.Message = "error", "shopee_url tidak valid (harus http/https): "+raw
			return plan, res
		}
		if raw != shopeeURL {
			plan.sets = append(plan.sets, "shopee_url = ?")
			plan.args = append(plan.args, raw)
			changed = append(changed, "link marketplace")
		}
	}
	textUpdates := []struct {
		col, label, present, val, cur string
	}{
		{"name", "nama", "name", row.Name, name},
		{"summary", "ringkasan", "summary", row.Summary, summary},
		{"description", "deskripsi", "description", row.Description, description},
		{"seo_title", "SEO judul", "seo_title", row.SEOTitle, seoTitle},
		{"seo_description", "SEO deskripsi", "seo_description", row.SEODesc, seoDesc},
	}
	for _, tu := range textUpdates {
		if !row.Present[tu.present] {
			continue
		}
		v := strings.TrimSpace(tu.val)
		if v == "" || v == tu.cur {
			continue
		}
		plan.sets = append(plan.sets, tu.col+" = ?")
		plan.args = append(plan.args, v)
		changed = append(changed, tu.label)
	}
	if row.Present["is_published"] && strings.TrimSpace(row.IsPublished) != "" {
		b, ok := importBool(row.IsPublished)
		if !ok {
			res.Action, res.Message = "error", "is_published tidak valid: "+row.IsPublished
			return plan, res
		}
		if b != published {
			plan.sets = append(plan.sets, "is_published = ?")
			plan.args = append(plan.args, b)
			if b {
				plan.sets = append(plan.sets, "published_at = COALESCE(published_at, datetime('now'))")
			}
			changed = append(changed, "status tayang")
		}
	}
	if row.Present["is_featured"] && strings.TrimSpace(row.IsFeatured) != "" {
		b, ok := importBool(row.IsFeatured)
		if !ok {
			res.Action, res.Message = "error", "is_featured tidak valid: "+row.IsFeatured
			return plan, res
		}
		if b != featured {
			plan.sets = append(plan.sets, "is_featured = ?")
			plan.args = append(plan.args, b)
			changed = append(changed, "unggulan")
		}
	}
	plan.productID = pID
	if len(changed) == 0 {
		res.Action, res.Message = "unchanged", "Tidak ada perubahan"
		return plan, res
	}
	plan.action = "update"
	plan.message = "Perubahan: " + strings.Join(changed, ", ")
	return plan, res
}
