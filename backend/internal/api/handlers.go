package api

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/swarup/medicine_tracker/backend/internal/auth"
	"github.com/swarup/medicine_tracker/backend/internal/db"
	"github.com/swarup/medicine_tracker/backend/internal/model"
)

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func decodeJSON(r *http.Request, dst any) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	return dec.Decode(dst)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	if err := s.db.PingContext(r.Context()); err != nil {
		writeError(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	ver, _ := db.CurrentMigrationVersion(s.db)
	writeJSON(w, http.StatusOK, map[string]any{
		"status":    "ok",
		"migration": ver,
	})
}

func (s *Server) handleSetupStatus(w http.ResponseWriter, r *http.Request) {
	var count int
	if err := s.db.QueryRowContext(r.Context(), `SELECT COUNT(1) FROM users`).Scan(&count); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to check setup status")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"needs_setup": count == 0})
}

func (s *Server) handleSetup(w http.ResponseWriter, r *http.Request) {
	var count int
	if err := s.db.QueryRowContext(r.Context(), `SELECT COUNT(1) FROM users`).Scan(&count); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to check users")
		return
	}
	if count > 0 {
		writeError(w, http.StatusConflict, "setup already completed")
		return
	}

	var req struct {
		Username    string `json:"username"`
		DisplayName string `json:"display_name"`
		Password    string `json:"password"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	username := strings.TrimSpace(strings.ToLower(req.Username))
	if username == "" {
		writeError(w, http.StatusBadRequest, "username is required")
		return
	}
	display := strings.TrimSpace(req.DisplayName)
	if display == "" {
		display = username
	}
	hash, err := auth.HashPassword(req.Password)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	now := time.Now().UTC().Format(time.RFC3339)
	res, err := s.db.ExecContext(r.Context(), `
		INSERT INTO users (username, display_name, password_hash, role, is_active, created_at, updated_at)
		VALUES (?, ?, ?, 'admin', 1, ?, ?)
	`, username, display, hash, now, now)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create admin user")
		return
	}
	userID, _ := res.LastInsertId()
	if err := s.auth.CreateSession(w, userID); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to start session")
		return
	}

	writeJSON(w, http.StatusCreated, model.User{
		ID:          userID,
		Username:    username,
		DisplayName: display,
		Role:        model.RoleAdmin,
		IsActive:    true,
		CreatedAt:   now,
	})
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	username := strings.TrimSpace(strings.ToLower(req.Username))

	var u model.User
	var pwHash sql.NullString
	var isActive int
	err := s.db.QueryRowContext(r.Context(), `
		SELECT id, username, display_name, password_hash, role, is_active, created_at
		FROM users
		WHERE username = ?
	`, username).Scan(&u.ID, &u.Username, &u.DisplayName, &pwHash, &u.Role, &isActive, &u.CreatedAt)
	if err != nil || isActive == 0 || !pwHash.Valid || !auth.VerifyPassword(req.Password, pwHash.String) {
		writeError(w, http.StatusUnauthorized, "invalid username or password")
		return
	}
	u.IsActive = true

	if err := s.auth.CreateSession(w, u.ID); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create session")
		return
	}
	writeJSON(w, http.StatusOK, u)
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	s.auth.ClearSession(w, r)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFromContext(r.Context())
	writeJSON(w, http.StatusOK, u)
}

func (s *Server) handleListCategories(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.QueryContext(r.Context(), `
		SELECT id, name, slug, icon, color, sort_order
		FROM categories
		ORDER BY sort_order ASC, name ASC
	`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list categories")
		return
	}
	defer rows.Close()

	cats := make([]model.Category, 0)
	for rows.Next() {
		var c model.Category
		if err := rows.Scan(&c.ID, &c.Name, &c.Slug, &c.Icon, &c.Color, &c.SortOrder); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to scan category")
			return
		}
		cats = append(cats, c)
	}
	writeJSON(w, http.StatusOK, map[string]any{"categories": cats})
}

func (s *Server) handleCreateCategory(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name      string `json:"name"`
		Icon      string `json:"icon"`
		Color     string `json:"color"`
		SortOrder int    `json:"sort_order"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}
	slug := strings.ToLower(strings.ReplaceAll(name, " ", "-"))
	if req.Icon == "" {
		req.Icon = "pill"
	}
	if req.Color == "" {
		req.Color = "#0d9488"
	}
	now := time.Now().UTC().Format(time.RFC3339)

	res, err := s.db.ExecContext(r.Context(), `
		INSERT INTO categories (name, slug, icon, color, sort_order, created_at)
		VALUES (?, ?, ?, ?, ?, ?)
	`, name, slug, req.Icon, req.Color, req.SortOrder, now)
	if err != nil {
		writeError(w, http.StatusConflict, "category already exists")
		return
	}
	id, _ := res.LastInsertId()
	writeJSON(w, http.StatusCreated, model.Category{
		ID: id, Name: name, Slug: slug, Icon: req.Icon, Color: req.Color, SortOrder: req.SortOrder,
	})
}

