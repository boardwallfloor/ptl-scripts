package store

import (
	"database/sql"
	"errors"
	"fmt"
)

// Category is a product category.
type Category struct {
	ID           int64
	Name         string
	Slug         string
	Icon         string
	Blurb        string
	SortOrder    int
	ProductCount int
}

// ListCategories returns categories ordered by sort_order with product counts.
func (s *Store) ListCategories(publishedOnly bool) ([]Category, error) {
	q := `SELECT c.id, c.name, c.slug, c.icon, c.blurb, c.sort_order,
	      (SELECT COUNT(*) FROM products p WHERE p.category_id = c.id` + map[bool]string{true: " AND p.is_published = 1", false: ""}[publishedOnly] + `) AS cnt
	      FROM categories c ORDER BY c.sort_order, c.id`
	rows, err := s.db.Query(q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Category
	for rows.Next() {
		var c Category
		if err := rows.Scan(&c.ID, &c.Name, &c.Slug, &c.Icon, &c.Blurb, &c.SortOrder, &c.ProductCount); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func scanCategory(row interface{ Scan(...any) error }) (Category, error) {
	var c Category
	err := row.Scan(&c.ID, &c.Name, &c.Slug, &c.Icon, &c.Blurb, &c.SortOrder)
	if errors.Is(err, sql.ErrNoRows) {
		return c, ErrNotFound
	}
	return c, err
}

func (s *Store) CategoryBySlug(slug string) (Category, error) {
	return scanCategory(s.db.QueryRow(`SELECT id, name, slug, icon, blurb, sort_order FROM categories WHERE slug = ?`, slug))
}

func (s *Store) CategoryByID(id int64) (Category, error) {
	return scanCategory(s.db.QueryRow(`SELECT id, name, slug, icon, blurb, sort_order FROM categories WHERE id = ?`, id))
}

// CategorySlugTaken reports whether a slug is used by another category.
func (s *Store) CategorySlugTaken(slug string, excludeID int64) (bool, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM categories WHERE slug = ? AND id <> ?`, slug, excludeID).Scan(&n)
	return n > 0, err
}

func (s *Store) CreateCategory(c Category) (int64, error) {
	var maxOrder int
	_ = s.db.QueryRow(`SELECT COALESCE(MAX(sort_order), 0) FROM categories`).Scan(&maxOrder)
	res, err := s.db.Exec(`INSERT INTO categories(name, slug, icon, blurb, sort_order) VALUES (?, ?, ?, ?, ?)`,
		c.Name, c.Slug, c.Icon, c.Blurb, maxOrder+1)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (s *Store) UpdateCategory(c Category) error {
	_, err := s.db.Exec(`UPDATE categories SET name = ?, slug = ?, icon = ?, blurb = ?, sort_order = ? WHERE id = ?`,
		c.Name, c.Slug, c.Icon, c.Blurb, c.SortOrder, c.ID)
	return err
}

// UpdateCategorySlug updates the slug only (rename without breaking product URLs).
func (s *Store) UpdateCategorySlug(id int64, slug string) error {
	_, err := s.db.Exec(`UPDATE categories SET slug = ? WHERE id = ?`, slug, id)
	return err
}

// ErrCategoryInUse is returned (wrapped with the product count) when deleting a non-empty category.
var ErrCategoryInUse = errors.New("category still has products")

// DeleteCategory removes a category when it has no products.
func (s *Store) DeleteCategory(id int64) error {
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM products WHERE category_id = ?`, id).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return fmt.Errorf("%w: %d products", ErrCategoryInUse, n)
	}
	_, err := s.db.Exec(`DELETE FROM categories WHERE id = ?`, id)
	return err
}

// MoveCategory swaps the sort order with the previous (-1) or next (+1) category.
func (s *Store) MoveCategory(id int64, dir int) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	type row struct {
		id    int64
		order int
	}
	rows, err := tx.Query(`SELECT id, sort_order FROM categories ORDER BY sort_order, id`)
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
		if r.id == id {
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
	// Renumber sequentially so duplicate sort_order values cannot block swaps.
	list[idx], list[j] = list[j], list[idx]
	for i, r := range list {
		if _, err := tx.Exec(`UPDATE categories SET sort_order = ? WHERE id = ?`, i+1, r.id); err != nil {
			return err
		}
	}
	return tx.Commit()
}
