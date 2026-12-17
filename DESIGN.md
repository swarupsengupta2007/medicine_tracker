# Medicine Tracker — Architecture & System Design

A self-hosted household medicine inventory, composition grouper, FEFO (First-Expired, First-Out) tracker, and expiry alert system designed primarily for Indian medicine brands and blister-pack workflows.

---

## 1. System Architecture

```mermaid
flowchart LR
    U["Mobile / Desktop Browser\n(React SPA + WebAuthn + Barcode/QR Scanner)"]
    RP["Reverse Proxy (HTTPS)\nCaddy / Traefik / Nginx"]
    subgraph Container["Single Runtime Container"]
        API["Go Backend (Chi)\n/api/v1/* + Static SPA /"]
        AUTH["Auth & RBAC\nArgon2id + Passkeys (WebAuthn)"]
        LOOKUP["Composition Resolver\nLocal FTS5 + LLM Fallback"]
        CRON["In-Process Scheduler\nFEFO & Low-Stock Digest"]
        DB[("SQLite (WAL + FTS5)\n/data/medtracker.db")]
    end
    LLM["OpenAI-Compatible LLM\nOllama / OpenAI / Gemini / OpenRouter"]
    PUSH["Notification Targets\nntfy / Gotify / Telegram / Discord / SMTP / Webhooks"]

    U <-->|HTTPS| RP
    RP <-->|HTTP| API
    API --- AUTH
    API --- LOOKUP
    API --- DB
    CRON --- DB
    LOOKUP -.->|Optional fallback| LLM
    CRON -.->|Shoutrrr / HTTP| PUSH
```

### Key Architectural Choices
- **Split Codebase, Single Runtime Container:** `backend/` (Go) and `frontend/` (React + TypeScript + Vite) stay cleanly separated in development and CI, then build via a multi-stage `Dockerfile` into one lightweight container where Go serves `/api/v1/*` and the compiled SPA from `/`. This avoids CORS configuration issues while keeping footprint minimal.
- **SQLite (WAL + FTS5):** Single-file persistence in `/data/medtracker.db` with Write-Ahead Logging and FTS5 full-text search so large Indian drug CSV catalogs (100k+ rows) resolve in milliseconds without an external database container.
- **HTTPS Requirement:** Both **Passkeys (WebAuthn)** and browser **camera access (Barcode/QR scanning)** require a secure context (`https://` or `http://localhost`). Production self-hosting expects TLS termination at a reverse proxy (Caddy, Traefik, Nginx, or Tailscale Serve) matching `WEBAUTHN_ORIGIN` and `WEBAUTHN_RP_ID`.

---

## 2. Users, Roles & Authentication

### Household Ownership & Roles
All authenticated users share a single household inventory, location list, and category taxonomy, while retaining personal passkeys and personal notification settings.

| Capability | `admin` | `member` | `viewer` |
| --- | :---: | :---: | :---: |
| Search medicines, view FEFO batch & location | Yes | Yes | Yes |
| Add, consume (`-1`), edit, restock, dispose batches | Yes | Yes | No |
| Quick-create locations | Yes | Yes | No |
| Manage categories, merge/rename locations | Yes | No | No |
| Manage own passkeys & notification channels | Yes | Yes | Yes |
| Create/disable users, import CSV catalog, configure LLM | Yes | No | No |

### Authentication Flow
1. **First-Run Setup:** If the `users` table is empty, `GET /api/v1/setup/status` returns `needs_setup: true` and only `POST /api/v1/setup` is unlocked to bootstrap the first `admin`.
2. **Passwords:** Hashed with **Argon2id**; login issues an opaque random session token stored SHA-256 hashed in `sessions` and delivered via an `HttpOnly`, `SameSite=Lax` cookie.
3. **Passkeys (WebAuthn):** Users enroll one or more passkeys via `go-webauthn` (`begin`/`finish` registration & login ceremonies).
4. **Onboarding Household Members:** Admins create user accounts or single-use invite links (`invites` table) so family members set their own password and register device passkeys.
5. **OIDC Readiness:** User identities allow linking external `oidc_subject` + `oidc_issuer` in a future iteration without schema rewrites.