func (s *Server) handleListLocations(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.QueryContext(r.Context(), `SELECT id, name, description FROM locations ORDER BY name ASC`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list locations")
		return
	}
	defer rows.Close()

	locs := make([]model.Location, 0)
	for rows.Next() {
		var l model.Location
		if err := rows.Scan(&l.ID, &l.Name, &l.Description); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to scan location")
			return
		}
		locs = append(locs, l)
	}
	writeJSON(w, http.StatusOK, map[string]any{"locations": locs})
}

func (s *Server) handleCreateLocation(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name        string `json:"name"`
		Description string `json:"description"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}
	now := time.Now().UTC().Format(time.RFC3339)
	res, err := s.db.ExecContext(r.Context(), `
		INSERT INTO locations (name, description, created_at) VALUES (?, ?, ?)
	`, name, strings.TrimSpace(req.Description), now)
	if err != nil {
		writeError(w, http.StatusConflict, "location already exists")
		return
	}
	id, _ := res.LastInsertId()
	writeJSON(w, http.StatusCreated, model.Location{
		ID: id, Name: name, Description: strings.TrimSpace(req.Description),
	})
}

func (s *Server) handleLookup(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("q")
	barcode := r.URL.Query().Get("barcode")
	resp, err := s.lookup.Search(r.Context(), q, barcode)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "lookup failed")
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleLookupLLM(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Query string `json:"query"`
	}
	if err := decodeJSON(r, &req); err != nil || strings.TrimSpace(req.Query) == "" {
		writeError(w, http.StatusBadRequest, "query is required")
		return
	}

	rows, err := s.db.QueryContext(r.Context(), `SELECT name FROM categories ORDER BY sort_order ASC`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load categories")
		return
	}
	defer rows.Close()
	var catNames []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err == nil {
			catNames = append(catNames, name)
		}
	}

	suggestion, err := s.lookup.SuggestWithLLM(r.Context(), req.Query, catNames)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, suggestion)
}

func (s *Server) handleCreateBatch(w http.ResponseWriter, r *http.Request) {
	var req struct {
		BrandName         string                  `json:"brand_name"`
		Ingredients       []model.IngredientInput `json:"ingredients"`
		CategoryID        int64                   `json:"category_id"`
		DosageForm        string                  `json:"dosage_form"`
		Barcode           string                  `json:"barcode"`
		LocationID        int64                   `json:"location_id"`
		SubNote           string                  `json:"sub_note"`
		BatchNumber       string                  `json:"batch_number"`
		Expiry            string                  `json:"expiry"`
		Quantity          float64                 `json:"quantity"`
		Unit              string                  `json:"unit"`
		LowStockThreshold *float64                `json:"low_stock_threshold"`
		Source            string                  `json:"source"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	brand := strings.TrimSpace(req.BrandName)
	if brand == "" {
		writeError(w, http.StatusBadRequest, "brand_name is required")
		return
	}
	if req.CategoryID <= 0 || req.LocationID <= 0 {
		writeError(w, http.StatusBadRequest, "category_id and location_id are required")
		return
	}
	if req.Quantity <= 0 {
		writeError(w, http.StatusBadRequest, "quantity must be greater than zero")
		return
	}
	unit := strings.TrimSpace(req.Unit)
	if unit == "" {
		unit = "tablets"
	}

	expiryYM, err := model.NormalizeExpiryYM(req.Expiry)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	canonKey, dispName, normIngs, err := model.CanonicalizeComposition(req.Ingredients)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	user, _ := auth.UserFromContext(r.Context())
	now := time.Now().UTC().Format(time.RFC3339)

	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to start transaction")
		return
	}
	defer tx.Rollback()

	// 1. Find or create composition_group by canonical_key.
	var groupID int64
	err = tx.QueryRowContext(r.Context(), `SELECT id FROM composition_groups WHERE canonical_key = ?`, canonKey).Scan(&groupID)
	if err == sql.ErrNoRows {
		res, err := tx.ExecContext(r.Context(), `
			INSERT INTO composition_groups (category_id, canonical_key, display_name, dosage_form, low_stock_threshold, low_stock_unit, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		`, req.CategoryID, canonKey, dispName, strings.TrimSpace(req.DosageForm), req.LowStockThreshold, unit, now, now)
		if err != nil {
			writeError(w, http.StatusBadRequest, "failed to create composition group")
			return
		}
		groupID, _ = res.LastInsertId()

		for idx, ing := range normIngs {
			if _, err := tx.ExecContext(r.Context(), `
				INSERT INTO composition_ingredients (composition_group_id, ingredient_name, ingredient_norm, strength, sort_order)
				VALUES (?, ?, ?, ?, ?)
			`, groupID, ing.Name, model.NormalizeIngredientName(ing.Name), ing.Strength, idx); err != nil {
				writeError(w, http.StatusInternalServerError, "failed to save composition ingredients")
				return
			}
		}
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to query composition group")
		return
	} else if req.LowStockThreshold != nil {
		_, _ = tx.ExecContext(r.Context(), `
			UPDATE composition_groups SET low_stock_threshold = ?, low_stock_unit = ?, updated_at = ? WHERE id = ?
		`, req.LowStockThreshold, unit, now, groupID)
	}

	// 2. Find or create product under composition_group.
	brandNorm := strings.ToLower(brand)
	var productID int64
	err = tx.QueryRowContext(r.Context(), `
		SELECT id FROM products WHERE composition_group_id = ? AND brand_norm = ?
	`, groupID, brandNorm).Scan(&productID)
	if err == sql.ErrNoRows {
		src := req.Source
		if src == "" {
			src = "manual"
		}
		var barcodePtr *string
		if b := strings.TrimSpace(req.Barcode); b != "" {
			barcodePtr = &b
		}
		res, err := tx.ExecContext(r.Context(), `
			INSERT INTO products (composition_group_id, brand_name, brand_norm, dosage_form, default_unit, barcode, source, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		`, groupID, brand, brandNorm, strings.TrimSpace(req.DosageForm), unit, barcodePtr, src, now, now)
		if err != nil {
			writeError(w, http.StatusConflict, "failed to create product (barcode may already belong to another product)")
			return
		}
		productID, _ = res.LastInsertId()
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to query product")
		return
	}

	// 3. Insert batch.
	res, err := tx.ExecContext(r.Context(), `
		INSERT INTO batches (product_id, location_id, sub_note, batch_number, expiry_ym, quantity, initial_quantity, unit, status, added_by, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'active', ?, ?, ?)
	`, productID, req.LocationID, strings.TrimSpace(req.SubNote), strings.TrimSpace(req.BatchNumber), expiryYM, req.Quantity, req.Quantity, unit, user.ID, now, now)
	if err != nil {
		writeError(w, http.StatusBadRequest, "failed to create batch")
		return
	}
	batchID, _ := res.LastInsertId()

	// 4. Record activity log.
	_, _ = tx.ExecContext(r.Context(), `
		INSERT INTO activity_logs (batch_id, product_id, user_id, action, delta_quantity, details, created_at)
		VALUES (?, ?, ?, 'add', ?, ?, ?)
	`, batchID, productID, user.ID, req.Quantity, fmt.Sprintf("%s (EXP %s)", brand, model.FormatExpiryMMYYYY(expiryYM)), now)

	// 5. Cache confirmed brand -> composition -> category mapping in catalog_drugs for future lookups & CSV export.
	var catName string
	_ = tx.QueryRowContext(r.Context(), `SELECT name FROM categories WHERE id = ?`, req.CategoryID).Scan(&catName)
	compRaw := model.FormatCompositionRaw(req.Ingredients)
	if compRaw != "" {
		if err := cacheProductInCatalogTx(r.Context(), tx, brand, compRaw, canonKey, strings.TrimSpace(req.DosageForm), catName, strings.TrimSpace(req.Barcode)); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to update lookup cache")
			return
		}
	}

	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to commit batch")
		return
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"batch_id":             batchID,
		"product_id":           productID,
		"composition_group_id": groupID,
		"canonical_key":        canonKey,
		"display_name":         dispName,
		"expiry_ym":            expiryYM,
	})
}

