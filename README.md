# Medicine Tracker

A self-hosted household medicine inventory, composition grouper, FEFO (First-Expired, First-Out) batch tracker, and expiry notification system built with **Go**, **SQLite (WAL + FTS5)**, and **React + TypeScript**.

Designed primarily for household setups and Indian medicine packaging (`MM/YYYY` blister-pack expiries, brand-to-composition resolution, multi-ingredient drugs, and GS1/QR/EAN scanning).

See [DESIGN.md](./DESIGN.md) for the complete system architecture, database schema, and REST API specification.

---

## Key Features

- **Composition-Based Grouping (`Category → Exact Ingredient + Strength`)**
  - Medicines are grouped under customizable therapeutic categories (*Pain & Fever*, *Stomach & Digestion*, *Antibiotics*, *Supplements & Vitamins*, etc.) and strictly by exact normalized active ingredient(s) + strength (for example, `Paracetamol 650mg` and `Paracetamol 500mg` stay distinct groups for safe dosing, while combination drugs like *Pan-D* or *Augmentin 625* canonicalize regardless of ingredient order).
- **FEFO Batch Tracking & Storage Locations**
  - Track multiple brands and batches per composition group, each with `MM/YYYY` expiry, numeric quantity + unit (`packs × size` calculator at entry), storage location (*Medicine Box*, *Kitchen Cabinet*, *Refrigerator*, etc.), and shelf sub-notes.
  - Earliest-expiring active batches are automatically highlighted **Use First (FEFO)** alongside their storage location.
  - Supports `-1` and custom amount deduction, inline editing, soft-archiving at `0` quantity, **1-click Restock**, disposal tracking, and an **Activity** audit log.
- **Photo / Document OCR Extraction (`PNG`, `JPG`, `HEIF/HEIC`, `TIFF`, `PDF`)**
  - Snap live camera photos (front + back of blister strips) or drag-and-drop / upload images and PDFs in **Add Med** (`POST /api/v1/lookup/image`), extracting brand name, active ingredients + strengths, `MM/YYYY` expiry, batch number, dosage form, pack size, and category — automatically enriched against your local catalog.
- **Two-Section AI & ACP Backend Configuration (Admin Settings)**
  - **Section 1 — Cloud API Key Providers:** Configure API keys, models, and base URLs for **OpenAI**, **Anthropic**, **Google Gemini**, **xAI**, **Meta AI Muse**, **OpenRouter**, and custom **OpenAI-Compatible Endpoints** (Ollama, vLLM, LM Studio, Fireworks).
  - **Section 2 — Local ACP / CLI Bindings (inspired by `t3-code`):** Drive authenticated local CLI agents over stdio JSON-RPC in isolated read-only mode — **Codex CLI** (`codex app-server` `thread/start` + `turn/start` `localImage`, `codex-acp`, or `codex exec`), **Claude Code** (`claude -p stream-json` or `claude-agent-acp`), **Grok Build** (`grok agent stdio` with image capability override), **Antigravity CLI** (`agy acp`), and **OpenCode** (`opencode acp`).
- **India-Focused Hybrid Lookup, Auto-Cache & Symmetric CSV Sync**
  - Searches your household products first, then an Admin-importable local SQLite FTS5 drug catalog (`catalog_drugs_fts`), with an optional **OpenAI-compatible LLM** fallback (Ollama, OpenAI, Gemini, OpenRouter).
  - Every confirmed medicine saved (manual or AI-resolved) is automatically cached in `catalog_drugs`.
  - **Same-format Import & Export:** Export your cache in the exact 7-column CSV schema (`brand_name,composition_raw,manufacturer,dosage_form,pack_size,suggested_category,barcode`) that imports back losslessly, **or upload an initial CSV file to merge newly cached entries into it** while preserving the original file's headers, extra columns, and rows.
- **Barcode & GS1 QR Scanner**
  - Camera scanner using native `BarcodeDetector` with automatic `@zxing/browser` fallback (QR, DataMatrix, EAN-13, EAN-8, UPC-A, Code 128), parsing GS1 Application Identifiers (`01` GTIN, `17` expiry `YYMMDD`, `10` batch number).
- **Shared Household RBAC & Passkeys**
  - Shared household inventory with `admin`, `member`, and `viewer` (read-only) roles, single-use invite links, Argon2id password hashing, HTTP-only session cookies, and **WebAuthn Passkeys** (`go-webauthn`).
- **Scheduled Expiry & Low-Stock Push Alerts**
  - Background scheduler checks configurable lead times (e.g. `90,30,0` days + expired) and group-level low-stock thresholds, sending deduplicated daily or weekly digests per user via **ntfy**, **HTTP Webhooks**, or **Shoutrrr** (`gotify://`, `telegram://`, `discord://`, `smtp://`).

---

