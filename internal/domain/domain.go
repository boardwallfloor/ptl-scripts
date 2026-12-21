// Package domain holds catalog business rules shared by handlers, templates,
// the redirect tracker, import/export and the seed command.
package domain

import (
	"fmt"
	"net/url"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"citytop/internal/store"
)

const (
	BrandPlaceholder = "TOKO"
)

// StockLabel returns the PRD-mandated Indonesian badge label for a stock state.
func StockLabel(status string) string {
	switch status {
	case store.StockReady:
		return "Ready Stock"
	case store.StockPreorder:
		return "Pre-Order"
	default:
		return "Habis / Out of Stock"
	}
}

// StockClass returns the CSS class for a stock badge.
func StockClass(status string) string {
	switch status {
	case store.StockReady:
		return "badge--ready"
	case store.StockPreorder:
		return "badge--preorder"
	default:
		return "badge--out"
	}
}

// NormalizeStock accepts UI/CSV aliases and returns the canonical stock value.
func NormalizeStock(v string) (string, bool) {
	s := strings.ToLower(strings.TrimSpace(v))
	s = strings.NewReplacer("_", "", "-", "", " ", "").Replace(s)
	switch s {
	case "ready", "readystock", "instock", "tersedia", "ada":
		return store.StockReady, true
	case "preorder", "po":
		return store.StockPreorder, true
	case "out", "outofstock", "habis", "habis/outofstock", "kosong":
		return store.StockOut, true
	}
	return "", false
}

// AvailabilitySchema maps a stock state to schema.org availability.
func AvailabilitySchema(status string) string {
	switch status {
	case store.StockReady:
		return "https://schema.org/InStock"
	case store.StockPreorder:
		return "https://schema.org/PreOrder"
	default:
		return "https://schema.org/OutOfStock"
	}
}

// NormalizeSource whitelists attribution sources like qr, wa, katalog, home, related.
func NormalizeSource(src string) string {
	s := strings.ToLower(strings.TrimSpace(src))
	if s == "" || len(s) > 24 {
		return "direct"
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_' || r == '-') {
			return "direct"
		}
	}
	return s
}

// CleanPhone keeps only digits (wa.me requires international format without +).
func CleanPhone(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// WAConfig carries the data needed to build WhatsApp links.
type WAConfig struct {
	Number   string
	Brand    string
	Greeting string
	BaseURL  string
}

// EffectiveStock returns the stock that applies for a variant (nil = product default).
func EffectiveStock(p *store.Product, v *store.Variant) string {
	if v != nil {
		return v.StockStatus
	}
	return p.StockStatus
}

// WAMessage builds the pre-filled WhatsApp message for order or availability flows.
func WAMessage(cfg WAConfig, p store.Product, v *store.Variant, src string) string {
	stock := EffectiveStock(&p, v)
	now, _, _ := p.PriceFor(v)
	ask := stock == store.StockOut
	first := cfg.Greeting
	if strings.TrimSpace(first) == "" {
		first = "Halo " + cfg.Brand + ", saya ingin memesan produk berikut:"
	}
	if ask {
		first = fmt.Sprintf("Halo %s, saya ingin bertanya ketersediaan produk berikut:", cfg.Brand)
	}
	lines := []string{first, "", "• Produk: " + p.Name}
	if v != nil {
		lines = append(lines, "• Varian: "+v.Label)
	}
	sku := p.SKU
	if v != nil {
		sku = v.SKU
	}
	lines = append(lines,
		"• SKU: "+sku,
		"• Harga: "+FormatIDR(now),
		"• Status: "+StockLabel(stock),
		"• Link: "+cfg.BaseURL+"/p/"+p.Slug+"?src="+NormalizeSource(src),
	)
	return strings.Join(lines, "\n")
}

// WAURL returns a wa.me deep link with the pre-filled message.
func WAURL(cfg WAConfig, p store.Product, v *store.Variant, src string) string {
	num := CleanPhone(cfg.Number)
	return "https://wa.me/" + num + "?text=" + url.QueryEscape(WAMessage(cfg, p, v, src))
}

// GenericWAURL returns a wa.me link with a general question.
func GenericWAURL(cfg WAConfig, text string) string {
	if strings.TrimSpace(text) == "" {
		text = "Halo " + cfg.Brand + ", saya ingin bertanya tentang produk di katalog Anda."
	}
	return "https://wa.me/" + CleanPhone(cfg.Number) + "?text=" + url.QueryEscape(text)
}

// FormatIDR formats integer rupiah as Rp1.234.567.
func FormatIDR(n int64) string {
	neg := n < 0
	if neg {
		n = -n
	}
	s := fmt.Sprintf("%d", n)
	var out []byte
	for i, c := range []byte(s) {
		if i > 0 && (len(s)-i)%3 == 0 {
			out = append(out, '.')
		}
		out = append(out, c)
	}
	if neg {
		return "-Rp" + string(out)
	}
	return "Rp" + string(out)
}

// Slugify converts a title into a lowercase ASCII kebab-case slug (max 80 chars).
func Slugify(s string) string {
	// Decompose accented characters and drop combining marks.
	decomposed := norm.NFD.String(s)
	var ascii strings.Builder
	for _, r := range decomposed {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		ascii.WriteRune(r)
	}
	lower := strings.ToLower(ascii.String())
	var b strings.Builder
	lastDash := false
	for _, r := range lower {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			lastDash = false
		} else if !lastDash && b.Len() > 0 {
			b.WriteByte('-')
			lastDash = true
		}
	}
	slug := strings.Trim(b.String(), "-")
	if len(slug) > 80 {
		slug = strings.Trim(slug[:80], "-")
	}
	if slug == "" {
		slug = "produk"
	}
	return slug
}

// Truncate shortens a string to max runes, appending an ellipsis when cut.
func Truncate(s string, max int) string {
	s = strings.TrimSpace(strings.Join(strings.Fields(s), " "))
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	if max <= 1 {
		return string(r[:max])
	}
	return strings.TrimSpace(string(r[:max-1])) + "…"
}

// Excerpt returns a meta-description friendly truncation.
func Excerpt(s string, max int) string {
	s = strings.TrimSpace(strings.Join(strings.Fields(s), " "))
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	cut := string(r[:max])
	if i := strings.LastIndexAny(cut, " ,.;"); i > max/2 {
		cut = cut[:i]
	}
	return strings.TrimRight(cut, " ,.;") + "…"
}

// ValidShopeeURL accepts only http(s) absolute URLs (empty is allowed = hidden CTA).
func ValidShopeeURL(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", true
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return "", false
	}
	return raw, true
}
