package admin

import (
	"bytes"
	"encoding/base64"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/xuri/excelize/v2"

	"citytop/internal/store"
)

// importColumns is the canonical flat format shared by CSV and XLSX.
var importColumns = []string{
	"sku", "parent_sku", "variant_label", "name", "category", "price_idr", "promo_price_idr",
	"stock_status", "shopee_url", "is_published", "is_featured", "summary", "description",
	"seo_title", "seo_description",
}

const (
	maxImportFileBytes = 5 << 20
	maxImportRows      = 5000
)

func importHeader() []string { return importColumns }

func exportRecords(products []store.Product) [][]string {
	recs := [][]string{importHeader()}
	for _, p := range products {
		promo := ""
		if p.PromoPriceIDR != nil {
			promo = strconv.FormatInt(*p.PromoPriceIDR, 10)
		}
		recs = append(recs, []string{
			p.SKU, "", "", p.Name, p.CategoryName, strconv.FormatInt(p.PriceIDR, 10), promo,
			p.StockStatus, p.ShopeeURL, bool01(p.IsPublished), bool01(p.IsFeatured),
			p.Summary, p.Description, p.SEOTitle, p.SEODescription,
		})
		for _, v := range p.Variants {
			override := ""
			if v.PriceOverrideIDR != nil {
				override = strconv.FormatInt(*v.PriceOverrideIDR, 10)
			}
			// Variant rows: sku = variant SKU, parent_sku = product SKU, price_idr = price override (blank = none).
			recs = append(recs, []string{v.SKU, p.SKU, v.Label, "", "", override, "", v.StockStatus, "", "", "", "", "", "", ""})
		}
	}
	return recs
}

func bool01(b bool) string {
	if b {
		return "1"
	}
	return "0"
}

// ExportCSV handles GET /admin/ekspor.csv.
func (h *Handler) ExportCSV(w http.ResponseWriter, r *http.Request) {
	products, err := h.Store.AllProductsForExport()
	if err != nil {
		h.adminError(w, err)
		return
	}
	var buf bytes.Buffer
	buf.WriteString("\xEF\xBB\xBF") // UTF-8 BOM so Excel detects encoding
	cw := csv.NewWriter(&buf)
	if err := cw.WriteAll(exportRecords(products)); err != nil {
		h.adminError(w, err)
		return
	}
	filename := fmt.Sprintf("katalog-produk-%s.csv", time.Now().In(store.Jakarta).Format("20060102"))
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+filename+`"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(buf.Bytes())
}

// ExportXLSX handles GET /admin/ekspor.xlsx.
func (h *Handler) ExportXLSX(w http.ResponseWriter, r *http.Request) {
	products, err := h.Store.AllProductsForExport()
	if err != nil {
		h.adminError(w, err)
		return
	}
	f := excelize.NewFile()
	defer f.Close()
	const sheet = "Products"
	def := f.GetSheetName(0)
	_ = f.SetSheetName(def, sheet)
	recs := exportRecords(products)
	headStyle, _ := f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true}, Fill: excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"FFCD11"}}})
	wrapStyle, _ := f.NewStyle(&excelize.Style{Alignment: &excelize.Alignment{WrapText: true, Vertical: "top"}})
	for ri, rec := range recs {
		row := ri + 1
		for ci, val := range rec {
			cell, _ := excelize.CoordinatesToCellName(ci+1, row)
			if err := f.SetCellStr(sheet, cell, val); err != nil {
				h.adminError(w, err)
				return
			}
			if row > 1 && ci >= 11 {
				_ = f.SetCellStyle(sheet, cell, cell, wrapStyle)
			}
		}
	}
	lastCol, _ := excelize.ColumnNumberToName(len(importColumns))
	_ = f.SetCellStyle(sheet, "A1", lastCol+"1", headStyle)
	widths := []float64{16, 16, 16, 30, 20, 12, 14, 14, 34, 10, 10, 40, 50, 30, 30}
	for i, w := range widths {
		col, _ := excelize.ColumnNumberToName(i + 1)
		_ = f.SetColWidth(sheet, col, col, w)
	}
	_ = f.SetPanes(sheet, &excelize.Panes{Freeze: true, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft"})
	buf, err := f.WriteToBuffer()
	if err != nil {
		h.adminError(w, err)
		return
	}
	filename := fmt.Sprintf("katalog-produk-%s.xlsx", time.Now().In(store.Jakarta).Format("20060102"))
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", `attachment; filename="`+filename+`"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(buf.Bytes())
}

// ImportPage renders GET /admin/impor-ekspor.
func (h *Handler) ImportPage(w http.ResponseWriter, r *http.Request) {
	data := h.base(r, "impor", "Impor / Ekspor")
	data["Columns"] = importColumns
	h.render(w, r, http.StatusOK, "admin_import_page", data)
}