## Tech Stack & Architecture

- **Backend:** Go (`chi`, pure-Go `modernc.org/sqlite` with WAL + FTS5, `go-webauthn`, `shoutrrr`)
- **Frontend:** React 19, TypeScript, Vite, Tailwind CSS v4, `@simplewebauthn/browser`, `@zxing/browser`
- **Packaging:** Split `backend/` and `frontend/` directories compiled via multi-stage [Dockerfile](./Dockerfile) into a **single runtime container** where Go serves `/api/v1/*` and the static SPA from `/`.

---

## Prerequisites

### For Docker Deployment (Recommended)
- Docker Engine (`24+`) and Docker Compose v2 (`docker compose`)
- A reverse proxy with HTTPS/TLS (Caddy, Traefik, Nginx, or Tailscale Serve) if deploying outside `localhost` — **required by browsers for WebAuthn Passkeys and camera access**.

### For Bare-Metal Build or Local Development
- **Go** `1.27+` (no C compiler/CGO required; SQLite is pure Go)
- **Node.js** `22+` and **npm**

---

## Step-by-Step Deployment (Docker Compose — Recommended)

### Step 1: Clone the Repository
```bash
git clone <your-repo-url> medicine_tracker
cd medicine_tracker
```

### Step 2: Create and Configure `.env`
Copy the template file and edit it for your environment:
```bash
cp .env.example .env
```

Example production `.env` (assuming you host at `https://meds.example.com`):
```dotenv
PORT=8080
DB_PATH=/data/medtracker.db

# Must be true when accessed over HTTPS
COOKIE_SECURE=true
SESSION_TTL_HOURS=720

# Must match your HTTPS reverse-proxy hostname and origin (no trailing slash)
WEBAUTHN_RP_ID=meds.example.com
WEBAUTHN_RP_NAME=Medicine Tracker
WEBAUTHN_ORIGIN=https://meds.example.com

# Check alerts every 60 minutes
SCHEDULER_INTERVAL_MINUTES=60

# Optional: OpenAI-compatible LLM fallback (leave blank to disable)
LLM_BASE_URL=
LLM_API_KEY=
LLM_MODEL=
```

> **Note for LAN / `http://localhost` testing:** Keep `COOKIE_SECURE=false`, `WEBAUTHN_RP_ID=localhost`, and `WEBAUTHN_ORIGIN=http://localhost:8080`. Avoid plain HTTP on a non-localhost IP address if you intend to use Passkeys or camera scanning, as browsers block WebAuthn and `getUserMedia` on insecure origins.

#### Environment Variable Reference

| Variable | Default | Description |
| --- | --- | --- |
| `PORT` | `8080` | HTTP port listened on inside the container/process |
| `DB_PATH` | `./data/medtracker.db` (`/data/medtracker.db` in Docker) | SQLite database path (WAL files are created alongside it) |
| `STATIC_DIR` | `./frontend/dist` (`/app/frontend/dist` in Docker) | Directory containing the built React SPA |
| `SESSION_COOKIE_NAME` | `medtracker_session` | Name of the `HttpOnly` session cookie |
| `SESSION_TTL_HOURS` | `720` | Session cookie lifetime in hours (30 days) |
| `COOKIE_SECURE` | `false` | Set `true` behind an HTTPS reverse proxy |
| `WEBAUTHN_RP_ID` | `localhost` | Relying Party domain (hostname only, no port or scheme) |
| `WEBAUTHN_RP_NAME` | `Medicine Tracker` | Display name shown in passkey prompts |
| `WEBAUTHN_ORIGIN` | `http://localhost:8080` | Comma-separated permitted origins (e.g. `https://meds.example.com`) |
| `SCHEDULER_INTERVAL_MINUTES` | `60` | How often the alert scheduler runs `RunOnce` |
| `LLM_BASE_URL` | *(empty)* | Optional OpenAI-compatible `/v1` base URL (can also be set in Admin UI) |
| `LLM_API_KEY` | *(empty)* | Optional API key for the LLM endpoint (can also be set in Admin UI) |
| `LLM_MODEL` | *(empty)* | Optional model ID (can also be set in Admin UI) |

### Step 3: Build and Start the Container
```bash
docker compose up -d --build
```

Verify the container is healthy and database migrations ran:
```bash
docker compose ps
curl -fsS http://127.0.0.1:8080/api/v1/health
```
Expected response:
```json
{"migration":"004_ai_providers.sql","status":"ok"}
```

To inspect container logs:
```bash
docker compose logs -f medicine-tracker
```

### Step 4: Configure Your Reverse Proxy (HTTPS)
Point your reverse proxy to `http://127.0.0.1:8080`. Ensure `COOKIE_SECURE=true`, `WEBAUTHN_RP_ID`, and `WEBAUTHN_ORIGIN` in `.env` match your public HTTPS URL.

