package api

import (
	"database/sql"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/swarup/medicine_tracker/backend/internal/auth"
	"github.com/swarup/medicine_tracker/backend/internal/model"
)

func isValidRole(r model.Role) bool {
	return r == model.RoleAdmin || r == model.RoleMember || r == model.RoleViewer
}

func (s *Server) handlePasskeyRegisterBegin(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFromContext(r.Context())
	creation, err := s.passkeys.BeginRegister(w, r, u.ID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, creation.Response)
}

func (s *Server) handlePasskeyRegisterFinish(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFromContext(r.Context())
	label := r.URL.Query().Get("label")
	if label == "" {
		label = r.Header.Get("X-Passkey-Label")
	}
	info, err := s.passkeys.FinishRegister(w, r, u.ID, label)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, info)
}

func (s *Server) handlePasskeyLoginBegin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username string `json:"username"`
	}
	_ = decodeJSON(r, &req)
	assertion, err := s.passkeys.BeginLogin(w, r, req.Username)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, assertion.Response)
}

func (s *Server) handlePasskeyLoginFinish(w http.ResponseWriter, r *http.Request) {
	u, err := s.passkeys.FinishLogin(w, r)
	if err != nil {
		writeError(w, http.StatusUnauthorized, err.Error())
		return
	}
	if err := s.auth.CreateSession(w, u.ID); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create session")
		return
	}
	writeJSON(w, http.StatusOK, u)
}

func (s *Server) handleListMyPasskeys(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFromContext(r.Context())
	list, err := s.passkeys.ListPasskeys(r.Context(), u.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list passkeys")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"passkeys": list})
}

func (s *Server) handleDeleteMyPasskey(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFromContext(r.Context())
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid passkey id")
		return
	}
	if err := s.passkeys.DeletePasskey(r.Context(), u.ID, id); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to delete passkey")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleListUsers(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.QueryContext(r.Context(), `
		SELECT id, username, display_name, role, is_active, created_at
		FROM users ORDER BY id ASC
	`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list users")
		return
	}
	defer rows.Close()

	out := make([]model.User, 0)
	for rows.Next() {
		var u model.User
		var active int
		if err := rows.Scan(&u.ID, &u.Username, &u.DisplayName, &u.Role, &active, &u.CreatedAt); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to scan user")
			return
		}
		u.IsActive = active == 1
		out = append(out, u)
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": out})
}

func (s *Server) handleCreateUser(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username    string     `json:"username"`
		DisplayName string     `json:"display_name"`
		Password    string     `json:"password"`
		Role        model.Role `json:"role"`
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
	if req.Role == "" {
		req.Role = model.RoleMember
	}
	if !isValidRole(req.Role) {
		writeError(w, http.StatusBadRequest, "invalid role")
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
		VALUES (?, ?, ?, ?, 1, ?, ?)
	`, username, display, hash, req.Role, now, now)
	if err != nil {
		writeError(w, http.StatusConflict, "username already exists")
		return
	}
	id, _ := res.LastInsertId()
	writeJSON(w, http.StatusCreated, model.User{
		ID: id, Username: username, DisplayName: display, Role: req.Role, IsActive: true, CreatedAt: now,
	})
}