---

## 3. Domain Model & Composition Grouping

### Hierarchy
```text
Therapeutic Category (e.g., Pain Meds)
  └── Composition Group: Exact Ingredient(s) + Strength (e.g., Paracetamol 650mg)
        ├── Brand Product (e.g., Dolo 650 — Tablet)
        │     ├── Batch #1: 12 tablets | EXP 03/2027 | Kitchen Cabinet  <-- FEFO #1
        │     └── Batch #2: 15 tablets | EXP 11/2027 | Bedroom Box
        └── Brand Product (e.g., Calpol 650 — Tablet)
              └── Batch #3: 10 tablets | EXP 06/2027 | Travel Pouch
```

### Normalization Rules
- **Exact Ingredient + Strength Grouping:**
  - `Paracetamol 650mg` and `Paracetamol 500mg` belong to **separate** composition groups so FEFO sorting only prioritizes interchangeable doses.
  - Combination drugs (e.g., `Amoxicillin 500mg + Clavulanic Acid 125mg`) are canonicalized by sorting `(ingredient_name_lower, normalized_strength)` alphabetically and joining into a deterministic `canonical_key` (e.g., `amoxicillin:500mg|clavulanic acid:125mg`).
  - Individual constituent ingredients are also indexed in `composition_ingredients` so searching `"Paracetamol"` finds both `Paracetamol 650mg` and combination drugs like `Aceclofenac 100mg + Paracetamol 325mg`.
- **Therapeutic Categories:** Pre-seeded defaults (`Pain & Fever`, `Stomach & Digestion`, `Antibiotics`, `Supplements & Vitamins`, `Allergy & Cold`, `Skin & Topical`, `Eye & Ear`, `First Aid`, `Chronic / Daily`, `Other`) customizable by Admins; **one primary category per composition group**.
- **Expiry Representation (`MM/YYYY`):**
  - Stored as `YYYY-MM` (`CHAR(7)`), e.g. `2027-08`, allowing exact lexicographical FEFO ordering (`ORDER BY expiry_ym ASC`).
  - Effective expiry boundary is the **last day of `expiry_ym`** (e.g., `2027-08-31`) when evaluating `90d`, `30d`, `expiry_month`, or `expired` status.
- **Quantity & Low Stock:**
  - Stored per batch as numeric `quantity` (`REAL`) + `unit` (`tablets`, `capsules`, `ml`, `bottles`, `tubes`, `sachets`, `drops`, etc.), assisted in the UI by a `"packs × pack_size"` calculator and `-1` / custom deduct actions.
  - `low_stock_threshold` lives on `composition_groups` and evaluates against `SUM(batches.quantity)` across all `active` batches in that group.
- **Storage Locations:** Managed flat table (`locations`) attached per batch, with optional `sub_note` (e.g., `"Top shelf"`).
- **Batch Lifecycle & Activity Log:**
  - Reaching `0` quantity or explicitly disposing an expired batch transitions `status` to `archived` or `disposed` (soft-archived, hidden from active shelves, enabling 1-click **Restock**).
  - `activity_logs` records `add`, `consume`, `restock`, `edit`, and `dispose` events with `user_id`, `delta_qty`, and timestamp.

---

## 4. India-Focused Hybrid Lookup & Scanner Pipeline

