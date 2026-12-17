PRAGMA foreign_keys = ON;

CREATE TABLE IF NOT EXISTS users (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    username TEXT NOT NULL UNIQUE,
    display_name TEXT NOT NULL,
    password_hash TEXT,
    role TEXT NOT NULL CHECK (role IN ('admin', 'member', 'viewer')),
    is_active INTEGER NOT NULL DEFAULT 1,
    oidc_issuer TEXT,
    oidc_subject TEXT,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS passkey_credentials (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    credential_id BLOB NOT NULL UNIQUE,
    public_key BLOB NOT NULL,
    attestation_type TEXT NOT NULL,
    aaguid BLOB,
    sign_count INTEGER NOT NULL DEFAULT 0,
    clone_warning INTEGER NOT NULL DEFAULT 0,
    transports TEXT NOT NULL DEFAULT '[]',
    label TEXT NOT NULL DEFAULT 'Passkey',
    created_at TEXT NOT NULL,
    last_used_at TEXT
);

CREATE TABLE IF NOT EXISTS sessions (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    token_hash TEXT NOT NULL UNIQUE,
    expires_at TEXT NOT NULL,
    created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_sessions_expires ON sessions(expires_at);

CREATE TABLE IF NOT EXISTS invites (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    token_hash TEXT NOT NULL UNIQUE,
    role TEXT NOT NULL CHECK (role IN ('admin', 'member', 'viewer')),
    created_by INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    expires_at TEXT NOT NULL,
    used_by INTEGER REFERENCES users(id) ON DELETE SET NULL,
    used_at TEXT,
    created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS categories (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL UNIQUE,
    slug TEXT NOT NULL UNIQUE,
    icon TEXT NOT NULL DEFAULT 'pill',
    color TEXT NOT NULL DEFAULT '#0d9488',
    sort_order INTEGER NOT NULL DEFAULT 0,
    created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS locations (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL UNIQUE,
    description TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS composition_groups (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    category_id INTEGER NOT NULL REFERENCES categories(id),
    canonical_key TEXT NOT NULL UNIQUE,
    display_name TEXT NOT NULL,
    dosage_form TEXT NOT NULL DEFAULT '',
    low_stock_threshold REAL,
    low_stock_unit TEXT NOT NULL DEFAULT '',
    notes TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_comp_groups_category ON composition_groups(category_id);

CREATE TABLE IF NOT EXISTS composition_ingredients (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    composition_group_id INTEGER NOT NULL REFERENCES composition_groups(id) ON DELETE CASCADE,
    ingredient_name TEXT NOT NULL,
    ingredient_norm TEXT NOT NULL,
    strength TEXT NOT NULL DEFAULT '',
    sort_order INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_comp_ing_norm ON composition_ingredients(ingredient_norm);

CREATE TABLE IF NOT EXISTS products (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    composition_group_id INTEGER NOT NULL REFERENCES composition_groups(id),
    brand_name TEXT NOT NULL,
    brand_norm TEXT NOT NULL,
    manufacturer TEXT NOT NULL DEFAULT '',
    dosage_form TEXT NOT NULL DEFAULT '',
    default_unit TEXT NOT NULL DEFAULT 'tablets',
    default_pack_size REAL,
    barcode TEXT,
    source TEXT NOT NULL DEFAULT 'manual',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_products_barcode ON products(barcode) WHERE barcode IS NOT NULL AND barcode <> '';
CREATE INDEX IF NOT EXISTS idx_products_brand_norm ON products(brand_norm);

CREATE TABLE IF NOT EXISTS batches (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    product_id INTEGER NOT NULL REFERENCES products(id) ON DELETE CASCADE,
    location_id INTEGER NOT NULL REFERENCES locations(id),
    sub_note TEXT NOT NULL DEFAULT '',
    batch_number TEXT NOT NULL DEFAULT '',
    expiry_ym TEXT NOT NULL,
    quantity REAL NOT NULL,
    initial_quantity REAL NOT NULL,
    unit TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'archived', 'disposed')),
    added_by INTEGER REFERENCES users(id) ON DELETE SET NULL,
    archived_at TEXT,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_batches_status_expiry ON batches(status, expiry_ym);
CREATE INDEX IF NOT EXISTS idx_batches_product ON batches(product_id);
CREATE INDEX IF NOT EXISTS idx_batches_location ON batches(location_id);

CREATE TABLE IF NOT EXISTS activity_logs (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    batch_id INTEGER REFERENCES batches(id) ON DELETE SET NULL,
    product_id INTEGER REFERENCES products(id) ON DELETE SET NULL,
    user_id INTEGER REFERENCES users(id) ON DELETE SET NULL,
    action TEXT NOT NULL CHECK (action IN ('add', 'consume', 'restock', 'edit', 'dispose')),
    delta_quantity REAL NOT NULL DEFAULT 0,
    details TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_activity_created ON activity_logs(created_at DESC);

CREATE TABLE IF NOT EXISTS catalog_drugs (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    brand_name TEXT NOT NULL,
    composition_raw TEXT NOT NULL,
    manufacturer TEXT NOT NULL DEFAULT '',
    dosage_form TEXT NOT NULL DEFAULT '',
    pack_size TEXT NOT NULL DEFAULT '',
    suggested_category TEXT NOT NULL DEFAULT '',
    barcode TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_catalog_barcode ON catalog_drugs(barcode) WHERE barcode <> '';

CREATE VIRTUAL TABLE IF NOT EXISTS catalog_drugs_fts USING fts5(
    brand_name,
    composition_raw,
    content='catalog_drugs',
    content_rowid='id',
    tokenize='unicode61'
);

CREATE TRIGGER IF NOT EXISTS catalog_drugs_ai AFTER INSERT ON catalog_drugs BEGIN
    INSERT INTO catalog_drugs_fts(rowid, brand_name, composition_raw)
    VALUES (new.id, new.brand_name, new.composition_raw);
END;

CREATE TRIGGER IF NOT EXISTS catalog_drugs_ad AFTER DELETE ON catalog_drugs BEGIN
    INSERT INTO catalog_drugs_fts(catalog_drugs_fts, rowid, brand_name, composition_raw)
    VALUES ('delete', old.id, old.brand_name, old.composition_raw);
END;

CREATE TRIGGER IF NOT EXISTS catalog_drugs_au AFTER UPDATE ON catalog_drugs BEGIN
    INSERT INTO catalog_drugs_fts(catalog_drugs_fts, rowid, brand_name, composition_raw)
    VALUES ('delete', old.id, old.brand_name, old.composition_raw);
    INSERT INTO catalog_drugs_fts(rowid, brand_name, composition_raw)
    VALUES (new.id, new.brand_name, new.composition_raw);
END;

CREATE TABLE IF NOT EXISTS user_notification_channels (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    channel_type TEXT NOT NULL,
    label TEXT NOT NULL,
    target_url TEXT NOT NULL,
    digest_frequency TEXT NOT NULL DEFAULT 'daily' CHECK (digest_frequency IN ('daily', 'weekly', 'disabled')),
    lead_days_csv TEXT NOT NULL DEFAULT '90,30,0',
    notify_low_stock INTEGER NOT NULL DEFAULT 1,
    is_enabled INTEGER NOT NULL DEFAULT 1,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS notification_log (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    channel_id INTEGER NOT NULL REFERENCES user_notification_channels(id) ON DELETE CASCADE,
    alert_key TEXT NOT NULL,
    sent_at TEXT NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('sent', 'failed')),
    error_message TEXT NOT NULL DEFAULT ''
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_notif_dedup ON notification_log(user_id, alert_key) WHERE status = 'sent';

CREATE TABLE IF NOT EXISTS system_settings (
    key TEXT PRIMARY KEY,
    value TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

-- Pre-seeded default therapeutic categories
INSERT OR IGNORE INTO categories (name, slug, icon, color, sort_order, created_at) VALUES
    ('Pain & Fever', 'pain-fever', 'thermometer', '#ef4444', 10, strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    ('Stomach & Digestion', 'stomach-digestion', 'utensils', '#f59e0b', 20, strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    ('Antibiotics', 'antibiotics', 'shield-alert', '#8b5cf6', 30, strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    ('Allergy & Cold', 'allergy-cold', 'wind', '#06b6d4', 40, strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    ('Supplements & Vitamins', 'supplements-vitamins', 'sparkles', '#10b981', 50, strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    ('Skin & Topical', 'skin-topical', 'droplet', '#ec4899', 60, strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    ('Eye & Ear', 'eye-ear', 'eye', '#3b82f6', 70, strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    ('First Aid', 'first-aid', 'cross', '#dc2626', 80, strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    ('Chronic / Daily', 'chronic-daily', 'heart-pulse', '#6366f1', 90, strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    ('Other', 'other', 'package', '#64748b', 100, strftime('%Y-%m-%dT%H:%M:%SZ', 'now'));

-- Pre-seeded starter household locations
INSERT OR IGNORE INTO locations (name, description, created_at) VALUES
    ('Medicine Box', 'Primary household first-aid and medicine box', strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    ('Kitchen Cabinet', 'Upper dry cabinet away from heat', strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    ('Refrigerator', 'Temperature-sensitive syrups, drops, or insulin', strftime('%Y-%m-%dT%H:%M:%SZ', 'now'));
