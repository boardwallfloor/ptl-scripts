package render

import (
	"encoding/json"
	"html/template"
	"net/url"
	"strconv"
	"time"

	"citytop/internal/domain"
	"citytop/internal/media"
	"citytop/internal/store"
)

// CategoryVM is a category rendered in navigation, tiles and filters.
type CategoryVM struct {
	ID           int64
	Name         string
	Slug         string
	Icon         string
	Blurb        string
	ProductCount int
	URL          string
	Active       bool
	NavIcon      string
}

func navIcon(icon string) string {
	switch icon {
	case "bottle", "lamp", "headphones", "pump":
		return icon
	default:
		return "bag"
	}
}

// SiteVM carries store settings and category navigation for every page.
type SiteVM struct {
	StoreName        string
	LegalName        string
	Tagline          string
	WANumber         string
	WADisplay        string
	WAHours          string
	WAGreeting       string
	WAURL            string
	MarketplaceName  string
	MarketplaceURL   string
	HeroEyebrow      string
	HeroTitle        string
	HeroCopy         string
	City             string
	Email            string
	InstagramURL     string
	TikTokURL        string
	Domain           string
	OGDefaultImage   string
	Categories       []CategoryVM
	Year             int
	ActiveCategory   string
	CurrentPath      string
	Preview          bool
	PlaceholderImage string
}

// WAConfig extracts WhatsApp settings.
func WAConfig(settings map[string]string, baseURL string) domain.WAConfig {
	brand := settings["store_name"]
	if brand == "" {
		brand = domain.BrandPlaceholder
	}
	return domain.WAConfig{
		Number:   settings["wa_number"],
		Brand:    brand,
		Greeting: settings["wa_greeting"],
		BaseURL:  baseURL,
	}
}

