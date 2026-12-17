package api

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/swarup/medicine_tracker/backend/internal/lookup"
	"github.com/swarup/medicine_tracker/backend/internal/model"
	"github.com/swarup/medicine_tracker/backend/internal/notify"
)

var canonicalCatalogHeaders = []string{
	"brand_name",
	"composition_raw",
	"manufacturer",
	"dosage_form",
	"pack_size",
	"suggested_category",
	"barcode",
}

type catalogColumnMap struct {
	brand int
	comp  int
	comp2 int
	mfg   int
	form  int
	pack  int
	cat   int
	bc    int
}

type catalogEntry struct {
	BrandName         string
	CompositionRaw    string
	Manufacturer      string
	DosageForm        string
	PackSize          string
	SuggestedCategory string
	Barcode           string
}

func resolveCatalogColumns(headers []string, overrides map[string]string) catalogColumnMap {
	colIdx := make(map[string]int, len(headers))
	for i, h := range headers {
		clean := strings.TrimSpace(strings.TrimPrefix(strings.ToLower(h), "\ufeff"))
		colIdx[clean] = i
	}

	findCol := func(overrideKey string, candidates ...string) int {
		if ov := strings.TrimSpace(strings.ToLower(overrides[overrideKey])); ov != "" {
			if idx, ok := colIdx[ov]; ok {
				return idx
			}
		}
		for _, c := range candidates {
			if idx, ok := colIdx[c]; ok {
				return idx
			}
		}
		return -1
	}

	return catalogColumnMap{
		brand: findCol("col_brand", "brand_name", "name", "medicine_name", "product_name"),
		comp:  findCol("col_composition", "composition_raw", "composition", "salt_composition", "short_composition1"),
		comp2: findCol("", "short_composition2"),
		mfg:   findCol("col_manufacturer", "manufacturer", "manufacturer_name"),
		form:  findCol("col_form", "dosage_form", "type", "form"),
		pack:  findCol("col_pack_size", "pack_size", "pack_size_label"),
		cat:   findCol("col_category", "suggested_category", "category"),
		bc:    findCol("col_barcode", "barcode", "gtin"),
	}
}

func catalogDedupKey(brandName, compositionRaw string) string {
	b := strings.ToLower(strings.TrimSpace(brandName))
	ings := lookup.ParseCompositionRaw(compositionRaw)
	if canonKey, _, _, err := model.CanonicalizeComposition(ings); err == nil && canonKey != "" {
		return b + "||" + canonKey
	}
	return b + "||" + strings.ToLower(strings.TrimSpace(compositionRaw))
}