func (s *Server) handleConsumeBatch(w http.ResponseWriter, r *http.Request) {
	batchID, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || batchID <= 0 {
		writeError(w, http.StatusBadRequest, "invalid batch id")
		return
	}
	var req struct {
		Amount float64 `json:"amount"`
	}
	_ = decodeJSON(r, &req)
	if req.Amount <= 0 {
		req.Amount = 1
	}

	user, _ := auth.UserFromContext(r.Context())
	now := time.Now().UTC().Format(time.RFC3339)

	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to start transaction")
		return
	}
	defer tx.Rollback()

	var productID int64
	var qty float64
	var status string
	err = tx.QueryRowContext(r.Context(), `SELECT product_id, quantity, status FROM batches WHERE id = ?`, batchID).Scan(&productID, &qty, &status)
	if err == sql.ErrNoRows {
		writeError(w, http.StatusNotFound, "batch not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load batch")
		return
	}
	if status != "active" {
		writeError(w, http.StatusBadRequest, "batch is not active")
		return
	}

	newQty := qty - req.Amount
	newStatus := "active"
	var archivedAt any = nil
	if newQty <= 0 {
		newQty = 0
		newStatus = "archived"
		archivedAt = now
	}

	if _, err := tx.ExecContext(r.Context(), `
		UPDATE batches SET quantity = ?, status = ?, archived_at = ?, updated_at = ? WHERE id = ?
	`, newQty, newStatus, archivedAt, now, batchID); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to update batch")
		return
	}

	_, _ = tx.ExecContext(r.Context(), `
		INSERT INTO activity_logs (batch_id, product_id, user_id, action, delta_quantity, details, created_at)
		VALUES (?, ?, ?, 'consume', ?, '', ?)
	`, batchID, productID, user.ID, -req.Amount, now)

	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to commit consumption")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"batch_id": batchID,
		"quantity": newQty,
		"status":   newStatus,
	})
}

