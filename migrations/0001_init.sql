-- 0001_init.sql — Phase 1 schema (SQLite WAL)

CREATE TABLE settings (
  key   TEXT PRIMARY KEY,
  value TEXT NOT NULL DEFAULT ''
);

CREATE TABLE admin_users (
  id            INTEGER PRIMARY KEY,
  email         TEXT NOT NULL UNIQUE COLLATE NOCASE,
  password_hash TEXT NOT NULL,
  created_at    TEXT NOT NULL DEFAULT (datetime('now'))
);

CREATE TABLE sessions (
  token_hash TEXT PRIMARY KEY,
  admin_id   INTEGER NOT NULL REFERENCES admin_users(id) ON DELETE CASCADE,
  csrf_token TEXT NOT NULL,
  expires_at TEXT NOT NULL,
  created_at TEXT NOT NULL DEFAULT (datetime('now'))
);
CREATE INDEX idx_sessions_expires ON sessions(expires_at);

CREATE TABLE categories (
  id         INTEGER PRIMARY KEY,
  name       TEXT NOT NULL,
  slug       TEXT NOT NULL UNIQUE,
  icon       TEXT NOT NULL DEFAULT 'bottle',
  blurb      TEXT NOT NULL DEFAULT '',
  sort_order INTEGER NOT NULL DEFAULT 0,
  created_at TEXT NOT NULL DEFAULT (datetime('now'))
);

CREATE TABLE products (
  id                INTEGER PRIMARY KEY,
  category_id       INTEGER NOT NULL REFERENCES categories(id),
  name              TEXT NOT NULL,
  slug              TEXT NOT NULL UNIQUE,
  sku               TEXT NOT NULL UNIQUE,
  summary           TEXT NOT NULL DEFAULT '',
  price_idr         INTEGER NOT NULL CHECK (price_idr > 0),
  promo_price_idr   INTEGER CHECK (promo_price_idr IS NULL OR (promo_price_idr > 0 AND promo_price_idr < price_idr)),
  description       TEXT NOT NULL DEFAULT '',
  stock_status      TEXT NOT NULL DEFAULT 'ready' CHECK (stock_status IN ('ready','preorder','out')),
  shopee_url        TEXT NOT NULL DEFAULT '',
  is_published      INTEGER NOT NULL DEFAULT 0,
  is_featured       INTEGER NOT NULL DEFAULT 0,
  seo_title         TEXT NOT NULL DEFAULT '',
  seo_description   TEXT NOT NULL DEFAULT '',
  created_at        TEXT NOT NULL DEFAULT (datetime('now')),
  updated_at        TEXT NOT NULL DEFAULT (datetime('now')),
  published_at      TEXT
);
CREATE INDEX idx_products_listing  ON products(is_published, published_at DESC);
CREATE INDEX idx_products_category ON products(category_id);

CREATE TABLE product_variants (
  id                 INTEGER PRIMARY KEY,
  product_id         INTEGER NOT NULL REFERENCES products(id) ON DELETE CASCADE,
  label              TEXT NOT NULL,
  sku                TEXT NOT NULL UNIQUE,
  price_override_idr INTEGER CHECK (price_override_idr IS NULL OR price_override_idr > 0),
  stock_status       TEXT NOT NULL DEFAULT 'ready' CHECK (stock_status IN ('ready','preorder','out')),
  sort_order         INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX idx_variants_product ON product_variants(product_id, sort_order);

CREATE TABLE product_images (
  id         INTEGER PRIMARY KEY,
  product_id INTEGER NOT NULL REFERENCES products(id) ON DELETE CASCADE,
  file_path  TEXT NOT NULL,
  alt_text   TEXT NOT NULL DEFAULT '',
  sort_order INTEGER NOT NULL DEFAULT 0,
  is_primary INTEGER NOT NULL DEFAULT 0,
  width      INTEGER NOT NULL DEFAULT 0,
  height     INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX idx_images_product ON product_images(product_id, sort_order);
CREATE UNIQUE INDEX idx_images_primary ON product_images(product_id) WHERE is_primary = 1;

CREATE TABLE product_slugs (
  old_slug   TEXT PRIMARY KEY,
  product_id INTEGER NOT NULL REFERENCES products(id) ON DELETE CASCADE,
  created_at TEXT NOT NULL DEFAULT (datetime('now'))
);

CREATE TABLE click_events (
  id           INTEGER PRIMARY KEY,
  product_id   INTEGER,
  event_type   TEXT NOT NULL CHECK (event_type IN ('view','wa_click','shopee_click')),
  source       TEXT NOT NULL DEFAULT 'direct',
  visitor_hash TEXT NOT NULL DEFAULT '',
  created_at   TEXT NOT NULL DEFAULT (datetime('now'))
);
CREATE INDEX idx_events_product ON click_events(product_id, event_type, created_at);
CREATE INDEX idx_events_created ON click_events(created_at);

CREATE TABLE click_daily (
  day        TEXT NOT NULL,
  product_id INTEGER NOT NULL DEFAULT 0,
  event_type TEXT NOT NULL,
  source     TEXT NOT NULL DEFAULT '',
  count      INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (day, product_id, event_type, source)
);
