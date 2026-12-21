// Package seed loads the optional demo catalog (same 20 placeholder products as the POC).
package seed

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"citytop/internal/media"
	"citytop/internal/secure"
	"citytop/internal/store"
)

//go:embed demo.json
var demoJSON []byte

type demoVariant struct {
	Label string `json:"label"`
	SKU   string `json:"sku"`
	Price *int64 `json:"price"`
	Stock string `json:"stock"`
}

type demoProduct struct {
	Slug        string        `json:"slug"`
	Name        string        `json:"name"`
	SKU         string        `json:"sku"`
	Category    string        `json:"category"`
	Summary     string        `json:"summary"`
	Description []string      `json:"description"`
	Price       int64         `json:"price"`
	Promo       *int64        `json:"promo"`
	Stock       string        `json:"stock"`
	Shopee      bool          `json:"shopee"`
	Featured    bool          `json:"featured"`
	Date        string        `json:"date"`
	Variants    []demoVariant `json:"variants"`
}

type demoFile struct {
	Site struct {
		Brand           string `json:"brand"`
		LegalName       string `json:"legalName"`
		Tagline         string `json:"tagline"`
		WANumber        string `json:"waNumber"`
		WADisplay       string `json:"waDisplay"`
		WAGreeting      string `json:"waGreeting"`
		WAHours         string `json:"waHours"`
		MarketplaceName string `json:"marketplaceName"`
		MarketplaceURL  string `json:"marketplaceUrl"`
		City            string `json:"city"`
		Email           string `json:"email"`
		Instagram       string `json:"instagram"`
		TikTok          string `json:"tiktok"`
		Hero            struct {
			Eyebrow string `json:"eyebrow"`
			Title   string `json:"title"`
			Copy    string `json:"copy"`
		} `json:"hero"`
	} `json:"site"`
	Categories []struct {
		Slug  string `json:"slug"`
		Name  string `json:"name"`
		Icon  string `json:"icon"`
		Blurb string `json:"blurb"`
	} `json:"categories"`
	Products []demoProduct `json:"products"`
}

// SeedDemo populates an empty catalog with the demo dataset and generated placeholder images.
func SeedDemo(st *store.Store, ms *media.Service, adminEmail, adminPassword string, skipImages bool, log *slog.Logger) error {
	var demo demoFile
	if err := json.Unmarshal(demoJSON, &demo); err != nil {
		return fmt.Errorf("demo.json: %w", err)
	}
	var existing int
	if err := st.DB().QueryRow(`SELECT COUNT(*) FROM products`).Scan(&existing); err != nil {
		return err
	}
	if existing > 0 {
		return errors.New("database already contains products — aborting demo seed (use a fresh database)")
	}

	// Admin (only when none exists).
	if n, _ := st.CountAdmins(); n == 0 {
		if len(adminPassword) < 8 {
			return errors.New("admin password must be at least 8 characters")
		}
		hash, err := secure.HashPassword(adminPassword)
		if err != nil {
			return err
		}
		if _, err := st.CreateAdmin(strings.ToLower(strings.TrimSpace(adminEmail)), hash); err != nil {
			return err
		}
	}

	// Settings from the demo site block (placeholders, matching the POC).
	settings := map[string]string{
		"store_name": demo.Site.Brand, "legal_name": demo.Site.LegalName, "tagline": demo.Site.Tagline,
		"wa_number": demo.Site.WANumber, "wa_display": demo.Site.WADisplay, "wa_greeting": demo.Site.WAGreeting,
		"wa_hours": demo.Site.WAHours, "marketplace_name": demo.Site.MarketplaceName, "marketplace_url": demo.Site.MarketplaceURL,
		"city": demo.Site.City, "email": demo.Site.Email, "instagram_url": demo.Site.Instagram, "tiktok_url": demo.Site.TikTok,
		"hero_eyebrow": demo.Site.Hero.Eyebrow, "hero_title": demo.Site.Hero.Title, "hero_copy": demo.Site.Hero.Copy,
	}
	if err := st.SaveSettings(settings); err != nil {
		return err
	}

	catID := map[string]int64{}
	catIcon := map[string]string{}
	for _, c := range demo.Categories {
		id, err := st.CreateCategory(store.Category{Name: c.Name, Slug: c.Slug, Icon: c.Icon, Blurb: c.Blurb})
		if err != nil {
			return fmt.Errorf("category %s: %w", c.Slug, err)
		}
		catID[c.Slug] = id
		catIcon[c.Slug] = c.Icon
	}

	imgCount := 0
	for _, d := range demo.Products {
		cid, ok := catID[d.Category]
		if !ok {
			return fmt.Errorf("product %s: unknown category %q", d.Slug, d.Category)
		}
		p := store.Product{
			CategoryID: cid, Name: d.Name, Slug: d.Slug, SKU: d.SKU, Summary: d.Summary,
			Description: strings.Join(d.Description, "\n\n"),
			PriceIDR:    d.Price, PromoPriceIDR: d.Promo,
			StockStatus: d.Stock, IsPublished: true, IsFeatured: d.Featured,
		}
		if d.Shopee {
			p.ShopeeURL = demo.Site.MarketplaceURL
		}
		for _, v := range d.Variants {
			p.Variants = append(p.Variants, store.Variant{Label: v.Label, SKU: v.SKU, PriceOverrideIDR: v.Price, StockStatus: v.Stock})
		}
		if err := st.CreateProduct(&p); err != nil {
			return fmt.Errorf("product %s: %w", d.Slug, err)
		}
		// Preserve the demo publish date so "Terbaru" ordering matches the POC.
		if _, err := st.DB().Exec(`UPDATE products SET published_at = ?, created_at = ?, updated_at = ? WHERE id = ?`,
			d.Date+" 10:00:00", d.Date+" 09:00:00", d.Date+" 10:00:00", p.ID); err != nil {
			return err
		}
		if skipImages {
			continue
		}
		icon := catIcon[d.Category]
		for i := 0; i < 4; i++ {
			stored, err := ms.SaveDerivatives(p.ID, drawPlaceholder(icon, i))
			if err != nil {
				return fmt.Errorf("image %s #%d: %w", d.Slug, i+1, err)
			}
			alt := d.Name
			if i > 0 {
				alt = fmt.Sprintf("%s — foto %d", d.Name, i+1)
			}
			if _, err := st.AddImage(p.ID, stored.BasePath, alt, stored.Width, stored.Height); err != nil {
				_ = ms.Delete(stored.BasePath)
				return fmt.Errorf("store image %s #%d: %w", d.Slug, i+1, err)
			}
			imgCount++
		}
	}
	log.Info("demo seed finished", "categories", len(demo.Categories), "products", len(demo.Products), "images", imgCount)
	return nil
}