func (s *Server) handleDisposeBatch(w http.ResponseWriter, r *http.Request) {
	batchID, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || batchID <= 0 {
		writeError(w, http.StatusBadRequest, "invalid batch id")
		return
	}
	user, _ := auth.UserFromContext(r.Context())
	now := time.Now().UTC().Format(time.RFC3339)

	var productID int64
	var qty float64
	err = s.db.QueryRowContext(r.Context(), `SELECT product_id, quantity FROM batches WHERE id = ?`, batchID).Scan(&productID, &qty)
	if err == sql.ErrNoRows {
		writeError(w, http.StatusNotFound, "batch not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load batch")
		return
	}

	if _, err := s.db.ExecContext(r.Context(), `
		UPDATE batches SET status = 'disposed', archived_at = ?, updated_at = ? WHERE id = ?
	`, now, now, batchID); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to dispose batch")
		return
	}

	_, _ = s.db.ExecContext(r.Context(), `
		INSERT INTO activity_logs (batch_id, product_id, user_id, action, delta_quantity, details, created_at)
		VALUES (?, ?, ?, 'dispose', ?, 'Disposed batch', ?)
	`, batchID, productID, user.ID, -qty, now)

	writeJSON(w, http.StatusOK, map[string]any{"batch_id": batchID, "status": "disposed"})
}