```text
User Input (Brand Name OR Barcode/QR Scan)
   │
   ├─► 1. Parse GS1/QR (if scanned): extract GTIN (01), Expiry YYMMDD->MM/YYYY (17), Batch (10)
   │
   ├─► 2. Check Household `products` (exact barcode/GTIN or brand match)
   │        └─ Hit: auto-fill product, composition group & category
   │
   ├─► 3. Search Local Indian Drug Catalog (`catalog_drugs_fts` via FTS5)
   │        └─ Hit(s): rank best matches and return composition + strength + form
   │
   ├─► 4. Optional LLM Fallback (OpenAI-compatible endpoint)
   │        └─ Prompt includes Indian market context + current Therapeutic Categories list
   │        └─ Returns JSON: ingredients[], strengths[], dosage_form, suggested_category
   │
   └─► 5. User Confirms / Edits in Web UI ──► Saves Product + Composition Group + Batch
                                         └─► Auto-caches brand & composition into `catalog_drugs`
```

- **Unified Catalog Cache & Symmetric CSV Format:** Bulk Indian CSV imports go into `catalog_drugs` + `catalog_drugs_fts` (separate from active household inventory), and every user-confirmed medicine saved via `POST /batches` (manual or LLM-resolved) is also upserted into `catalog_drugs` for future lookups.
  - **Same Format Import & Export:** Canonical export (`GET /admin/catalog/export.csv`) and import (`POST /admin/catalog/import`) share the exact same 7-column CSV schema (`brand_name,composition_raw,manufacturer,dosage_form,pack_size,suggested_category,barcode`).
  - **Merge Into Existing CSV:** Uploading an existing CSV file (either canonical or an external Indian dataset format like `name,short_composition1,short_composition2,...`) to `POST /admin/catalog/export` preserves all existing rows and columns verbatim and appends only newly cached entries formatted to match that file's layout.
- **Vision-LLM Extensibility:** The lookup service exposes a clean `Resolver` interface so uploading a strip photo to extract printed text (`brand_name`, `composition`, `MM/YYYY`) via a vision-capable model can plug directly into step 3/4 later without schema changes.

---

## 5. SQLite Database Schema (`001_init.sql`)

All timestamps are UTC ISO-8601 (`TEXT`). Foreign keys are enforced (`PRAGMA foreign_keys = ON; PRAGMA journal_mode = WAL;`).

