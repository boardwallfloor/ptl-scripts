package domain

import (
	"strings"
	"testing"

	"citytop/internal/store"
)

func TestFormatIDR(t *testing.T) {
	cases := map[int64]string{0: "Rp0", 999: "Rp999", 1000: "Rp1.000", 99000: "Rp99.000", 1234567: "Rp1.234.567", -5000: "-Rp5.000"}
	for in, want := range cases {
		if got := FormatIDR(in); got != want {
			t.Errorf("FormatIDR(%d) = %q, want %q", in, got, want)
		}
	}
}

func TestSlugify(t *testing.T) {
	cases := map[string]string{
		"Botol Minum Termos 500 ml": "botol-minum-termos-500-ml",
		"  Halo   Dunia!! ":         "halo-dunia",
		"Café Crème 2x":             "cafe-creme-2x",
		"":                          "produk",
		"!!!":                       "produk",
		strings.Repeat("a", 100):    strings.Repeat("a", 80),
	}
	for in, want := range cases {
		if got := Slugify(in); got != want {
			t.Errorf("Slugify(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestNormalizeStock(t *testing.T) {
	good := map[string]string{
		"ready": store.StockReady, "Ready Stock": store.StockReady, "in_stock": store.StockReady,
		"preorder": store.StockPreorder, "Pre-Order": store.StockPreorder, "PO": store.StockPreorder,
		"out": store.StockOut, "Habis / Out of Stock": store.StockOut, "HABIS": store.StockOut,
	}
	for in, want := range good {
		if got, ok := NormalizeStock(in); !ok || got != want {
			t.Errorf("NormalizeStock(%q) = %q,%v want %q", in, got, ok, want)
		}
	}
	for _, bad := range []string{"", "draft", "unknown"} {
		if _, ok := NormalizeStock(bad); ok {
			t.Errorf("NormalizeStock(%q) should fail", bad)
		}
	}
}

func TestNormalizeSource(t *testing.T) {
	if got := NormalizeSource("QR"); got != "qr" {
		t.Errorf("QR → %q", got)
	}
	if got := NormalizeSource("katalog"); got != "katalog" {
		t.Errorf("katalog → %q", got)
	}
	for _, bad := range []string{"", "a b", "<script>", strings.Repeat("x", 30)} {
		if got := NormalizeSource(bad); got != "direct" {
			t.Errorf("NormalizeSource(%q) = %q, want direct", bad, got)
		}
	}
}

func ptr(v int64) *int64 { return &v }

func TestWAMessageAndURL(t *testing.T) {
	cfg := WAConfig{Number: "+62 812-3456-7890", Brand: "TOKO", Greeting: "Halo TOKO, saya ingin memesan produk berikut:", BaseURL: "https://contoh.id"}
	p := store.Product{
		Name: "Botol Minum", Slug: "botol-minum", SKU: "TKO-001", PriceIDR: 129000, PromoPriceIDR: ptr(99000), StockStatus: store.StockReady,
		Variants: []store.Variant{
			{ID: 1, Label: "Hitam", SKU: "TKO-001-HTM", StockStatus: store.StockReady},
			{ID: 2, Label: "Hijau", SKU: "TKO-001-HJT", PriceOverrideIDR: ptr(150000), StockStatus: store.StockOut},
		},
	}

	// Default variant (order template)
	msg := WAMessage(cfg, p, &p.Variants[0], "wa")
	for _, want := range []string{
		"Halo TOKO, saya ingin memesan produk berikut:",
		"• Produk: Botol Minum", "• Varian: Hitam", "• SKU: TKO-001-HTM",
		"• Harga: Rp99.000", "• Status: Ready Stock", "• Link: https://contoh.id/p/botol-minum?src=wa",
	} {
		if !strings.Contains(msg, want) {
			t.Errorf("order message missing %q\n%s", want, msg)
		}
	}

	// Out-of-stock variant: availability question, override price, no variant-free fallback
	msgOOS := WAMessage(cfg, p, &p.Variants[1], "qr")
	for _, want := range []string{
		"Halo TOKO, saya ingin bertanya ketersediaan produk berikut:",
		"• Varian: Hijau", "• SKU: TKO-001-HJT", "• Harga: Rp150.000",
		"• Status: Habis / Out of Stock", "?src=qr",
	} {
		if !strings.Contains(msgOOS, want) {
			t.Errorf("availability message missing %q\n%s", want, msgOOS)
		}
	}

	// No variant: base SKU, no "Varian" line
	msgBase := WAMessage(cfg, p, nil, "katalog")
	if strings.Contains(msgBase, "• Varian:") || !strings.Contains(msgBase, "• SKU: TKO-001") {
		t.Errorf("base message wrong:\n%s", msgBase)
	}

	u := WAURL(cfg, p, &p.Variants[0], "wa")
	if !strings.HasPrefix(u, "https://wa.me/6281234567890?text=") {
		t.Errorf("WAURL = %q", u)
	}
	if strings.Contains(u, " ") {
		t.Errorf("WAURL must be URL-encoded: %q", u)
	}
}

func TestValidShopeeURL(t *testing.T) {
	if _, ok := ValidShopeeURL(""); !ok {
		t.Error("empty should be valid (hidden CTA)")
	}
	if _, ok := ValidShopeeURL("https://shopee.co.id/x"); !ok {
		t.Error("https should be valid")
	}
	for _, bad := range []string{"javascript:alert(1)", "ftp://x", "shopee.co.id/x", "//evil"} {
		if _, ok := ValidShopeeURL(bad); ok {
			t.Errorf("%q should be rejected", bad)
		}
	}
}

func TestExcerptAndTruncate(t *testing.T) {
	long := strings.Repeat("kata ", 80)
	if got := Excerpt(long, 160); len([]rune(got)) > 161 {
		t.Errorf("excerpt too long: %d", len([]rune(got)))
	}
	if got := Truncate("halo dunia", 5); !strings.HasPrefix(got, "halo") || !strings.HasSuffix(got, "…") {
		t.Errorf("truncate = %q", got)
	}
}