func (s *Server) handleInventory(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(strings.ToLower(r.URL.Query().Get("q")))
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	if status == "" {
		status = "active"
	}
	catFilter, _ := strconv.ParseInt(r.URL.Query().Get("category_id"), 10, 64)
	locFilter, _ := strconv.ParseInt(r.URL.Query().Get("location_id"), 10, 64)

	rows, err := s.db.QueryContext(r.Context(), `
		SELECT
			c.id, c.name, c.slug, c.icon, c.color, c.sort_order,
			cg.id, cg.canonical_key, cg.display_name, cg.dosage_form, cg.low_stock_threshold, cg.low_stock_unit, cg.notes,
			b.id, b.product_id, p.brand_name, p.dosage_form, COALESCE(p.barcode, ''),
			b.location_id, l.name, b.sub_note, b.batch_number,
			b.expiry_ym, b.quantity, b.initial_quantity, b.unit, b.status, b.created_at
		FROM batches b
		JOIN products p ON p.id = b.product_id
		JOIN composition_groups cg ON cg.id = p.composition_group_id
		JOIN categories c ON c.id = cg.category_id
		JOIN locations l ON l.id = b.location_id
		WHERE b.status = ?
		  AND (? = 0 OR c.id = ?)
		  AND (? = 0 OR l.id = ?)
		  AND (? = '' OR LOWER(p.brand_name) LIKE ? OR LOWER(cg.display_name) LIKE ? OR LOWER(c.name) LIKE ? OR LOWER(l.name) LIKE ?)
		ORDER BY c.sort_order ASC, c.name ASC, cg.display_name ASC, b.expiry_ym ASC, b.id ASC
	`, status, catFilter, catFilter, locFilter, locFilter, q, "%"+q+"%", "%"+q+"%", "%"+q+"%", "%"+q+"%")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load inventory")
		return
	}
	defer rows.Close()

	now := time.Now().UTC()
	catOrder := make([]int64, 0)
	catMap := make(map[int64]*model.CategoryGroup)
	groupMap := make(map[int64]*model.CompositionGroup)

	for rows.Next() {
		var cat model.Category
		var cgID int64
		var cgKey, cgDisp, cgForm, cgLowUnit, cgNotes string
		var cgLow sql.NullFloat64
		var bv model.BatchView

		if err := rows.Scan(
			&cat.ID, &cat.Name, &cat.Slug, &cat.Icon, &cat.Color, &cat.SortOrder,
			&cgID, &cgKey, &cgDisp, &cgForm, &cgLow, &cgLowUnit, &cgNotes,
			&bv.ID, &bv.ProductID, &bv.BrandName, &bv.DosageForm, &bv.Barcode,
			&bv.LocationID, &bv.LocationName, &bv.SubNote, &bv.BatchNumber,
			&bv.ExpiryYM, &bv.Quantity, &bv.InitialQuantity, &bv.Unit, &bv.Status, &bv.CreatedAt,
		); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to scan inventory row")
			return
		}

		bv.ExpiryDisplay = model.FormatExpiryMMYYYY(bv.ExpiryYM)
		bv.ExpiryState = model.ClassifyExpiryState(bv.ExpiryYM, now)

		catEntry, ok := catMap[cat.ID]
		if !ok {
			catEntry = &model.CategoryGroup{Category: cat, Groups: make([]model.CompositionGroup, 0)}
			catMap[cat.ID] = catEntry
			catOrder = append(catOrder, cat.ID)
		}

		grp, ok := groupMap[cgID]
		if !ok {
			var threshPtr *float64
			if cgLow.Valid {
				v := cgLow.Float64
				threshPtr = &v
			}
			newGrp := model.CompositionGroup{
				ID:                cgID,
				CategoryID:        cat.ID,
				CategoryName:      cat.Name,
				CanonicalKey:      cgKey,
				DisplayName:       cgDisp,
				DosageForm:        cgForm,
				LowStockThreshold: threshPtr,
				LowStockUnit:      cgLowUnit,
				Notes:             cgNotes,
				Batches:           make([]model.BatchView, 0),
			}
			catEntry.Groups = append(catEntry.Groups, newGrp)
			grp = &catEntry.Groups[len(catEntry.Groups)-1]
			groupMap[cgID] = grp
		}

		if len(grp.Batches) == 0 {
			bv.IsEarliestFEFO = true
		}
		grp.Batches = append(grp.Batches, bv)
		grp.TotalQuantity += bv.Quantity
		if grp.LowStockThreshold != nil && grp.TotalQuantity <= *grp.LowStockThreshold {
			grp.IsLowStock = true
		}
	}

	result := make([]model.CategoryGroup, 0, len(catOrder))
	for _, cid := range catOrder {
		result = append(result, *catMap[cid])
	}
	writeJSON(w, http.StatusOK, map[string]any{"categories": result})
}