func cacheProductInCatalogTx(
	ctx context.Context,
	tx *sql.Tx,
	brand, compRaw, canonKey, dosageForm, categoryName, barcode string,
) error {
	rows, err := tx.QueryContext(ctx, `
		SELECT id, composition_raw FROM catalog_drugs WHERE LOWER(brand_name) = LOWER(?)
	`, brand)
	if err != nil {
		return err
	}
	var existingID int64
	for rows.Next() {
		var id int64
		var raw string
		if err := rows.Scan(&id, &raw); err != nil {
			rows.Close()
			return err
		}
		ings := lookup.ParseCompositionRaw(raw)
		if key, _, _, kErr := model.CanonicalizeComposition(ings); kErr == nil && key == canonKey {
			existingID = id
			break
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()

	if existingID > 0 {
		_, err := tx.ExecContext(ctx, `
			UPDATE catalog_drugs
			SET dosage_form = CASE WHEN ? <> '' THEN ? ELSE dosage_form END,
			    suggested_category = CASE WHEN ? <> '' THEN ? ELSE suggested_category END,
			    barcode = CASE WHEN ? <> '' THEN ? ELSE barcode END
			WHERE id = ?
		`, dosageForm, dosageForm, categoryName, categoryName, barcode, barcode, existingID)
		return err
	}

	_, err = tx.ExecContext(ctx, `
		INSERT INTO catalog_drugs (brand_name, composition_raw, manufacturer, dosage_form, pack_size, suggested_category, barcode)
		VALUES (?, ?, '', ?, '', ?, ?)
		ON CONFLICT(LOWER(brand_name), LOWER(composition_raw)) DO UPDATE SET
			dosage_form = CASE WHEN excluded.dosage_form <> '' THEN excluded.dosage_form ELSE catalog_drugs.dosage_form END,
			suggested_category = CASE WHEN excluded.suggested_category <> '' THEN excluded.suggested_category ELSE catalog_drugs.suggested_category END,
			barcode = CASE WHEN excluded.barcode <> '' THEN excluded.barcode ELSE catalog_drugs.barcode END
	`, brand, compRaw, dosageForm, categoryName, barcode)
	return err
}

func notifyTestMessage(displayName string) notify.Message {
	return notify.Message{
		Title: "MedTracker Test Notification",
		Body:  "Hello " + displayName + " — your medicine expiry alert channel is working!",
	}
}

func (s *Server) handleUpdateCategory(w http.ResponseWriter, r *http.Request) {
	catID, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || catID <= 0 {
		writeError(w, http.StatusBadRequest, "invalid category id")
		return
	}
	var req struct {
		Name      *string `json:"name"`
		Icon      *string `json:"icon"`
		Color     *string `json:"color"`
		SortOrder *int    `json:"sort_order"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Name != nil && strings.TrimSpace(*req.Name) != "" {
		name := strings.TrimSpace(*req.Name)
		slug := strings.ToLower(strings.ReplaceAll(name, " ", "-"))
		if _, err := s.db.ExecContext(r.Context(), `UPDATE categories SET name = ?, slug = ? WHERE id = ?`, name, slug, catID); err != nil {
			writeError(w, http.StatusConflict, "category name already exists")
			return
		}
	}
	if req.Icon != nil {
		_, _ = s.db.ExecContext(r.Context(), `UPDATE categories SET icon = ? WHERE id = ?`, strings.TrimSpace(*req.Icon), catID)
	}
	if req.Color != nil {
		_, _ = s.db.ExecContext(r.Context(), `UPDATE categories SET color = ? WHERE id = ?`, strings.TrimSpace(*req.Color), catID)
	}
	if req.SortOrder != nil {
		_, _ = s.db.ExecContext(r.Context(), `UPDATE categories SET sort_order = ? WHERE id = ?`, *req.SortOrder, catID)
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleDeleteCategory(w http.ResponseWriter, r *http.Request) {
	catID, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || catID <= 0 {
		writeError(w, http.StatusBadRequest, "invalid category id")
		return
	}
	var count int
	_ = s.db.QueryRowContext(r.Context(), `SELECT COUNT(1) FROM composition_groups WHERE category_id = ?`, catID).Scan(&count)
	if count > 0 {
		writeError(w, http.StatusConflict, "cannot delete category that still contains composition groups")
		return
	}
	_, _ = s.db.ExecContext(r.Context(), `DELETE FROM categories WHERE id = ?`, catID)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleUpdateLocation(w http.ResponseWriter, r *http.Request) {
	locID, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || locID <= 0 {
		writeError(w, http.StatusBadRequest, "invalid location id")
		return
	}
	var req struct {
		Name        *string `json:"name"`
		Description *string `json:"description"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Name != nil && strings.TrimSpace(*req.Name) != "" {
		if _, err := s.db.ExecContext(r.Context(), `UPDATE locations SET name = ? WHERE id = ?`, strings.TrimSpace(*req.Name), locID); err != nil {
			writeError(w, http.StatusConflict, "location name already exists")
			return
		}
	}
	if req.Description != nil {
		_, _ = s.db.ExecContext(r.Context(), `UPDATE locations SET description = ? WHERE id = ?`, strings.TrimSpace(*req.Description), locID)
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleDeleteLocation(w http.ResponseWriter, r *http.Request) {
	locID, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || locID <= 0 {
		writeError(w, http.StatusBadRequest, "invalid location id")
		return
	}
	var count int
	_ = s.db.QueryRowContext(r.Context(), `SELECT COUNT(1) FROM batches WHERE location_id = ?`, locID).Scan(&count)
	if count > 0 {
		writeError(w, http.StatusConflict, "cannot delete location referenced by batches; merge it first")
		return
	}
	_, _ = s.db.ExecContext(r.Context(), `DELETE FROM locations WHERE id = ?`, locID)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleMergeLocations(w http.ResponseWriter, r *http.Request) {
	var req struct {
		FromLocationID int64 `json:"from_location_id"`
		ToLocationID   int64 `json:"to_location_id"`
	}
	if err := decodeJSON(r, &req); err != nil || req.FromLocationID <= 0 || req.ToLocationID <= 0 || req.FromLocationID == req.ToLocationID {
		writeError(w, http.StatusBadRequest, "distinct from_location_id and to_location_id are required")
		return
	}
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to start transaction")
		return
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(r.Context(), `UPDATE batches SET location_id = ? WHERE location_id = ?`, req.ToLocationID, req.FromLocationID); err != nil {
		writeError(w, http.StatusBadRequest, "failed to move batches")
		return
	}
	if _, err := tx.ExecContext(r.Context(), `DELETE FROM locations WHERE id = ?`, req.FromLocationID); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to remove merged location")
		return
	}
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to commit location merge")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleCatalogStats(w http.ResponseWriter, r *http.Request) {
	var count int
	if err := s.db.QueryRowContext(r.Context(), `SELECT COUNT(1) FROM catalog_drugs`).Scan(&count); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to count catalog drugs")
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"count": count})
}

func (s *Server) handleClearCatalog(w http.ResponseWriter, r *http.Request) {
	if _, err := s.db.ExecContext(r.Context(), `DELETE FROM catalog_drugs`); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to clear catalog")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// handleImportCatalogCSV imports an Indian (or custom) medicine CSV into catalog_drugs + FTS5.
// Supports the canonical exported CSV format as well as common Indian dataset headers
// (e.g. name, short_composition1 + short_composition2, manufacturer_name, type, pack_size_label).
func (s *Server) handleImportCatalogCSV(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(64 << 20); err != nil {
		writeError(w, http.StatusBadRequest, "expected multipart/form-data with CSV file")
		return
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "missing form field 'file'")
		return
	}
	defer file.Close()

	reader := csv.NewReader(file)
	reader.FieldsPerRecord = -1
	headers, err := reader.Read()
	if err != nil {
		writeError(w, http.StatusBadRequest, "failed to read CSV header row")
		return
	}

	cols := resolveCatalogColumns(headers, map[string]string{
		"col_brand":        r.FormValue("col_brand"),
		"col_composition":  r.FormValue("col_composition"),
		"col_manufacturer": r.FormValue("col_manufacturer"),
		"col_form":         r.FormValue("col_form"),
		"col_pack_size":    r.FormValue("col_pack_size"),
		"col_category":     r.FormValue("col_category"),
		"col_barcode":      r.FormValue("col_barcode"),
	})

	if cols.brand < 0 || cols.comp < 0 {
		writeError(w, http.StatusBadRequest, "could not locate brand and composition columns in CSV header")
		return
	}

	if r.FormValue("replace") == "true" {
		if _, err := s.db.ExecContext(r.Context(), `DELETE FROM catalog_drugs`); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to clear existing catalog")
			return
		}
	}

	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to start import transaction")
		return
	}
	defer tx.Rollback()

	stmt, err := tx.PrepareContext(r.Context(), `
		INSERT INTO catalog_drugs (brand_name, composition_raw, manufacturer, dosage_form, pack_size, suggested_category, barcode)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(LOWER(brand_name), LOWER(composition_raw)) DO UPDATE SET
			manufacturer = CASE WHEN excluded.manufacturer <> '' THEN excluded.manufacturer ELSE catalog_drugs.manufacturer END,
			dosage_form = CASE WHEN excluded.dosage_form <> '' THEN excluded.dosage_form ELSE catalog_drugs.dosage_form END,
			pack_size = CASE WHEN excluded.pack_size <> '' THEN excluded.pack_size ELSE catalog_drugs.pack_size END,
			suggested_category = CASE WHEN excluded.suggested_category <> '' THEN excluded.suggested_category ELSE catalog_drugs.suggested_category END,
			barcode = CASE WHEN excluded.barcode <> '' THEN excluded.barcode ELSE catalog_drugs.barcode END
	`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to prepare catalog insert")
		return
	}
	defer stmt.Close()

	cell := func(row []string, idx int) string {
		if idx < 0 || idx >= len(row) {
			return ""
		}
		return strings.TrimSpace(row[idx])
	}

	imported := 0
	skipped := 0
	for {
		row, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			skipped++
			continue
		}
		brand := cell(row, cols.brand)
		comp := combineCompositionCells(cell(row, cols.comp), cell(row, cols.comp2))
		if brand == "" || comp == "" {
			skipped++
			continue
		}

		if _, err := stmt.ExecContext(
			r.Context(),
			brand,
			comp,
			cell(row, cols.mfg),
			cell(row, cols.form),
			cell(row, cols.pack),
			cell(row, cols.cat),
			cell(row, cols.bc),
		); err != nil {
			skipped++
			continue
		}
		imported++
	}

	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to commit catalog import")
		return
	}

	writeJSON(w, http.StatusOK, map[string]int{
		"imported": imported,
		"skipped":  skipped,
	})
}