// rowsToImportRows maps a header + data rows to ImportRow values.
func rowsToImportRows(table [][]string) ([]store.ImportRow, error) {
	if len(table) == 0 {
		return nil, errors.New("Berkas kosong — baris pertama harus berisi nama kolom")
	}
	idx := map[string]int{}
	for i, hcell := range table[0] {
		key := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(hcell, "\ufeff")))
		if key != "" {
			idx[key] = i
		}
	}
	if _, ok := idx["sku"]; !ok {
		return nil, errors.New("kolom wajib 'sku' tidak ditemukan di baris pertama")
	}
	known := map[string]bool{}
	for _, c := range importColumns {
		known[c] = true
	}
	get := func(rec []string, col string) string {
		i, ok := idx[col]
		if !ok || i >= len(rec) {
			return ""
		}
		return strings.TrimSpace(rec[i])
	}
	var out []store.ImportRow
	for ri := 1; ri < len(table); ri++ {
		rec := table[ri]
		empty := true
		for _, v := range rec {
			if strings.TrimSpace(v) != "" {
				empty = false
				break
			}
		}
		if empty {
			continue
		}
		present := map[string]bool{}
		for col := range idx {
			if known[col] {
				present[col] = true
			}
		}
		out = append(out, store.ImportRow{
			Row: ri + 1, Present: present,
			SKU: get(rec, "sku"), ParentSKU: get(rec, "parent_sku"), VariantLabel: get(rec, "variant_label"),
			Name: get(rec, "name"), Category: get(rec, "category"), PriceIDR: get(rec, "price_idr"),
			PromoPrice: get(rec, "promo_price_idr"), StockStatus: get(rec, "stock_status"),
			ShopeeURL: get(rec, "shopee_url"), IsPublished: get(rec, "is_published"), IsFeatured: get(rec, "is_featured"),
			Summary: get(rec, "summary"), Description: get(rec, "description"), SEOTitle: get(rec, "seo_title"), SEODesc: get(rec, "seo_description"),
		})
		if len(out) > maxImportRows {
			return nil, fmt.Errorf("jumlah baris melebihi batas %d baris", maxImportRows)
		}
	}
	if len(out) == 0 {
		return nil, errors.New("tidak ada baris data untuk diimpor")
	}
	return out, nil
}

func parseImportTable(filename string, data []byte) ([][]string, error) {
	switch strings.ToLower(filepath.Ext(filename)) {
	case ".csv", ".txt":
		cr := csv.NewReader(bytes.NewReader(data))
		cr.FieldsPerRecord = -1
		cr.TrimLeadingSpace = true
		table, err := cr.ReadAll()
		if err != nil {
			return nil, errors.New("CSV tidak dapat dibaca. Pastikan format dan pemisah kolom benar.")
		}
		return table, nil
	case ".xlsx":
		f, err := excelize.OpenReader(bytes.NewReader(data))
		if err != nil {
			return nil, errors.New("XLSX tidak dapat dibaca. Pastikan berkas Excel valid.")
		}
		defer f.Close()
		name := f.GetSheetName(0)
		if name == "" {
			return nil, errors.New("Berkas XLSX tidak memiliki sheet.")
		}
		rows, err := f.GetRows(name)
		if err != nil {
			return nil, errors.New("Gagal membaca sheet XLSX.")
		}
		return rows, nil
	default:
		return nil, errors.New("Format berkas harus .csv atau .xlsx.")
	}
}

// importResultVM wraps a result with a badge class for the template.
type importResultVM struct {
	store.ImportResult
	BadgeClass string
}

func importResultVMs(results []store.ImportResult) []importResultVM {
	out := make([]importResultVM, 0, len(results))
	for _, r := range results {
		cls := "imp--skip"
		switch r.Action {
		case "update":
			cls = "imp--update"
		case "unchanged":
			cls = "imp--unchanged"
		case "error":
			cls = "imp--error"
		}
		out = append(out, importResultVM{ImportResult: r, BadgeClass: cls})
	}
	return out
}

// Label returns the Indonesian action label shown in preview/result tables.
func (r importResultVM) Label() string { return importActionLabel(r.Action) }

func importActionLabel(a string) string {
	switch a {
	case "update":
		return "Diperbarui"
	case "unchanged":
		return "Tetap"
	case "skip":
		return "Dilewati"
	case "error":
		return "Gagal"
	}
	return a
}