func (s *Server) handleDashboard(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.QueryContext(r.Context(), `
		SELECT b.id, b.product_id, p.brand_name, cg.display_name, c.name,
		       b.location_id, l.name, b.sub_note, b.expiry_ym, b.quantity, b.unit
		FROM batches b
		JOIN products p ON p.id = b.product_id
		JOIN composition_groups cg ON cg.id = p.composition_group_id
		JOIN categories c ON c.id = cg.category_id
		JOIN locations l ON l.id = b.location_id
		WHERE b.status = 'active'
		ORDER BY b.expiry_ym ASC, b.id ASC
	`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load dashboard")
		return
	}
	defer rows.Close()

	now := time.Now().UTC()
	type dashBatch struct {
		ID            int64   `json:"id"`
		BrandName     string  `json:"brand_name"`
		Composition   string  `json:"composition"`
		CategoryName  string  `json:"category_name"`
		LocationName  string  `json:"location_name"`
		SubNote       string  `json:"sub_note,omitempty"`
		ExpiryYM      string  `json:"expiry_ym"`
		ExpiryDisplay string  `json:"expiry_display"`
		ExpiryState   string  `json:"expiry_state"`
		Quantity      float64 `json:"quantity"`
		Unit          string  `json:"unit"`
	}

	expiring := make([]dashBatch, 0)
	expiredCount := 0
	soonCount := 0
	totalBatches := 0

	for rows.Next() {
		var item dashBatch
		var prodID, locID int64
		if err := rows.Scan(
			&item.ID, &prodID, &item.BrandName, &item.Composition, &item.CategoryName,
			&locID, &item.LocationName, &item.SubNote, &item.ExpiryYM, &item.Quantity, &item.Unit,
		); err != nil {
			rows.Close()
			writeError(w, http.StatusInternalServerError, "failed to scan dashboard row")
			return
		}
		totalBatches++
		item.ExpiryDisplay = model.FormatExpiryMMYYYY(item.ExpiryYM)
		item.ExpiryState = model.ClassifyExpiryState(item.ExpiryYM, now)
		if item.ExpiryState == "expired" {
			expiredCount++
			expiring = append(expiring, item)
		} else if item.ExpiryState == "critical" || item.ExpiryState == "soon" {
			soonCount++
			expiring = append(expiring, item)
		}
	}
	rows.Close()

	lowRows, err := s.db.QueryContext(r.Context(), `
		SELECT cg.id, cg.display_name, c.name, cg.low_stock_threshold, cg.low_stock_unit,
		       COALESCE(SUM(b.quantity), 0) AS total_qty
		FROM composition_groups cg
		JOIN categories c ON c.id = cg.category_id
		LEFT JOIN products p ON p.composition_group_id = cg.id
		LEFT JOIN batches b ON b.product_id = p.id AND b.status = 'active'
		WHERE cg.low_stock_threshold IS NOT NULL
		GROUP BY cg.id
		HAVING total_qty <= cg.low_stock_threshold
	`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load low stock")
		return
	}
	defer lowRows.Close()

	type lowItem struct {
		GroupID      int64   `json:"group_id"`
		DisplayName  string  `json:"display_name"`
		CategoryName string  `json:"category_name"`
		Threshold    float64 `json:"threshold"`
		TotalQty     float64 `json:"total_quantity"`
		Unit         string  `json:"unit"`
	}
	lowStock := make([]lowItem, 0)
	for lowRows.Next() {
		var l lowItem
		if err := lowRows.Scan(&l.GroupID, &l.DisplayName, &l.CategoryName, &l.Threshold, &l.Unit, &l.TotalQty); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to scan low stock")
			return
		}
		lowStock = append(lowStock, l)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"summary": map[string]int{
			"total_active_batches": totalBatches,
			"expired_count":        expiredCount,
			"expiring_soon_count":  soonCount,
			"low_stock_count":      len(lowStock),
		},
		"expiring_batches": expiring,
		"low_stock_groups": lowStock,
	})
}

func (s *Server) handleListActivity(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.QueryContext(r.Context(), `
		SELECT a.id, a.action, a.delta_quantity, a.details, a.created_at,
		       COALESCE(u.display_name, 'System'), COALESCE(p.brand_name, '')
		FROM activity_logs a
		LEFT JOIN users u ON u.id = a.user_id
		LEFT JOIN products p ON p.id = a.product_id
		ORDER BY a.id DESC
		LIMIT 50
	`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list activity")
		return
	}
	defer rows.Close()

	type entry struct {
		ID        int64   `json:"id"`
		Action    string  `json:"action"`
		Delta     float64 `json:"delta_quantity"`
		Details   string  `json:"details"`
		CreatedAt string  `json:"created_at"`
		UserName  string  `json:"user_name"`
		BrandName string  `json:"brand_name"`
	}
	out := make([]entry, 0)
	for rows.Next() {
		var e entry
		if err := rows.Scan(&e.ID, &e.Action, &e.Delta, &e.Details, &e.CreatedAt, &e.UserName, &e.BrandName); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to scan activity")
			return
		}
		out = append(out, e)
	}
	writeJSON(w, http.StatusOK, map[string]any{"activity": out})
}