#### Option A: Caddy (`Caddyfile`)
```caddyfile
meds.example.com {
    reverse_proxy 127.0.0.1:8080
}
```

#### Option B: Nginx
```nginx
server {
    listen 443 ssl http2;
    server_name meds.example.com;

    # ssl_certificate / ssl_certificate_key ...
    client_max_body_size 64m; # Allows uploading large Indian medicine CSV catalogs

    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
    }
}
```

> **Reverse proxy upload limit:** If using Nginx or Traefik, allow at least `64 MB` request bodies if you plan to upload large Indian medicine CSV catalogs.

#### Option C: Tailscale Serve (Private Tailnet HTTPS)
```bash
tailscale serve --bg 8080
```
Set `COOKIE_SECURE=true`, `WEBAUTHN_RP_ID=<your-node>.<your-tailnet>.ts.net`, and `WEBAUTHN_ORIGIN=https://<your-node>.<your-tailnet>.ts.net` in `.env`, then restart with `docker compose up -d`.

---

## Alternative: Bare-Metal / `systemd` Installation

If you prefer running directly on a Linux host or Raspberry Pi without Docker:

1. **Build the frontend and Go binary:**
   ```bash
   cd frontend && npm ci && cd ..
   make build
   ```
   This builds `frontend/dist` and compiles a static Go binary at `backend/bin/medtracker`.

2. **Install files and create service user:**
   ```bash
   sudo useradd --system --create-home --shell /usr/sbin/nologin medtracker
   sudo mkdir -p /opt/medtracker/frontend /var/lib/medtracker
   sudo cp backend/bin/medtracker /opt/medtracker/medtracker
   sudo cp -r frontend/dist /opt/medtracker/frontend/dist
   sudo chown -R medtracker:medtracker /opt/medtracker /var/lib/medtracker
   ```

3. **Create `/etc/medtracker.env`** (using the variables in `.env.example`, with `DB_PATH=/var/lib/medtracker/medtracker.db` and `STATIC_DIR=/opt/medtracker/frontend/dist`).

4. **Create `/etc/systemd/system/medtracker.service`:**
   ```ini
   [Unit]
   Description=Medicine Tracker
   After=network-online.target
   Wants=network-online.target

   [Service]
   User=medtracker
   Group=medtracker
   EnvironmentFile=/etc/medtracker.env
   WorkingDirectory=/opt/medtracker
   ExecStart=/opt/medtracker/medtracker
   Restart=on-failure
   RestartSec=5

   [Install]
   WantedBy=multi-user.target
   ```

5. **Enable and start:**
   ```bash
   sudo systemctl daemon-reload
   sudo systemctl enable --now medtracker
   sudo systemctl status medtracker
   ```

---

## Local Development & Running Tests

1. **Start the backend** (runs SQLite migrations automatically into `./data/medtracker.db`):
   ```bash
   WEBAUTHN_ORIGIN="http://localhost:5173,http://localhost:8080" make dev-backend
   ```
   *(Including `http://localhost:5173` in `WEBAUTHN_ORIGIN` lets you test Passkeys through the Vite dev server.)*

2. **Install frontend dependencies and start Vite dev server** (proxies `/api` to `:8080`):
   ```bash
   cd frontend && npm install && npm run dev
   ```

3. **Open the app** at `http://localhost:5173`.

4. **Run automated tests and build checks:**
   ```bash
   make test
   ```
   Or run uncached Go tests directly:
   ```bash
   cd backend && go test -v -count=1 ./...
   ```

---

## Post-Install Configuration Walkthrough

1. **Initialize Admin Account:**
   - Open the web UI (`https://meds.example.com` or `http://localhost:8080`).
   - Because the database starts with zero users, you are prompted to create the initial `admin` account (username, display name, password).
2. **Register a Passkey & Add Household Members:**
   - Open **Settings → My Passkeys (WebAuthn)** to register your phone/laptop passkey.
   - Under **Household Users & Invites**, create accounts directly or generate a single-use invite link (`?invite=<token>`) with `member` or `viewer` (read-only) permissions.
3. **Import Your Indian Medicine CSV Catalog (Optional):**
   - Go to **Settings → Indian Medicine CSV Catalog & Cache**.
   - Upload a CSV using either:
     - **Canonical format:** `brand_name,composition_raw,manufacturer,dosage_form,pack_size,suggested_category,barcode`
     - **Common Indian dataset headers** (auto-detected): `name`, `short_composition1`, `short_composition2`, `type`, `manufacturer_name`, `pack_size_label`
     - Or expand **Optional: customize CSV column header names** to specify custom headers.
   - Any new medicine you confirm and save via **Add Med** is also automatically cached into `catalog_drugs`.
   - Use **Export Cache CSV** for a clean canonical CSV, or select an existing CSV file and click **Merge & Export CSV** to append only newly cached medicines into that file while keeping its original columns and rows intact.