// ImportUpload handles POST /admin/impor — parses the file and shows a dry-run preview.
func (h *Handler) ImportUpload(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxImportFileBytes+1<<20)
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		h.redirectMsg(w, r, "/admin/impor-ekspor", "", "Unggah gagal: berkas terlalu besar (maks 5 MB) atau format tidak valid.")
		return
	}
	file, hdr, err := r.FormFile("file")
	if err != nil {
		h.redirectMsg(w, r, "/admin/impor-ekspor", "", "Pilih berkas CSV atau XLSX terlebih dahulu.")
		return
	}
	defer file.Close()
	if hdr.Size > maxImportFileBytes {
		h.redirectMsg(w, r, "/admin/impor-ekspor", "", "Ukuran berkas melebihi batas 5 MB.")
		return
	}
	data, err := io.ReadAll(io.LimitReader(file, maxImportFileBytes+1))
	if err != nil || len(data) > maxImportFileBytes {
		h.redirectMsg(w, r, "/admin/impor-ekspor", "", "Berkas tidak dapat dibaca atau melebihi 5 MB.")
		return
	}
	table, err := parseImportTable(hdr.Filename, data)
	if err != nil {
		h.Log.Warn("admin: import file rejected", "filename", hdr.Filename, "err", err)
		h.redirectMsg(w, r, "/admin/impor-ekspor", "", err.Error())
		return
	}
	rows, err := rowsToImportRows(table)
	if err != nil {
		h.Log.Warn("admin: import rows rejected", "filename", hdr.Filename, "err", err)
		h.redirectMsg(w, r, "/admin/impor-ekspor", "", err.Error())
		return
	}
	results := importResultVMs(h.Store.PreviewImport(rows))
	var nUpdate, nUnchanged, nSkip, nError int
	for _, res := range results {
		switch res.Action {
		case "update":
			nUpdate++
		case "unchanged":
			nUnchanged++
		case "skip":
			nSkip++
		case "error":
			nError++
		}
	}
	payload, _ := json.Marshal(rows)
	encoded := base64.StdEncoding.EncodeToString(payload)
	data2 := h.base(r, "impor", "Pratinjau Impor")
	data2["Results"] = results
	data2["ActionLabel"] = map[string]string{"update": "Diperbarui", "unchanged": "Tetap", "skip": "Dilewati", "error": "Gagal"}
	data2["NUpdate"], data2["NUnchanged"], data2["NSkip"], data2["NError"] = nUpdate, nUnchanged, nSkip, nError
	data2["Filename"] = hdr.Filename
	data2["Payload"] = encoded
	data2["Total"] = len(results)
	h.render(w, r, http.StatusOK, "admin_import_preview_page", data2)
}

// ImportApply handles POST /admin/impor/terapkan — validates and applies the previewed rows.
func (h *Handler) ImportApply(w http.ResponseWriter, r *http.Request) {
	payload := r.PostFormValue("payload")
	if payload == "" || len(payload) > 12<<20 {
		h.redirectMsg(w, r, "/admin/impor-ekspor", "", "Data pratinjau tidak valid atau terlalu besar. Ulangi unggah.")
		return
	}
	raw, err := base64.StdEncoding.DecodeString(payload)
	if err != nil {
		h.redirectMsg(w, r, "/admin/impor-ekspor", "", "Data pratinjau rusak. Ulangi unggah.")
		return
	}
	var rows []store.ImportRow
	if err := json.Unmarshal(raw, &rows); err != nil || len(rows) == 0 || len(rows) > maxImportRows {
		h.redirectMsg(w, r, "/admin/impor-ekspor", "", "Data pratinjau tidak dapat dibaca. Ulangi unggah.")
		return
	}
	results, applied, err := h.Store.ApplyImport(rows)
	if err != nil {
		h.Log.Error("admin: apply import", "err", err)
		h.redirectMsg(w, r, "/admin/impor-ekspor", "", "Gagal menerapkan impor. Silakan coba lagi.")
		return
	}
	vms := importResultVMs(results)
	var nError, nSkip, nUnchanged int
	for _, res := range results {
		switch res.Action {
		case "error":
			nError++
		case "skip":
			nSkip++
		case "unchanged":
			nUnchanged++
		}
	}
	data := h.base(r, "impor", "Hasil Impor")
	data["Results"] = vms
	data["ActionLabel"] = map[string]string{"update": "Diperbarui", "unchanged": "Tetap", "skip": "Dilewati", "error": "Gagal"}
	data["Applied"], data["NError"], data["NSkip"], data["NUnchanged"], data["Total"] = applied, nError, nSkip, nUnchanged, len(results)
	data["Notice"] = fmt.Sprintf("Impor selesai: %d dari %d baris diperbarui.", applied, len(results))
	h.render(w, r, http.StatusOK, "admin_import_result_page", data)
}