func combineCompositionCells(c1, c2 string) string {
	if c2 == "" {
		return c1
	}
	if c1 == "" {
		return c2
	}
	return c1 + " + " + c2
}

func (s *Server) loadAllCachedCatalogEntries(ctx context.Context) ([]catalogEntry, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT brand_name, composition_raw, manufacturer, dosage_form, pack_size, suggested_category, barcode
		FROM catalog_drugs
		ORDER BY id ASC
	`)
	if err != nil {
		return nil, err
	}

	entries := make([]catalogEntry, 0)
	seen := make(map[string]struct{})

	for rows.Next() {
		var e catalogEntry
		if err := rows.Scan(
			&e.BrandName,
			&e.CompositionRaw,
			&e.Manufacturer,
			&e.DosageForm,
			&e.PackSize,
			&e.SuggestedCategory,
			&e.Barcode,
		); err != nil {
			rows.Close()
			return nil, err
		}
		seen[catalogDedupKey(e.BrandName, e.CompositionRaw)] = struct{}{}
		entries = append(entries, e)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	// Also include any household products added before catalog caching existed.
	prodRows, err := s.db.QueryContext(ctx, `
		SELECT p.id, p.brand_name, p.manufacturer, p.dosage_form, COALESCE(p.barcode, ''),
		       c.name, cg.id
		FROM products p
		JOIN composition_groups cg ON cg.id = p.composition_group_id
		JOIN categories c ON c.id = cg.category_id
		ORDER BY p.id ASC
	`)
	if err != nil {
		return nil, err
	}

	type pendingProduct struct {
		entry   catalogEntry
		groupID int64
	}
	var pending []pendingProduct
	for prodRows.Next() {
		var pid, gid int64
		var e catalogEntry
		if err := prodRows.Scan(&pid, &e.BrandName, &e.Manufacturer, &e.DosageForm, &e.Barcode, &e.SuggestedCategory, &gid); err != nil {
			prodRows.Close()
			return nil, err
		}
		pending = append(pending, pendingProduct{entry: e, groupID: gid})
	}
	if err := prodRows.Err(); err != nil {
		prodRows.Close()
		return nil, err
	}
	prodRows.Close()

	for _, p := range pending {
		ingRows, err := s.db.QueryContext(ctx, `
			SELECT ingredient_name, strength FROM composition_ingredients
			WHERE composition_group_id = ? ORDER BY sort_order ASC, id ASC
		`, p.groupID)
		if err != nil {
			return nil, err
		}
		var ings []model.IngredientInput
		for ingRows.Next() {
			var ing model.IngredientInput
			if err := ingRows.Scan(&ing.Name, &ing.Strength); err != nil {
				ingRows.Close()
				return nil, err
			}
			ings = append(ings, ing)
		}
		ingRows.Close()

		p.entry.CompositionRaw = model.FormatCompositionRaw(ings)
		if p.entry.CompositionRaw == "" {
			continue
		}
		k := catalogDedupKey(p.entry.BrandName, p.entry.CompositionRaw)
		if _, exists := seen[k]; exists {
			continue
		}
		seen[k] = struct{}{}
		entries = append(entries, p.entry)
	}

	return entries, nil
}

// handleExportCatalogCSV exports all cached catalog drugs in the canonical 7-column CSV format.
func (s *Server) handleExportCatalogCSV(w http.ResponseWriter, r *http.Request) {
	entries, err := s.loadAllCachedCatalogEntries(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load catalog entries")
		return
	}

	var buf bytes.Buffer
	cw := csv.NewWriter(&buf)
	_ = cw.Write(canonicalCatalogHeaders)
	for _, e := range entries {
		_ = cw.Write([]string{
			e.BrandName,
			e.CompositionRaw,
			e.Manufacturer,
			e.DosageForm,
			e.PackSize,
			e.SuggestedCategory,
			e.Barcode,
		})
	}
	cw.Flush()

	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="medtracker-catalog.csv"`)
	w.Header().Set("X-Export-Total", strconv.Itoa(len(entries)))
	w.Header().Set("X-Export-Appended", strconv.Itoa(len(entries)))
	_, _ = w.Write(buf.Bytes())
}