```sql
CREATE TABLE users (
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

CREATE TABLE passkey_credentials (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    credential_id BLOB NOT NULL UNIQUE,
    public_key BLOB NOT NULL,
    attestation_type TEXT NOT NULL,
    aaguid BLOB,
    sign_count INTEGER NOT NULL DEFAULT 0,
    clone_warning INTEGER NOT NULL DEFAULT 0,
    transports TEXT, -- JSON array
    label TEXT NOT NULL DEFAULT 'Passkey',
    created_at TEXT NOT NULL,
    last_used_at TEXT
);

CREATE TABLE sessions (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    token_hash TEXT NOT NULL UNIQUE,
    expires_at TEXT NOT NULL,
    created_at TEXT NOT NULL
);

CREATE TABLE invites (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    token_hash TEXT NOT NULL UNIQUE,
    role TEXT NOT NULL CHECK (role IN ('admin', 'member', 'viewer')),
    created_by INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    expires_at TEXT NOT NULL,
    used_by INTEGER REFERENCES users(id) ON DELETE SET NULL,
    used_at TEXT,
    created_at TEXT NOT NULL
);

CREATE TABLE categories (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL UNIQUE,
    slug TEXT NOT NULL UNIQUE,
    icon TEXT NOT NULL DEFAULT 'pill',
    color TEXT NOT NULL DEFAULT '#0d9488',
    sort_order INTEGER NOT NULL DEFAULT 0,
    created_at TEXT NOT NULL
);

CREATE TABLE locations (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL UNIQUE,
    description TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL
);

CREATE TABLE composition_groups (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    category_id INTEGER NOT NULL REFERENCES categories(id),
    canonical_key TEXT NOT NULL UNIQUE,
    display_name TEXT NOT NULL, -- e.g. "Paracetamol 650mg"
    dosage_form TEXT NOT NULL DEFAULT '',
    low_stock_threshold REAL,
    low_stock_unit TEXT NOT NULL DEFAULT '',
    notes TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE TABLE composition_ingredients (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    composition_group_id INTEGER NOT NULL REFERENCES composition_groups(id) ON DELETE CASCADE,
    ingredient_name TEXT NOT NULL,
    ingredient_norm TEXT NOT NULL,
    strength TEXT NOT NULL DEFAULT '',
    sort_order INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX idx_comp_ing_norm ON composition_ingredients(ingredient_norm);

CREATE TABLE products (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    composition_group_id INTEGER NOT NULL REFERENCES composition_groups(id),
    brand_name TEXT NOT NULL,
    brand_norm TEXT NOT NULL,
    manufacturer TEXT NOT NULL DEFAULT '',
    dosage_form TEXT NOT NULL DEFAULT '',
    default_unit TEXT NOT NULL DEFAULT 'tablets',
    default_pack_size REAL,
    barcode TEXT, -- EAN-13 / GTIN-14
    source TEXT NOT NULL DEFAULT 'manual', -- manual | catalog | llm
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
CREATE UNIQUE INDEX idx_products_barcode ON products(barcode) WHERE barcode IS NOT NULL AND barcode <> '';
CREATE INDEX idx_products_brand_norm ON products(brand_norm);

CREATE TABLE batches (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    product_id INTEGER NOT NULL REFERENCES products(id) ON DELETE CASCADE,
    location_id INTEGER NOT NULL REFERENCES locations(id),
    sub_note TEXT NOT NULL DEFAULT '',
    batch_number TEXT NOT NULL DEFAULT '',
    expiry_ym TEXT NOT NULL, -- YYYY-MM
    quantity REAL NOT NULL,
    initial_quantity REAL NOT NULL,
    unit TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'archived', 'disposed')),
    added_by INTEGER REFERENCES users(id) ON DELETE SET NULL,
    archived_at TEXT,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
CREATE INDEX idx_batches_status_expiry ON batches(status, expiry_ym);
CREATE INDEX idx_batches_product ON batches(product_id);
CREATE INDEX idx_batches_location ON batches(location_id);

CREATE TABLE activity_logs (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    batch_id INTEGER REFERENCES batches(id) ON DELETE SET NULL,
    product_id INTEGER REFERENCES products(id) ON DELETE SET NULL,
    user_id INTEGER REFERENCES users(id) ON DELETE SET NULL,
    action TEXT NOT NULL CHECK (action IN ('add', 'consume', 'restock', 'edit', 'dispose')),
    delta_quantity REAL NOT NULL DEFAULT 0,
    details TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL
);
CREATE INDEX idx_activity_created ON activity_logs(created_at DESC);

CREATE TABLE catalog_drugs (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    brand_name TEXT NOT NULL,
    composition_raw TEXT NOT NULL,
    manufacturer TEXT NOT NULL DEFAULT '',
    dosage_form TEXT NOT NULL DEFAULT '',
    pack_size TEXT NOT NULL DEFAULT '',
    suggested_category TEXT NOT NULL DEFAULT '',
    barcode TEXT NOT NULL DEFAULT ''
);

CREATE VIRTUAL TABLE catalog_drugs_fts USING fts5(
    brand_name,
    composition_raw,
    content='catalog_drugs',
    content_rowid='id',
    tokenize='unicode61'
);

CREATE TABLE user_notification_channels (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    channel_type TEXT NOT NULL, -- ntfy | gotify | telegram | discord | smtp | webhook
    label TEXT NOT NULL,
    target_url TEXT NOT NULL, -- Shoutrrr URL or webhook URL (encrypted/protected at rest or env-keyed)
    digest_frequency TEXT NOT NULL DEFAULT 'daily' CHECK (digest_frequency IN ('daily', 'weekly', 'disabled')),
    lead_days_csv TEXT NOT NULL DEFAULT '90,30,0',
    notify_low_stock INTEGER NOT NULL DEFAULT 1,
    is_enabled INTEGER NOT NULL DEFAULT 1,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE TABLE notification_log (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    channel_id INTEGER NOT NULL REFERENCES user_notification_channels(id) ON DELETE CASCADE,
    alert_key TEXT NOT NULL, -- e.g. "batch:42:30d:2027-08" or "group:7:low:2026-12-17"
    sent_at TEXT NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('sent', 'failed')),
    error_message TEXT NOT NULL DEFAULT ''
);
CREATE UNIQUE INDEX idx_notif_dedup ON notification_log(user_id, alert_key) WHERE status = 'sent';

CREATE TABLE system_settings (
    key TEXT PRIMARY KEY,
    value TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
```

