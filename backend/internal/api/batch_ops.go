package api

import (
	"database/sql"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/swarup/medicine_tracker/backend/internal/auth"
	"github.com/swarup/medicine_tracker/backend/internal/model"
)

func (s *Server) handleUpdateBatch(w http.ResponseWriter, r *http.Request) {
	batchID, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || batchID <= 0 {
		writeError(w, http.StatusBadRequest, "invalid batch id")
		return
	}
	var req struct {
		LocationID  *int64   `json:"location_id"`
		SubNote     *string  `json:"sub_note"`
		BatchNumber *string  `json:"batch_number"`
		Expiry      *string  `json:"expiry"`
		Quantity    *float64 `json:"quantity"`
		Unit        *string  `json:"unit"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	var productID int64
	var curQty float64
	var curStatus string
	if err := s.db.QueryRowContext(r.Context(), `SELECT product_id, quantity, status FROM batches WHERE id = ?`, batchID).Scan(&productID, &curQty, &curStatus); err == sql.ErrNoRows {
		writeError(w, http.StatusNotFound, "batch not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load batch")
		return
	}

	now := time.Now().UTC().Format(time.RFC3339)
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to start transaction")
		return
	}
	defer tx.Rollback()

	if req.LocationID != nil && *req.LocationID > 0 {
		if _, err := tx.ExecContext(r.Context(), `UPDATE batches SET location_id = ?, updated_at = ? WHERE id = ?`, *req.LocationID, now, batchID); err != nil {
			writeError(w, http.StatusBadRequest, "invalid location_id")
			return
		}
	}
	if req.SubNote != nil {
		_, _ = tx.ExecContext(r.Context(), `UPDATE batches SET sub_note = ?, updated_at = ? WHERE id = ?`, strings.TrimSpace(*req.SubNote), now, batchID)
	}
	if req.BatchNumber != nil {
		_, _ = tx.ExecContext(r.Context(), `UPDATE batches SET batch_number = ?, updated_at = ? WHERE id = ?`, strings.TrimSpace(*req.BatchNumber), now, batchID)
	}
	if req.Expiry != nil {
		ym, err := model.NormalizeExpiryYM(*req.Expiry)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		_, _ = tx.ExecContext(r.Context(), `UPDATE batches SET expiry_ym = ?, updated_at = ? WHERE id = ?`, ym, now, batchID)
	}
	if req.Unit != nil && strings.TrimSpace(*req.Unit) != "" {
		_, _ = tx.ExecContext(r.Context(), `UPDATE batches SET unit = ?, updated_at = ? WHERE id = ?`, strings.TrimSpace(*req.Unit), now, batchID)
	}

	delta := 0.0
	if req.Quantity != nil {
		newQty := *req.Quantity
		if newQty < 0 {
			writeError(w, http.StatusBadRequest, "quantity cannot be negative")
			return
		}
		delta = newQty - curQty
		newStatus := curStatus
		var archivedAt any = nil
		if newQty == 0 {
			newStatus = "archived"
			archivedAt = now
		} else if curStatus == "archived" {
			newStatus = "active"
		}
		_, _ = tx.ExecContext(r.Context(), `
			UPDATE batches SET quantity = ?, status = ?, archived_at = ?, updated_at = ? WHERE id = ?
		`, newQty, newStatus, archivedAt, now, batchID)
	}

	user, _ := auth.UserFromContext(r.Context())
	_, _ = tx.ExecContext(r.Context(), `
		INSERT INTO activity_logs (batch_id, product_id, user_id, action, delta_quantity, details, created_at)
		VALUES (?, ?, ?, 'edit', ?, 'Updated batch details', ?)
	`, batchID, productID, user.ID, delta, now)

	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to update batch")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"batch_id": batchID, "ok": true})
}

func (s *Server) handleRestockBatch(w http.ResponseWriter, r *http.Request) {
	sourceBatchID, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || sourceBatchID <= 0 {
		writeError(w, http.StatusBadRequest, "invalid batch id")
		return
	}
	var req struct {
		Expiry      string   `json:"expiry"`
		Quantity    *float64 `json:"quantity"`
		LocationID  *int64   `json:"location_id"`
		SubNote     *string  `json:"sub_note"`
		BatchNumber string   `json:"batch_number"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	ym, err := model.NormalizeExpiryYM(req.Expiry)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	var productID, defLocID int64
	var defInitialQty float64
	var unit, defSubNote, brandName string
	err = s.db.QueryRowContext(r.Context(), `
		SELECT b.product_id, b.location_id, b.initial_quantity, b.unit, b.sub_note, p.brand_name
		FROM batches b
		JOIN products p ON p.id = b.product_id
		WHERE b.id = ?
	`, sourceBatchID).Scan(&productID, &defLocID, &defInitialQty, &unit, &defSubNote, &brandName)
	if err == sql.ErrNoRows {
		writeError(w, http.StatusNotFound, "source batch not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load source batch")
		return
	}

	locID := defLocID
	if req.LocationID != nil && *req.LocationID > 0 {
		locID = *req.LocationID
	}
	qty := defInitialQty
	if req.Quantity != nil && *req.Quantity > 0 {
		qty = *req.Quantity
	}
	if qty <= 0 {
		writeError(w, http.StatusBadRequest, "quantity must be greater than zero")
		return
	}
	subNote := defSubNote
	if req.SubNote != nil {
		subNote = strings.TrimSpace(*req.SubNote)
	}

	user, _ := auth.UserFromContext(r.Context())
	now := time.Now().UTC().Format(time.RFC3339)

	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to start transaction")
		return
	}
	defer tx.Rollback()

	res, err := tx.ExecContext(r.Context(), `
		INSERT INTO batches (product_id, location_id, sub_note, batch_number, expiry_ym, quantity, initial_quantity, unit, status, added_by, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'active', ?, ?, ?)
	`, productID, locID, subNote, strings.TrimSpace(req.BatchNumber), ym, qty, qty, unit, user.ID, now, now)
	if err != nil {
		writeError(w, http.StatusBadRequest, "failed to create restock batch")
		return
	}
	newID, _ := res.LastInsertId()

	_, _ = tx.ExecContext(r.Context(), `
		INSERT INTO activity_logs (batch_id, product_id, user_id, action, delta_quantity, details, created_at)
		VALUES (?, ?, ?, 'restock', ?, ?, ?)
	`, newID, productID, user.ID, qty, fmt.Sprintf("Restocked %s (EXP %s)", brandName, model.FormatExpiryMMYYYY(ym)), now)

	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to commit restock")
		return
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"batch_id":  newID,
		"expiry_ym": ym,
		"quantity":  qty,
		"unit":      unit,
	})
}