// handleMergeExportCatalogCSV exports the cache, optionally merging new cached entries into
// an uploaded CSV file while preserving the uploaded file's exact headers, column layout, and rows.
func (s *Server) handleMergeExportCatalogCSV(w http.ResponseWriter, r *http.Request) {
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		s.handleExportCatalogCSV(w, r)
		return
	}
	if err := r.ParseMultipartForm(64 << 20); err != nil {
		writeError(w, http.StatusBadRequest, "invalid multipart upload")
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		// No file provided; fall back to standard canonical export.
		s.handleExportCatalogCSV(w, r)
		return
	}
	defer file.Close()

	reader := csv.NewReader(file)
	reader.FieldsPerRecord = -1
	rawHeaders, err := reader.Read()
	if err != nil {
		writeError(w, http.StatusBadRequest, "failed to read CSV header row")
		return
	}

	// Preserve column count and clean BOM on first header so output remains valid UTF-8 CSV.
	headers := make([]string, len(rawHeaders))
	copy(headers, rawHeaders)
	if len(headers) > 0 {
		headers[0] = strings.TrimPrefix(headers[0], "\ufeff")
	}

	cols := resolveCatalogColumns(headers, map[string]string{
		"col_brand":        r.FormValue("col_brand"),
		"col_composition":  r.FormValue("col_composition"),
		"col_manufacturer": r.FormValue("col_manufacturer"),
		"col_form":         r.FormValue("col_form"),
		"col_pack_size":    r.FormValue("col_pack_size"),
		"col_category":     r.FormValue("col_category"),
		"col_barcode":      r.FormValue("col_barcode"),
	})
	if cols.brand < 0 || cols.comp < 0 {
		writeError(w, http.StatusBadRequest, "could not locate brand and composition columns in provided CSV")
		return
	}

	entries, err := s.loadAllCachedCatalogEntries(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load cached catalog")
		return
	}

	var buf bytes.Buffer
	cw := csv.NewWriter(&buf)
	_ = cw.Write(headers)

	cell := func(row []string, idx int) string {
		if idx < 0 || idx >= len(row) {
			return ""
		}
		return strings.TrimSpace(row[idx])
	}

	seen := make(map[string]struct{})
	totalRows := 0
	for {
		row, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			continue
		}
		padded := make([]string, len(headers))
		copy(padded, row)
		_ = cw.Write(padded)
		totalRows++

		brand := cell(padded, cols.brand)
		comp := combineCompositionCells(cell(padded, cols.comp), cell(padded, cols.comp2))
		if brand != "" && comp != "" {
			seen[catalogDedupKey(brand, comp)] = struct{}{}
		}
	}

	appended := 0
	for _, e := range entries {
		k := catalogDedupKey(e.BrandName, e.CompositionRaw)
		if _, exists := seen[k]; exists {
			continue
		}
		seen[k] = struct{}{}

		outRow := make([]string, len(headers))
		outRow[cols.brand] = e.BrandName
		if cols.comp2 >= 0 {
			parts := strings.SplitN(e.CompositionRaw, " + ", 2)
			outRow[cols.comp] = strings.TrimSpace(parts[0])
			if len(parts) > 1 {
				outRow[cols.comp2] = strings.TrimSpace(parts[1])
			}
		} else {
			outRow[cols.comp] = e.CompositionRaw
		}
		if cols.mfg >= 0 {
			outRow[cols.mfg] = e.Manufacturer
		}
		if cols.form >= 0 {
			outRow[cols.form] = e.DosageForm
		}
		if cols.pack >= 0 {
			outRow[cols.pack] = e.PackSize
		}
		if cols.cat >= 0 {
			outRow[cols.cat] = e.SuggestedCategory
		}
		if cols.bc >= 0 {
			outRow[cols.bc] = e.Barcode
		}
		_ = cw.Write(outRow)
		appended++
		totalRows++
	}
	cw.Flush()

	outName := "medtracker-catalog-merged.csv"
	if header != nil && header.Filename != "" {
		base := filepath.Base(header.Filename)
		outName = fmt.Sprintf("merged-%s", strings.ReplaceAll(base, `"`, ""))
	}

	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, outName))
	w.Header().Set("X-Export-Total", strconv.Itoa(totalRows))
	w.Header().Set("X-Export-Appended", strconv.Itoa(appended))
	_, _ = w.Write(buf.Bytes())
}