func (s *Server) handleUpdateUser(w http.ResponseWriter, r *http.Request) {
	targetID, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || targetID <= 0 {
		writeError(w, http.StatusBadRequest, "invalid user id")
		return
	}
	var req struct {
		DisplayName *string     `json:"display_name"`
		Role        *model.Role `json:"role"`
		IsActive    *bool       `json:"is_active"`
		Password    *string     `json:"password"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	var curRole model.Role
	var curActive int
	if err := s.db.QueryRowContext(r.Context(), `SELECT role, is_active FROM users WHERE id = ?`, targetID).Scan(&curRole, &curActive); err == sql.ErrNoRows {
		writeError(w, http.StatusNotFound, "user not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load user")
		return
	}

	// Prevent disabling or demoting the final active admin.
	if curRole == model.RoleAdmin && curActive == 1 {
		demoting := req.Role != nil && *req.Role != model.RoleAdmin
		disabling := req.IsActive != nil && !*req.IsActive
		if demoting || disabling {
			var adminCount int
			_ = s.db.QueryRowContext(r.Context(), `SELECT COUNT(1) FROM users WHERE role = 'admin' AND is_active = 1`).Scan(&adminCount)
			if adminCount <= 1 {
				writeError(w, http.StatusBadRequest, "cannot demote or deactivate the last active admin")
				return
			}
		}
	}

	now := time.Now().UTC().Format(time.RFC3339)
	if req.DisplayName != nil {
		if d := strings.TrimSpace(*req.DisplayName); d != "" {
			_, _ = s.db.ExecContext(r.Context(), `UPDATE users SET display_name = ?, updated_at = ? WHERE id = ?`, d, now, targetID)
		}
	}
	if req.Role != nil {
		if !isValidRole(*req.Role) {
			writeError(w, http.StatusBadRequest, "invalid role")
			return
		}
		_, _ = s.db.ExecContext(r.Context(), `UPDATE users SET role = ?, updated_at = ? WHERE id = ?`, *req.Role, now, targetID)
	}
	if req.IsActive != nil {
		activeInt := 0
		if *req.IsActive {
			activeInt = 1
		}
		_, _ = s.db.ExecContext(r.Context(), `UPDATE users SET is_active = ?, updated_at = ? WHERE id = ?`, activeInt, now, targetID)
		if activeInt == 0 {
			_, _ = s.db.ExecContext(r.Context(), `DELETE FROM sessions WHERE user_id = ?`, targetID)
		}
	}
	if req.Password != nil && *req.Password != "" {
		hash, err := auth.HashPassword(*req.Password)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		_, _ = s.db.ExecContext(r.Context(), `UPDATE users SET password_hash = ?, updated_at = ? WHERE id = ?`, hash, now, targetID)
	}

	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleListInvites(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.QueryContext(r.Context(), `
		SELECT i.id, i.role, i.expires_at, i.used_at, i.created_at, COALESCE(u.username, '')
		FROM invites i
		LEFT JOIN users u ON u.id = i.used_by
		ORDER BY i.id DESC LIMIT 25
	`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list invites")
		return
	}
	defer rows.Close()

	type inv struct {
		ID        int64   `json:"id"`
		Role      string  `json:"role"`
		ExpiresAt string  `json:"expires_at"`
		UsedAt    *string `json:"used_at,omitempty"`
		CreatedAt string  `json:"created_at"`
		UsedBy    string  `json:"used_by,omitempty"`
	}
	out := make([]inv, 0)
	for rows.Next() {
		var item inv
		var usedAt sql.NullString
		if err := rows.Scan(&item.ID, &item.Role, &item.ExpiresAt, &usedAt, &item.CreatedAt, &item.UsedBy); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to scan invite")
			return
		}
		if usedAt.Valid {
			v := usedAt.String
			item.UsedAt = &v
		}
		out = append(out, item)
	}
	writeJSON(w, http.StatusOK, map[string]any{"invites": out})
}

func (s *Server) handleCreateInvite(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Role         model.Role `json:"role"`
		ExpiresHours int        `json:"expires_hours"`
	}
	_ = decodeJSON(r, &req)
	if req.Role == "" {
		req.Role = model.RoleMember
	}
	if !isValidRole(req.Role) {
		writeError(w, http.StatusBadRequest, "invalid role")
		return
	}
	if req.ExpiresHours <= 0 {
		req.ExpiresHours = 72
	}

	raw, hash, err := auth.NewOpaqueToken()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to generate invite token")
		return
	}
	admin, _ := auth.UserFromContext(r.Context())
	now := time.Now().UTC()
	exp := now.Add(time.Duration(req.ExpiresHours) * time.Hour)

	res, err := s.db.ExecContext(r.Context(), `
		INSERT INTO invites (token_hash, role, created_by, expires_at, created_at)
		VALUES (?, ?, ?, ?, ?)
	`, hash, req.Role, admin.ID, exp.Format(time.RFC3339), now.Format(time.RFC3339))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to save invite")
		return
	}
	id, _ := res.LastInsertId()
	writeJSON(w, http.StatusCreated, map[string]any{
		"id":         id,
		"token":      raw,
		"role":       req.Role,
		"expires_at": exp.Format(time.RFC3339),
	})
}

func (s *Server) handleCheckInvite(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimSpace(chi.URLParam(r, "token"))
	if token == "" {
		writeError(w, http.StatusBadRequest, "invite token required")
		return
	}
	var role, expStr string
	var usedAt sql.NullString
	err := s.db.QueryRowContext(r.Context(), `
		SELECT role, expires_at, used_at FROM invites WHERE token_hash = ?
	`, auth.HashToken(token)).Scan(&role, &expStr, &usedAt)
	if err != nil || usedAt.Valid {
		writeError(w, http.StatusNotFound, "invite not found or already used")
		return
	}
	exp, err := time.Parse(time.RFC3339, expStr)
	if err != nil || time.Now().UTC().After(exp) {
		writeError(w, http.StatusGone, "invite expired")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"valid":      true,
		"role":       role,
		"expires_at": expStr,
	})
}

func (s *Server) handleAcceptInvite(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Token       string `json:"token"`
		Username    string `json:"username"`
		DisplayName string `json:"display_name"`
		Password    string `json:"password"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	username := strings.TrimSpace(strings.ToLower(req.Username))
	if username == "" || strings.TrimSpace(req.Token) == "" {
		writeError(w, http.StatusBadRequest, "token and username are required")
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

	tokenHash := auth.HashToken(strings.TrimSpace(req.Token))
	now := time.Now().UTC()
	nowStr := now.Format(time.RFC3339)

	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to start transaction")
		return
	}
	defer tx.Rollback()

	var invID int64
	var role model.Role
	var expStr string
	var usedAt sql.NullString
	err = tx.QueryRowContext(r.Context(), `
		SELECT id, role, expires_at, used_at FROM invites WHERE token_hash = ?
	`, tokenHash).Scan(&invID, &role, &expStr, &usedAt)
	if err != nil || usedAt.Valid {
		writeError(w, http.StatusBadRequest, "invalid or already used invite")
		return
	}
	exp, err := time.Parse(time.RFC3339, expStr)
	if err != nil || now.After(exp) {
		writeError(w, http.StatusGone, "invite has expired")
		return
	}

	res, err := tx.ExecContext(r.Context(), `
		INSERT INTO users (username, display_name, password_hash, role, is_active, created_at, updated_at)
		VALUES (?, ?, ?, ?, 1, ?, ?)
	`, username, display, hash, role, nowStr, nowStr)
	if err != nil {
		writeError(w, http.StatusConflict, "username already exists")
		return
	}
	userID, _ := res.LastInsertId()

	if _, err := tx.ExecContext(r.Context(), `
		UPDATE invites SET used_by = ?, used_at = ? WHERE id = ?
	`, userID, nowStr, invID); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to mark invite used")
		return
	}

	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to finalize invite")
		return
	}

	if err := s.auth.CreateSession(w, userID); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to start session")
		return
	}

	writeJSON(w, http.StatusCreated, model.User{
		ID: userID, Username: username, DisplayName: display, Role: role, IsActive: true, CreatedAt: nowStr,
	})
}