4. **Configure AI Vision & ACP Backends (Optional):**
   - Under **Settings → Vision & Medicine Extraction Backends (Admin)**, select either:
     - **Section 1: Cloud API Key Providers** — enable and enter an API key + model for **OpenAI**, **Anthropic**, **Google Gemini**, **xAI**, **Meta AI Muse**, **OpenRouter**, or **OpenAI-Compatible Endpoint** (e.g., **Ollama** on host `http://host.docker.internal:11434/v1` with `qwen2.5vl:7b`).
     - **Section 2: ACP / CLI Bindings** — select **Codex CLI** (`codex app-server`, `codex-acp`, or `codex exec`), **Claude Code** (`claude` stream-json or `claude-agent-acp`), **Grok Build** (`grok agent stdio`), **Antigravity CLI** (`agy acp`), or **OpenCode** (`opencode acp`).
   - Click **Test** / **Probe** to verify API connectivity or spawn a live `initialize` handshake before saving.
5. **Configure Expiry & Low-Stock Notifications:**
   - Each household user configures their own channels under **Settings → My Expiry & Low-Stock Notification Channels**:
     - **ntfy:** `https://ntfy.sh/<your-secret-topic>` (or self-hosted `https://ntfy.example.com/<topic>`)
     - **Webhook:** `https://example.com/webhook` (receives JSON `{"title": "...", "body": "..."}`)
     - **Gotify / Telegram / Discord / SMTP:** Shoutrrr URLs (`gotify://host/token`, `telegram://token@telegram?chats=@id`, `discord://token@id`, `smtp://user:pass@host:port/?from=...&to=...`)
   - Click **Test** to verify delivery immediately.

---

## Backups, Restore & Upgrades

### Creating Backups
- **From Web UI (Admin):** Go to **Settings → Backups & Data Export** to download:
  - **SQLite Backup (`.db`):** Consistent hot snapshot generated via SQLite `VACUUM INTO`.
  - **Export JSON:** Portable snapshot of all household batches and metadata.
- **From Host (Docker Volume):**
  ```bash
  docker run --rm \
    -v medicine_tracker_medtracker_data:/data:ro \
    -v "$(pwd)":/backup \
    alpine tar czf /backup/medtracker-data-backup.tar.gz -C /data .
  ```

### Restoring a Backup
Stop the container, copy your backup `.db` file to `/data/medtracker.db` inside the volume (removing any old `.db-wal` / `.db-shm` files), and start the container again:
```bash
docker compose down
docker run --rm \
  -v medicine_tracker_medtracker_data:/data \
  -v "$(pwd)":/backup \
  alpine sh -c "rm -f /data/medtracker.db* && cp /backup/medtracker-backup.db /data/medtracker.db"
docker compose up -d
```

### Upgrading
Pull new changes and rebuild; embedded SQLite migrations run automatically on startup:
```bash
git pull
docker compose up -d --build
```

---

## Repository Structure

```text
medicine_tracker/
├── DESIGN.md                  # Full architecture & database schema design
├── Dockerfile                 # Multi-stage Node + Go build -> Alpine runtime
├── compose.yaml               # Docker Compose service & persistent /data volume
├── .env.example               # Environment variable template
├── Makefile                   # Local dev, test, and build targets
├── backend/                   # Go API server, SQLite migrations, scheduler, notifier
│   ├── cmd/server/main.go
│   └── internal/
│       ├── ai/                # Section 1 cloud API clients, Section 2 ACP/Codex stdio bindings, config
│       ├── api/               # Chi router, REST handlers, CSV sync, image upload, SPA serving
│       ├── auth/              # Argon2id passwords, sessions, WebAuthn Passkeys
│       ├── config/            # Environment configuration
│       ├── db/                # SQLite WAL + FTS5 setup & embedded SQL migrations
│       ├── lookup/            # GS1 parser, FTS5 catalog search, AI + catalog enrichment
│       ├── media/             # PNG/JPG/HEIC/HEIF/TIFF/PDF normalization & downscaling
│       ├── model/             # Domain models & canonical composition grouping
│       ├── notify/            # ntfy, webhook, and Shoutrrr sender
│       └── scheduler/         # Deduplicated daily/weekly digest evaluator
└── frontend/                  # React + TypeScript + Vite + Tailwind CSS v4 SPA
    └── src/
        ├── api/               # Typed REST API client
        ├── components/        # Layout, AISettingsSection, Barcode/Photo Snap ScannerModal
        ├── lib/               # Browser canvas downscaling, lazy HEIC/HEIF & PDF page rendering
        ├── pages/             # Dashboard, Inventory, AddMedicine, Activity, Settings, Login
        └── types/             # TypeScript API types
```