func (s *Server) handleExportInventoryJSON(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.QueryContext(r.Context(), `
		SELECT c.name, cg.display_name, cg.canonical_key, cg.low_stock_threshold,
		       p.brand_name, p.dosage_form, COALESCE(p.barcode, ''),
		       l.name, b.sub_note, b.batch_number, b.expiry_ym, b.quantity, b.initial_quantity, b.unit, b.status, b.created_at
		FROM batches b
		JOIN products p ON p.id = b.product_id
		JOIN composition_groups cg ON cg.id = p.composition_group_id
		JOIN categories c ON c.id = cg.category_id
		JOIN locations l ON l.id = b.location_id
		ORDER BY c.sort_order ASC, cg.display_name ASC, b.expiry_ym ASC
	`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to export inventory")
		return
	}
	defer rows.Close()

	type exportRow struct {
		Category          string   `json:"category"`
		Composition       string   `json:"composition"`
		CanonicalKey      string   `json:"canonical_key"`
		LowStockThreshold *float64 `json:"low_stock_threshold,omitempty"`
		BrandName         string   `json:"brand_name"`
		DosageForm        string   `json:"dosage_form"`
		Barcode           string   `json:"barcode,omitempty"`
		Location          string   `json:"location"`
		SubNote           string   `json:"sub_note,omitempty"`
		BatchNumber       string   `json:"batch_number,omitempty"`
		ExpiryYM          string   `json:"expiry_ym"`
		Quantity          float64  `json:"quantity"`
		InitialQuantity   float64  `json:"initial_quantity"`
		Unit              string   `json:"unit"`
		Status            string   `json:"status"`
		CreatedAt         string   `json:"created_at"`
	}
	items := make([]exportRow, 0)
	for rows.Next() {
		var row exportRow
		var thresh sqlNullFloat
		if err := rows.Scan(
			&row.Category, &row.Composition, &row.CanonicalKey, &thresh,
			&row.BrandName, &row.DosageForm, &row.Barcode,
			&row.Location, &row.SubNote, &row.BatchNumber, &row.ExpiryYM, &row.Quantity, &row.InitialQuantity, &row.Unit, &row.Status, &row.CreatedAt,
		); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to scan export row")
			return
		}
		if thresh.Valid {
			v := thresh.Float64
			row.LowStockThreshold = &v
		}
		items = append(items, row)
	}

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Disposition", `attachment; filename="medtracker-inventory.json"`)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"exported_at": time.Now().UTC().Format(time.RFC3339),
		"batches":     items,
	})
}

type sqlNullFloat struct {
	Float64 float64
	Valid   bool
}

func (n *sqlNullFloat) Scan(value any) error {
	if value == nil {
		n.Float64, n.Valid = 0, false
		return nil
	}
	switch v := value.(type) {
	case float64:
		n.Float64, n.Valid = v, true
	case int64:
		n.Float64, n.Valid = float64(v), true
	}
	return nil
}

func (s *Server) handleDownloadDBBackup(w http.ResponseWriter, r *http.Request) {
	tmpDir, err := os.MkdirTemp("", "medtracker-backup-*")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to allocate backup temp file")
		return
	}
	defer os.RemoveAll(tmpDir)

	backupFile := filepath.Join(tmpDir, "medtracker-backup.db")
	escaped := strings.ReplaceAll(backupFile, "'", "''")
	if _, err := s.db.ExecContext(r.Context(), "VACUUM INTO '"+escaped+"'"); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create consistent SQLite backup")
		return
	}

	w.Header().Set("Content-Disposition", `attachment; filename="medtracker-backup.db"`)
	w.Header().Set("Content-Type", "application/octet-stream")
	http.ServeFile(w, r, backupFile)
}