// BuildSite assembles the site chrome view model.
func BuildSite(settings map[string]string, baseURL string, cats []store.Category, activeCat string) SiteVM {
	s := SiteVM{
		StoreName:        firstNonEmpty(settings["store_name"], domain.BrandPlaceholder),
		LegalName:        firstNonEmpty(settings["legal_name"], settings["store_name"]),
		Tagline:          settings["tagline"],
		WANumber:         settings["wa_number"],
		WADisplay:        firstNonEmpty(settings["wa_display"], settings["wa_number"]),
		WAHours:          settings["wa_hours"],
		WAGreeting:       settings["wa_greeting"],
		MarketplaceName:  firstNonEmpty(settings["marketplace_name"], "Shopee"),
		MarketplaceURL:   settings["marketplace_url"],
		HeroEyebrow:      settings["hero_eyebrow"],
		HeroTitle:        settings["hero_title"],
		HeroCopy:         settings["hero_copy"],
		City:             settings["city"],
		Email:            settings["email"],
		InstagramURL:     settings["instagram_url"],
		TikTokURL:        settings["tiktok_url"],
		Domain:           baseURL,
		OGDefaultImage:   baseURL + "/static/img/og-default.jpg",
		Year:             time.Now().In(store.Jakarta).Year(),
		ActiveCategory:   activeCat,
		PlaceholderImage: "/static/img/placeholder.svg",
	}
	s.WAURL = domain.GenericWAURL(WAConfig(settings, baseURL), "")
	for _, c := range cats {
		s.Categories = append(s.Categories, CategoryVM{
			ID: c.ID, Name: c.Name, Slug: c.Slug, Icon: c.Icon, Blurb: c.Blurb,
			ProductCount: c.ProductCount, URL: "/c/" + c.Slug, Active: c.Slug == activeCat, NavIcon: navIcon(c.Icon),
		})
	}
	return s
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

// MetaVM is the per-page SEO metadata block.
type MetaVM struct {
	Title          string
	Description    string
	Canonical      string
	Robots         string
	OGType         string
	OGImage        string
	OGImageAlt     string
	OGImageWidth   int
	OGImageHeight  int
	PriceAmount    int64
	HasPrice       bool
	PriceCurrency  string
	Availability   string
	JSONLD         template.JS
	SiteName       string
	Locale         string
	CanonicalPath  string
	BreadcrumbJSON string
}

// ProductCardVM is a pre-computed product card (grid, related, admin not included).
type ProductCardVM struct {
	ID             int64
	Name           string
	Slug           string
	SKU            string
	Summary        string
	CategoryName   string
	CategorySlug   string
	URL            string
	Stock          string
	StockLabel     string
	StockClass     string
	IsOut          bool
	PriceNow       int64
	PriceNowText   string
	CompareAt      int64
	CompareAtText  string
	DiscountPct    int
	ImageURL       string
	ImageSrcset    string
	ImageAlt       string
	WAURL          string
	ShopeeURL      string
	HasShopee      bool
	Marketplace    string
	VariantCount   int
	PriceFromLabel bool
}

// BuildCard converts a store product into a card view model.
func BuildCard(p store.Product, settings map[string]string, baseURL, src string) ProductCardVM {
	now, was, pct := p.PriceFor(nil)
	card := ProductCardVM{
		ID: p.ID, Name: p.Name, Slug: p.Slug, SKU: p.SKU, Summary: p.Summary,
		CategoryName: p.CategoryName, CategorySlug: p.CategorySlug,
		URL: "/p/" + p.Slug, Stock: p.StockStatus,
		StockLabel: domain.StockLabel(p.StockStatus), StockClass: domain.StockClass(p.StockStatus),
		IsOut:    p.StockStatus == store.StockOut,
		PriceNow: now, PriceNowText: domain.FormatIDR(now),
		CompareAt: was, DiscountPct: pct,
		ImageURL:     "/static/img/placeholder.svg",
		ImageAlt:     p.Name,
		WAURL:        "/go/wa/" + p.Slug + "?src=" + url.QueryEscape(domain.NormalizeSource(src)),
		Marketplace:  firstNonEmpty(settings["marketplace_name"], "Shopee"),
		VariantCount: len(p.Variants),
	}
	if was > 0 {
		card.CompareAtText = domain.FormatIDR(was)
	}
	if im := p.PrimaryImage(); im != nil {
		u400 := media.URL(im.FilePath, "400")
		u1200 := media.URL(im.FilePath, "1200")
		card.ImageURL = u400
		card.ImageSrcset = u400 + " 400w, " + u1200 + " 1200w"
		if im.AltText != "" {
			card.ImageAlt = im.AltText
		}
	}
	if p.ShopeeURL != "" {
		card.ShopeeURL = "/go/shopee/" + p.Slug + "?src=" + url.QueryEscape(domain.NormalizeSource(src))
		card.HasShopee = true
	}
	return card
}

// BuildCards converts a slice of products.
func BuildCards(products []store.Product, settings map[string]string, baseURL, src string) []ProductCardVM {
	out := make([]ProductCardVM, 0, len(products))
	for _, p := range products {
		out = append(out, BuildCard(p, settings, baseURL, src))
	}
	return out
}

// PageItem is one pagination control.
type PageItem struct {
	Label    string
	URL      string
	Active   bool
	Ellipsis bool
}

// PaginationVM is the pagination bar view model.
type PaginationVM struct {
	Page       int
	TotalPages int
	Total      int
	From       int
	To         int
	PrevURL    string
	NextURL    string
	HasPrev    bool
	HasNext    bool
	Items      []PageItem
}

// BuildPagination builds page links preserving existing query parameters.
func BuildPagination(basePath string, q url.Values, page, totalPages, total, pageSize int) PaginationVM {
	vm := PaginationVM{Page: page, TotalPages: totalPages, Total: total}
	if totalPages < 1 {
		totalPages = 1
		vm.TotalPages = 1
	}
	if total > 0 {
		vm.From = (page-1)*pageSize + 1
		vm.To = page * pageSize
		if vm.To > total {
			vm.To = total
		}
	}
	pageURL := func(p int) string {
		cp := url.Values{}
		for k, vs := range q {
			for _, v := range vs {
				cp.Add(k, v)
			}
		}
		if p <= 1 {
			cp.Del("page")
		} else {
			cp.Set("page", strconv.Itoa(p))
		}
		enc := cp.Encode()
		if enc == "" {
			return basePath
		}
		return basePath + "?" + enc
	}
	if page > 1 {
		vm.HasPrev = true
		vm.PrevURL = pageURL(page - 1)
	}
	if page < totalPages {
		vm.HasNext = true
		vm.NextURL = pageURL(page + 1)
	}
	add := func(p int) {
		vm.Items = append(vm.Items, PageItem{Label: strconv.Itoa(p), URL: pageURL(p), Active: p == page})
	}
	if totalPages <= 7 {
		for p := 1; p <= totalPages; p++ {
			add(p)
		}
	} else {
		add(1)
		if page > 3 {
			vm.Items = append(vm.Items, PageItem{Ellipsis: true})
		}
		start := page - 1
		if start < 2 {
			start = 2
		}
		end := page + 1
		if end > totalPages-1 {
			end = totalPages - 1
		}
		for p := start; p <= end; p++ {
			add(p)
		}
		if page < totalPages-2 {
			vm.Items = append(vm.Items, PageItem{Ellipsis: true})
		}
		add(totalPages)
	}
	return vm
}

// Crumb is a breadcrumb entry.
type Crumb struct {
	Label string
	URL   string
}

// JSONLD is a helper to emit safe JSON-LD blocks.
func JSONLD(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "{}"
	}
	return string(b)
}
