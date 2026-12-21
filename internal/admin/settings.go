package admin

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"citytop/internal/domain"
	"citytop/internal/store"
)

// Settings fields rendered by the settings template (key, label, type, help).
type SettingField struct {
	Key   string
	Label string
	Type  string // text | textarea | url | email
	Help  string
}

// SettingGroup groups related store settings.
type SettingGroup struct {
	Title  string
	Desc   string
	Fields []SettingField
}

var settingGroups = []SettingGroup{
	{
		Title: "Identitas Toko",
		Desc:  "Nama, kontak, dan lokasi yang tampil di header, footer, dan metadata SEO.",
		Fields: []SettingField{
			{"store_name", "Nama toko (brand)", "text", "Tampil di logo teks, judul halaman, dan pesan WhatsApp."},
			{"legal_name", "Nama badan usaha", "text", "Dipakai di footer dan data terstruktur (schema.org)."},
			{"tagline", "Tagline", "text", "Contoh: Katalog Produk Online."},
			{"city", "Kota", "text", "Contoh: Jakarta Selatan."},
			{"email", "Email", "email", "Ditampilkan di footer."},
		},
	},
	{
		Title: "WhatsApp",
		Desc:  "Nomor dan template pesan untuk tombol Pesan via WhatsApp.",
		Fields: []SettingField{
			{"wa_number", "Nomor WhatsApp (format internasional, angka saja)", "text", "Contoh: 6281234567890. Tanpa +, spasi, atau tanda hubung."},
			{"wa_display", "Nomor tampilan", "text", "Contoh: +62 812-3456-7890."},
			{"wa_greeting", "Kalimat pembuka pesan", "textarea", "Dipakai untuk pesan pemesanan. Pesan ketersediaan otomatis memakai kalimat tanya."},
			{"wa_hours", "Jam operasional", "text", "Contoh: Senin–Sabtu, 09.00–17.00 WIB."},
		},
	},
	{
		Title: "Marketplace",
		Desc:  "Toko Shopee/marketplace utama. Link per produk diatur di halaman edit produk (tombol Beli di Shopee disembunyikan bila link produk kosong).",
		Fields: []SettingField{
			{"marketplace_name", "Nama marketplace", "text", "Contoh: Shopee."},
			{"marketplace_url", "URL toko marketplace", "url", "Contoh: https://shopee.co.id/nama-toko."},
		},
	},
	{
		Title: "Hero & Beranda",
		Desc:  "Copy pada banner utama beranda.",
		Fields: []SettingField{
			{"hero_eyebrow", "Eyebrow", "text", "Teks kecil di atas judul hero."},
			{"hero_title", "Judul hero", "text", "Satu kalimat singkat (disarankan ≤ 60 karakter)."},
			{"hero_copy", "Paragraf hero", "textarea", "Deskripsi singkat di bawah judul."},
		},
	},
	{
		Title: "Media Sosial",
		Desc:  "Tautan di footer.",
		Fields: []SettingField{
			{"instagram_url", "Instagram URL", "url", ""},
			{"tiktok_url", "TikTok URL", "url", ""},
		},
	},
	{
		Title: "SEO Default",
		Desc:  "Kosongkan untuk memakai judul/deskripsi otomatis.",
		Fields: []SettingField{
			{"seo_default_title", "Judul default beranda", "text", "Contoh: TOKO — Katalog Produk Online."},
			{"seo_default_description", "Deskripsi default beranda", "textarea", "Disarankan 120–160 karakter."},
		},
	},
	{
		Title: "Analitik & Privasi",
		Desc:  "Data klik disimpan tanpa cookie dan tanpa pihak ketiga.",
		Fields: []SettingField{
			{"analytics_retention_days", "Simpan event mentah (hari)", "text", "Antara 7–365 hari. Rekap harian (click_daily) tetap disimpan permanen."},
		},
	},
}

// SettingsPage renders GET /admin/pengaturan.
func (h *Handler) SettingsPage(w http.ResponseWriter, r *http.Request) {
	settings := h.settings()
	data := h.base(r, "pengaturan", "Pengaturan")
	data["Settings"] = settings
	data["Groups"] = settingGroups
	h.render(w, r, http.StatusOK, "admin_settings_page", data)
}

// SettingsSave handles POST /admin/pengaturan.
func (h *Handler) SettingsSave(w http.ResponseWriter, r *http.Request) {
	values := map[string]string{}
	for _, k := range store.SettingKeys {
		values[k] = strings.TrimSpace(r.PostFormValue(k))
	}
	values["wa_greeting"] = strings.TrimSpace(r.PostFormValue("wa_greeting"))
	values["hero_copy"] = strings.TrimSpace(r.PostFormValue("hero_copy"))
	values["seo_default_description"] = strings.TrimSpace(r.PostFormValue("seo_default_description"))

	var errs []string
	if values["store_name"] == "" {
		errs = append(errs, "Nama toko wajib diisi.")
	}
	wa := domain.CleanPhone(values["wa_number"])
	if len(wa) < 8 || len(wa) > 15 {
		errs = append(errs, "Nomor WhatsApp harus 8–15 digit angka (contoh: 6281234567890).")
	} else {
		values["wa_number"] = wa
	}
	if values["wa_display"] == "" {
		values["wa_display"] = "+" + wa
	}
	urlLabels := map[string]string{"marketplace_url": "marketplace", "instagram_url": "Instagram", "tiktok_url": "TikTok"}
	for _, k := range []string{"marketplace_url", "instagram_url", "tiktok_url"} {
		if v := values[k]; v != "" {
			u, ok := domain.ValidShopeeURL(v)
			if !ok {
				errs = append(errs, fmt.Sprintf("URL %s tidak valid (harus diawali http:// atau https://).", urlLabels[k]))
			} else {
				values[k] = u
			}
		}
	}
	if values["email"] != "" && !strings.Contains(values["email"], "@") {
		errs = append(errs, "Format email tidak valid.")
	}
	days, err := strconv.Atoi(values["analytics_retention_days"])
	if err != nil || days < 7 || days > 365 {
		errs = append(errs, "Retensi event mentah harus antara 7–365 hari.")
	} else {
		values["analytics_retention_days"] = strconv.Itoa(days)
	}
	if len(values["hero_title"]) > 90 {
		errs = append(errs, "Judul hero maksimal 90 karakter.")
	}
	if len([]rune(values["hero_copy"])) > 400 {
		errs = append(errs, "Paragraf hero maksimal 400 karakter.")
	}
	if len([]rune(values["seo_default_description"])) > 200 {
		errs = append(errs, "Deskripsi SEO default maksimal 200 karakter.")
	}
	if len(errs) > 0 {
		data := h.base(r, "pengaturan", "Pengaturan")
		data["Settings"] = values
		data["Groups"] = settingGroups
		data["Error"] = strings.Join(errs, " ")
		h.render(w, r, http.StatusUnprocessableEntity, "admin_settings_page", data)
		return
	}
	if err := h.Store.SaveSettings(values); err != nil {
		h.adminError(w, err)
		return
	}
	h.redirectMsg(w, r, "/admin/pengaturan", "Pengaturan disimpan.", "")
}