func (s *Server) handleUpdateGroup(w http.ResponseWriter, r *http.Request) {
	groupID, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || groupID <= 0 {
		writeError(w, http.StatusBadRequest, "invalid group id")
		return
	}
	var req struct {
		CategoryID        *int64   `json:"category_id"`
		LowStockThreshold *float64 `json:"low_stock_threshold"`
		ClearLowStock     bool     `json:"clear_low_stock"`
		LowStockUnit      *string  `json:"low_stock_unit"`
		Notes             *string  `json:"notes"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	now := time.Now().UTC().Format(time.RFC3339)
	if req.CategoryID != nil && *req.CategoryID > 0 {
		if _, err := s.db.ExecContext(r.Context(), `UPDATE composition_groups SET category_id = ?, updated_at = ? WHERE id = ?`, *req.CategoryID, now, groupID); err != nil {
			writeError(w, http.StatusBadRequest, "invalid category_id")
			return
		}
	}
	if req.ClearLowStock {
		_, _ = s.db.ExecContext(r.Context(), `UPDATE composition_groups SET low_stock_threshold = NULL, updated_at = ? WHERE id = ?`, now, groupID)
	} else if req.LowStockThreshold != nil {
		_, _ = s.db.ExecContext(r.Context(), `UPDATE composition_groups SET low_stock_threshold = ?, updated_at = ? WHERE id = ?`, *req.LowStockThreshold, now, groupID)
	}
	if req.LowStockUnit != nil {
		_, _ = s.db.ExecContext(r.Context(), `UPDATE composition_groups SET low_stock_unit = ?, updated_at = ? WHERE id = ?`, strings.TrimSpace(*req.LowStockUnit), now, groupID)
	}
	if req.Notes != nil {
		_, _ = s.db.ExecContext(r.Context(), `UPDATE composition_groups SET notes = ?, updated_at = ? WHERE id = ?`, strings.TrimSpace(*req.Notes), now, groupID)
	}

	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleTestNotification(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFromContext(r.Context())
	chID, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || chID <= 0 {
		writeError(w, http.StatusBadRequest, "invalid channel id")
		return
	}
	var chType, targetURL string
	err = s.db.QueryRowContext(r.Context(), `
		SELECT channel_type, target_url FROM user_notification_channels WHERE id = ? AND user_id = ?
	`, chID, u.ID).Scan(&chType, &targetURL)
	if err == sql.ErrNoRows {
		writeError(w, http.StatusNotFound, "notification channel not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load notification channel")
		return
	}

	if err := s.notifier.Send(r.Context(), chType, targetURL, notifyTestMessage(u.DisplayName)); err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