func (s *Server) handleListMyNotifications(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFromContext(r.Context())
	rows, err := s.db.QueryContext(r.Context(), `
		SELECT id, channel_type, label, target_url, digest_frequency, lead_days_csv, notify_low_stock, is_enabled
		FROM user_notification_channels
		WHERE user_id = ?
		ORDER BY id ASC
	`, u.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load notification channels")
		return
	}
	defer rows.Close()

	type ch struct {
		ID              int64  `json:"id"`
		ChannelType     string `json:"channel_type"`
		Label           string `json:"label"`
		TargetURL       string `json:"target_url"`
		DigestFrequency string `json:"digest_frequency"`
		LeadDaysCSV     string `json:"lead_days_csv"`
		NotifyLowStock  bool   `json:"notify_low_stock"`
		IsEnabled       bool   `json:"is_enabled"`
	}
	out := make([]ch, 0)
	for rows.Next() {
		var item ch
		var lowInt, enabledInt int
		if err := rows.Scan(&item.ID, &item.ChannelType, &item.Label, &item.TargetURL, &item.DigestFrequency, &item.LeadDaysCSV, &lowInt, &enabledInt); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to scan notification channel")
			return
		}
		item.NotifyLowStock = lowInt == 1
		item.IsEnabled = enabledInt == 1
		out = append(out, item)
	}
	writeJSON(w, http.StatusOK, map[string]any{"channels": out})
}

