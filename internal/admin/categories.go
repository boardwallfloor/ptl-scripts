package admin

import (
	"errors"
	"net/http"
	"strconv"

	"citytop/internal/domain"
	"citytop/internal/store"
)

var categoryIcons = []Option{
	{"bottle", "Botol / Alat Dapur"},
	{"lamp", "Lampu / Perlengkapan Rumah"},
	{"headphones", "Headphone / Aksesori Gadget"},
	{"pump", "Botol Pump / Perawatan Diri"},
}

func validCategoryIcon(icon string) string {
	for _, o := range categoryIcons {
		if o.Value == icon {
			return icon
		}
	}
	return "bottle"
}

// CategoriesPage renders GET /admin/kategori.
func (h *Handler) CategoriesPage(w http.ResponseWriter, r *http.Request) {
	cats, err := h.Store.ListCategories(false)
	if err != nil {
		h.adminError(w, err)
		return
	}
	data := h.base(r, "kategori", "Kategori")
	data["Categories"] = cats
	data["IconOptions"] = categoryIcons
	h.render(w, r, http.StatusOK, "admin_categories_page", data)
}

// CategoryCreate handles POST /admin/kategori/baru.
func (h *Handler) CategoryCreate(w http.ResponseWriter, r *http.Request) {
	name := formVal(r, "name")
	slug := domain.Slugify(formVal(r, "slug"))
	if formVal(r, "slug") == "" {
		slug = domain.Slugify(name)
	}
	icon := validCategoryIcon(formVal(r, "icon"))
	blurb := domain.Truncate(formVal(r, "blurb"), 240)
	if name == "" || len([]rune(name)) > 60 {
		h.redirectMsg(w, r, "/admin/kategori", "", "Nama kategori wajib diisi (maksimal 60 karakter).")
		return
	}
	if taken, err := h.Store.CategorySlugTaken(slug, 0); err != nil || taken {
		h.redirectMsg(w, r, "/admin/kategori", "", "Slug kategori sudah dipakai. Gunakan slug lain.")
		return
	}
	if _, err := h.Store.CreateCategory(store.Category{Name: name, Slug: slug, Icon: icon, Blurb: blurb}); err != nil {
		h.Log.Error("admin: create category", "slug", slug, "err", err)
		h.redirectMsg(w, r, "/admin/kategori", "", "Gagal menambah kategori. Silakan coba lagi.")
		return
	}
	h.redirectMsg(w, r, "/admin/kategori", "Kategori ditambahkan.", "")
}

// CategoryUpdate handles POST /admin/kategori/{id}.
func (h *Handler) CategoryUpdate(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	existing, err := h.Store.CategoryByID(id)
	if err != nil {
		h.redirectMsg(w, r, "/admin/kategori", "", "Kategori tidak ditemukan.")
		return
	}
	name := formVal(r, "name")
	if name == "" || len([]rune(name)) > 60 {
		h.redirectMsg(w, r, "/admin/kategori", "", "Nama kategori wajib diisi (maksimal 60 karakter).")
		return
	}
	rawSlug := formVal(r, "slug")
	slug := existing.Slug
	if rawSlug != "" {
		slug = domain.Slugify(rawSlug)
	}
	if taken, err := h.Store.CategorySlugTaken(slug, id); err != nil || taken {
		h.redirectMsg(w, r, "/admin/kategori", "", "Slug kategori sudah dipakai kategori lain.")
		return
	}
	existing.Name = name
	existing.Slug = slug
	existing.Icon = validCategoryIcon(formVal(r, "icon"))
	existing.Blurb = domain.Truncate(formVal(r, "blurb"), 240)
	if err := h.Store.UpdateCategory(existing); err != nil {
		h.Log.Error("admin: update category", "id", id, "err", err)
		h.redirectMsg(w, r, "/admin/kategori", "", "Gagal menyimpan kategori. Silakan coba lagi.")
		return
	}
	h.redirectMsg(w, r, "/admin/kategori", "Kategori diperbarui.", "")
}

// CategoryMove handles POST /admin/kategori/{id}/urut (dir=up|down).
func (h *Handler) CategoryMove(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	dir := -1
	if r.PostFormValue("dir") == "down" {
		dir = 1
	}
	if err := h.Store.MoveCategory(id, dir); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			h.redirectMsg(w, r, "/admin/kategori", "", "Kategori tidak ditemukan.")
			return
		}
		h.Log.Error("admin: move category", "id", id, "dir", dir, "err", err)
		h.redirectMsg(w, r, "/admin/kategori", "", "Gagal mengubah urutan kategori. Silakan coba lagi.")
		return
	}
	h.redirectMsg(w, r, "/admin/kategori", "Urutan kategori diperbarui.", "")
}

// CategoryDelete handles POST /admin/kategori/{id}/hapus.
func (h *Handler) CategoryDelete(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err := h.Store.DeleteCategory(id); err != nil {
		if errors.Is(err, store.ErrCategoryInUse) {
			h.redirectMsg(w, r, "/admin/kategori", "", "Kategori tidak dapat dihapus karena masih dipakai oleh produk. Pindahkan produknya terlebih dahulu.")
			return
		}
		h.Log.Error("admin: delete category", "id", id, "err", err)
		h.redirectMsg(w, r, "/admin/kategori", "", "Gagal menghapus kategori. Silakan coba lagi.")
		return
	}
	h.redirectMsg(w, r, "/admin/kategori", "Kategori dihapus.", "")
}