---

## 6. REST API Surface (`/api/v1`)

| Domain | Key Endpoints |
| --- | --- |
| **Health & Setup** | `GET /health`, `GET /setup/status`, `POST /setup` |
| **Auth & Passkeys** | `POST /auth/login`, `POST /auth/logout`, `GET /auth/me`, `POST /auth/passkeys/register/begin`, `POST /auth/passkeys/register/finish`, `POST /auth/passkeys/login/begin`, `POST /auth/passkeys/login/finish` |
| **Users & Invites** | `GET /users`, `POST /users`, `PATCH /users/:id`, `POST /invites`, `POST /invites/accept` |
| **Categories & Locations** | `GET/POST /categories`, `PATCH/DELETE /categories/:id`, `GET/POST /locations`, `PATCH/DELETE /locations/:id`, `POST /locations/merge` |
| **Lookup & Catalog** | `GET /lookup?q=&barcode=`, `POST /lookup/llm`, `GET /admin/catalog/stats`, `POST /admin/catalog/import`, `GET /admin/catalog/export.csv`, `POST /admin/catalog/export`, `DELETE /admin/catalog` |
| **Inventory & FEFO** | `GET /dashboard`, `GET /inventory` (grouped Category → Composition+Strength → FEFO Batches), `POST /batches`, `PATCH /batches/:id`, `POST /batches/:id/consume`, `POST /batches/:id/restock`, `POST /batches/:id/dispose`, `PATCH /groups/:id` |
| **Notifications & Settings** | `GET/POST /me/notifications`, `PATCH/DELETE /me/notifications/:id`, `POST /me/notifications/:id/test`, `GET/PATCH /admin/settings` |
| **Activity & Backup** | `GET /activity`, `GET /export/inventory.json`, `GET /admin/backup.db` |

---

## 7. Repository & Deployment Layout

```text
medicine_tracker/
├── DESIGN.md
├── Dockerfile                 # Multi-stage: Node (Vite build) -> Go binary -> Alpine/Distroless
├── compose.yaml               # Single runtime service + /data volume
├── .env.example
├── Makefile
├── backend/                   # Go module (Chi, modernc.org/sqlite, go-webauthn, shoutrrr, cron)
│   ├── cmd/server/main.go
│   └── internal/
│       ├── api/               # HTTP router, middleware, handlers, SPA static serving
│       ├── auth/              # Argon2id, session cookies, WebAuthn
│       ├── config/            # Env configuration
│       ├── db/                # SQLite connection, WAL, embedded SQL migrations
│       ├── lookup/            # GS1 parser, FTS5 catalog search, OpenAI-compatible client
│       ├── model/             # Domain structs & canonical composition normalization
│       ├── notify/            # Shoutrrr & webhook sender
│       └── scheduler/         # Daily/weekly FEFO & low-stock digest evaluator
└── frontend/                  # Vite + React + TypeScript + Tailwind CSS
    └── src/
        ├── api/               # Typed REST client
        ├── components/        # Layout, ScannerModal, BatchCard, CategoryGroup
        ├── pages/             # Dashboard, Inventory, AddMedicine, Settings, Login
        └── types/
```