func (s *Server) handleCreateMyNotification(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFromContext(r.Context())
	var req struct {
		ChannelType     string `json:"channel_type"`
		Label           string `json:"label"`
		TargetURL       string `json:"target_url"`
		DigestFrequency string `json:"digest_frequency"`
		LeadDaysCSV     string `json:"lead_days_csv"`
		NotifyLowStock  *bool  `json:"notify_low_stock"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if strings.TrimSpace(req.ChannelType) == "" || strings.TrimSpace(req.TargetURL) == "" {
		writeError(w, http.StatusBadRequest, "channel_type and target_url are required")
		return
	}
	if req.Label == "" {
		req.Label = req.ChannelType
	}
	if req.DigestFrequency == "" {
		req.DigestFrequency = "daily"
	}
	if req.DigestFrequency != "daily" && req.DigestFrequency != "weekly" && req.DigestFrequency != "disabled" {
		writeError(w, http.StatusBadRequest, "digest_frequency must be daily, weekly, or disabled")
		return
	}
	if req.LeadDaysCSV == "" {
		req.LeadDaysCSV = "90,30,0"
	}
	notifyLow := 1
	if req.NotifyLowStock != nil && !*req.NotifyLowStock {
		notifyLow = 0
	}
	now := time.Now().UTC().Format(time.RFC3339)

	res, err := s.db.ExecContext(r.Context(), `
		INSERT INTO user_notification_channels (user_id, channel_type, label, target_url, digest_frequency, lead_days_csv, notify_low_stock, is_enabled, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, 1, ?, ?)
	`, u.ID, strings.ToLower(strings.TrimSpace(req.ChannelType)), strings.TrimSpace(req.Label), strings.TrimSpace(req.TargetURL), req.DigestFrequency, req.LeadDaysCSV, notifyLow, now, now)
	if err != nil {
		writeError(w, http.StatusBadRequest, "failed to create notification channel")
		return
	}
	id, _ := res.LastInsertId()
	writeJSON(w, http.StatusCreated, map[string]any{"id": id})
}

func (s *Server) handleDeleteMyNotification(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFromContext(r.Context())
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid channel id")
		return
	}
	_, _ = s.db.ExecContext(r.Context(), `DELETE FROM user_notification_channels WHERE id = ? AND user_id = ?`, id, u.ID)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleUpdateMyNotification(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFromContext(r.Context())
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid channel id")
		return
	}
	var req struct {
		Label           *string `json:"label"`
		TargetURL       *string `json:"target_url"`
		DigestFrequency *string `json:"digest_frequency"`
		LeadDaysCSV     *string `json:"lead_days_csv"`
		NotifyLowStock  *bool   `json:"notify_low_stock"`
		IsEnabled       *bool   `json:"is_enabled"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	var exists int
	if err := s.db.QueryRowContext(r.Context(), `SELECT COUNT(1) FROM user_notification_channels WHERE id = ? AND user_id = ?`, id, u.ID).Scan(&exists); err != nil || exists == 0 {
		writeError(w, http.StatusNotFound, "notification channel not found")
		return
	}

	now := time.Now().UTC().Format(time.RFC3339)
	if req.Label != nil && strings.TrimSpace(*req.Label) != "" {
		_, _ = s.db.ExecContext(r.Context(), `UPDATE user_notification_channels SET label = ?, updated_at = ? WHERE id = ? AND user_id = ?`, strings.TrimSpace(*req.Label), now, id, u.ID)
	}
	if req.TargetURL != nil && strings.TrimSpace(*req.TargetURL) != "" {
		_, _ = s.db.ExecContext(r.Context(), `UPDATE user_notification_channels SET target_url = ?, updated_at = ? WHERE id = ? AND user_id = ?`, strings.TrimSpace(*req.TargetURL), now, id, u.ID)
	}
	if req.DigestFrequency != nil {
		freq := strings.TrimSpace(*req.DigestFrequency)
		if freq != "daily" && freq != "weekly" && freq != "disabled" {
			writeError(w, http.StatusBadRequest, "digest_frequency must be daily, weekly, or disabled")
			return
		}
		_, _ = s.db.ExecContext(r.Context(), `UPDATE user_notification_channels SET digest_frequency = ?, updated_at = ? WHERE id = ? AND user_id = ?`, freq, now, id, u.ID)
	}
	if req.LeadDaysCSV != nil && strings.TrimSpace(*req.LeadDaysCSV) != "" {
		_, _ = s.db.ExecContext(r.Context(), `UPDATE user_notification_channels SET lead_days_csv = ?, updated_at = ? WHERE id = ? AND user_id = ?`, strings.TrimSpace(*req.LeadDaysCSV), now, id, u.ID)
	}
	if req.NotifyLowStock != nil {
		lowInt := 0
		if *req.NotifyLowStock {
			lowInt = 1
		}
		_, _ = s.db.ExecContext(r.Context(), `UPDATE user_notification_channels SET notify_low_stock = ?, updated_at = ? WHERE id = ? AND user_id = ?`, lowInt, now, id, u.ID)
	}
	if req.IsEnabled != nil {
		enInt := 0
		if *req.IsEnabled {
			enInt = 1
		}
		_, _ = s.db.ExecContext(r.Context(), `UPDATE user_notification_channels SET is_enabled = ?, updated_at = ? WHERE id = ? AND user_id = ?`, enInt, now, id, u.ID)
	}

	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleGetAdminSettings(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.QueryContext(r.Context(), `SELECT key, value FROM system_settings`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load settings")
		return
	}
	defer rows.Close()

	settings := map[string]string{
		"llm_base_url": s.cfg.LLMBaseURL,
		"llm_model":    s.cfg.LLMModel,
		"has_llm_key":  strconv.FormatBool(s.cfg.LLMAPIKey != ""),
	}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err == nil {
			if k == "llm_api_key" {
				settings["has_llm_key"] = strconv.FormatBool(v != "")
				continue
			}
			settings[k] = v
		}
	}
	writeJSON(w, http.StatusOK, settings)
}

func (s *Server) handleUpdateAdminSettings(w http.ResponseWriter, r *http.Request) {
	var req map[string]string
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid settings payload")
		return
	}
	allowed := map[string]bool{
		"llm_base_url": true,
		"llm_api_key":  true,
		"llm_model":    true,
	}
	now := time.Now().UTC().Format(time.RFC3339)
	for k, v := range req {
		if !allowed[k] {
			continue
		}
		if _, err := s.db.ExecContext(r.Context(), `
			INSERT INTO system_settings (key, value, updated_at)
			VALUES (?, ?, ?)
			ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at
		`, k, strings.TrimSpace(v), now); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to save setting")
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
