package auth

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/swarup/medicine_tracker/backend/internal/config"
	"github.com/swarup/medicine_tracker/backend/internal/model"
)

const (
	webAuthnRegCookie   = "medtracker_wa_reg"
	webAuthnLoginCookie = "medtracker_wa_login"
)

// PasskeyInfo is the JSON summary returned for a user's registered passkeys.
type PasskeyInfo struct {
	ID         int64   `json:"id"`
	Label      string  `json:"label"`
	CreatedAt  string  `json:"created_at"`
	LastUsedAt *string `json:"last_used_at,omitempty"`
}

type waUser struct {
	user        model.User
	handle      []byte
	credentials []webauthn.Credential
}

func (u *waUser) WebAuthnID() []byte                         { return u.handle }
func (u *waUser) WebAuthnName() string                       { return u.user.Username }
func (u *waUser) WebAuthnDisplayName() string                { return u.user.DisplayName }
func (u *waUser) WebAuthnCredentials() []webauthn.Credential { return u.credentials }

// PasskeyService manages WebAuthn registration and authentication ceremonies.
type PasskeyService struct {
	db  *sql.DB
	cfg config.Config
	wa  *webauthn.WebAuthn
}

// NewPasskeyService builds a PasskeyService configured from cfg.
func NewPasskeyService(db *sql.DB, cfg config.Config) (*PasskeyService, error) {
	origins := make([]string, 0)
	for _, part := range strings.Split(cfg.WebAuthnOrigin, ",") {
		if o := strings.TrimSpace(part); o != "" {
			origins = append(origins, o)
		}
	}
	if len(origins) == 0 {
		origins = []string{"http://localhost:8080"}
	}

	wa, err := webauthn.New(&webauthn.Config{
		RPDisplayName: cfg.WebAuthnRPName,
		RPID:          cfg.WebAuthnRPID,
		RPOrigins:     origins,
	})
	if err != nil {
		return nil, fmt.Errorf("init webauthn: %w", err)
	}
	return &PasskeyService{db: db, cfg: cfg, wa: wa}, nil
}

func (p *PasskeyService) loadUserByID(ctx context.Context, userID int64) (*waUser, error) {
	var u model.User
	var handle []byte
	var isActive int
	err := p.db.QueryRowContext(ctx, `
		SELECT id, username, display_name, role, is_active, created_at, webauthn_handle
		FROM users WHERE id = ?
	`, userID).Scan(&u.ID, &u.Username, &u.DisplayName, &u.Role, &isActive, &u.CreatedAt, &handle)
	if err != nil {
		return nil, err
	}
	if isActive == 0 {
		return nil, errors.New("user is disabled")
	}
	u.IsActive = true

	if len(handle) == 0 {
		handle = make([]byte, 32)
		if _, err := rand.Read(handle); err != nil {
			return nil, err
		}
		if _, err := p.db.ExecContext(ctx, `UPDATE users SET webauthn_handle = ? WHERE id = ?`, handle, userID); err != nil {
			return nil, err
		}
	}

	creds, err := p.loadUserCredentials(ctx, userID)
	if err != nil {
		return nil, err
	}
	return &waUser{user: u, handle: handle, credentials: creds}, nil
}

func (p *PasskeyService) loadUserCredentials(ctx context.Context, userID int64) ([]webauthn.Credential, error) {
	rows, err := p.db.QueryContext(ctx, `
		SELECT credential_id, public_key, attestation_type, aaguid, sign_count, transports, credential_json
		FROM passkey_credentials WHERE user_id = ?
	`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var creds []webauthn.Credential
	for rows.Next() {
		var credID, pubKey, aaguid []byte
		var attType, transportsJSON, credJSON string
		var signCount uint32
		if err := rows.Scan(&credID, &pubKey, &attType, &aaguid, &signCount, &transportsJSON, &credJSON); err != nil {
			return nil, err
		}
		if credJSON != "" {
			var c webauthn.Credential
			if err := json.Unmarshal([]byte(credJSON), &c); err == nil {
				creds = append(creds, c)
				continue
			}
		}
		var transports []protocol.AuthenticatorTransport
		_ = json.Unmarshal([]byte(transportsJSON), &transports)
		creds = append(creds, webauthn.Credential{
			ID:              credID,
			PublicKey:       pubKey,
			AttestationType: attType,
			Transport:       transports,
			Authenticator: webauthn.Authenticator{
				AAGUID:    aaguid,
				SignCount: signCount,
			},
		})
	}
	return creds, rows.Err()
}

func (p *PasskeyService) saveChallenge(ctx context.Context, userID *int64, kind string, session *webauthn.SessionData) (string, error) {
	_, _ = p.db.ExecContext(ctx, `DELETE FROM webauthn_challenges WHERE expires_at < ?`, time.Now().UTC().Format(time.RFC3339))

	raw, hash, err := NewOpaqueToken()
	if err != nil {
		return "", err
	}
	rawSession, err := json.Marshal(session)
	if err != nil {
		return "", err
	}
	exp := session.Expires
	if exp.IsZero() {
		exp = time.Now().UTC().Add(5 * time.Minute)
	}
	if _, err := p.db.ExecContext(ctx, `
		INSERT INTO webauthn_challenges (token_hash, user_id, kind, session_json, expires_at)
		VALUES (?, ?, ?, ?, ?)
	`, hash, userID, kind, string(rawSession), exp.UTC().Format(time.RFC3339)); err != nil {
		return "", err
	}
	return raw, nil
}

func (p *PasskeyService) consumeChallenge(ctx context.Context, rawToken, expectedKind string) (*webauthn.SessionData, *int64, error) {
	if rawToken == "" {
		return nil, nil, errors.New("missing passkey challenge token")
	}
	hash := HashToken(rawToken)
	var sessionJSON, kind, expStr string
	var userID sql.NullInt64
	err := p.db.QueryRowContext(ctx, `
		SELECT user_id, kind, session_json, expires_at
		FROM webauthn_challenges WHERE token_hash = ?
	`, hash).Scan(&userID, &kind, &sessionJSON, &expStr)
	if err != nil {
		return nil, nil, errors.New("invalid or expired passkey challenge")
	}
	_, _ = p.db.ExecContext(ctx, `DELETE FROM webauthn_challenges WHERE token_hash = ?`, hash)

	if kind != expectedKind {
		return nil, nil, errors.New("mismatched passkey ceremony type")
	}
	exp, err := time.Parse(time.RFC3339, expStr)
	if err != nil || time.Now().UTC().After(exp) {
		return nil, nil, errors.New("passkey challenge expired")
	}

	var session webauthn.SessionData
	if err := json.Unmarshal([]byte(sessionJSON), &session); err != nil {
		return nil, nil, err
	}
	var uidPtr *int64
	if userID.Valid {
		v := userID.Int64
		uidPtr = &v
	}
	return &session, uidPtr, nil
}

// BeginRegister starts WebAuthn credential registration for userID and writes the challenge cookie.
func (p *PasskeyService) BeginRegister(w http.ResponseWriter, r *http.Request, userID int64) (*protocol.CredentialCreation, error) {
	u, err := p.loadUserByID(r.Context(), userID)
	if err != nil {
		return nil, err
	}
	creation, session, err := p.wa.BeginRegistration(u,
		webauthn.WithResidentKeyRequirement(protocol.ResidentKeyRequirementPreferred),
		webauthn.WithExclusions(credentialDescriptors(u.credentials)),
	)
	if err != nil {
		return nil, err
	}
	token, err := p.saveChallenge(r.Context(), &userID, "register", session)
	if err != nil {
		return nil, err
	}
	p.setChallengeCookie(w, webAuthnRegCookie, token)
	return creation, nil
}

// FinishRegister validates the registration assertion and saves the new credential.
func (p *PasskeyService) FinishRegister(w http.ResponseWriter, r *http.Request, userID int64, label string) (*PasskeyInfo, error) {
	token := readChallengeToken(r, webAuthnRegCookie)
	p.clearChallengeCookie(w, webAuthnRegCookie)

	session, uidPtr, err := p.consumeChallenge(r.Context(), token, "register")
	if err != nil {
		return nil, err
	}
	if uidPtr == nil || *uidPtr != userID {
		return nil, errors.New("challenge does not belong to current user")
	}

	u, err := p.loadUserByID(r.Context(), userID)
	if err != nil {
		return nil, err
	}
	cred, err := p.wa.FinishRegistration(u, *session, r)
	if err != nil {
		return nil, err
	}

	return p.SaveCredential(r.Context(), userID, label, cred)
}

// SaveCredential persists a verified WebAuthn credential for userID.
func (p *PasskeyService) SaveCredential(ctx context.Context, userID int64, label string, cred *webauthn.Credential) (*PasskeyInfo, error) {
	cleanLabel := strings.TrimSpace(label)
	if cleanLabel == "" {
		cleanLabel = "Passkey"
	}
	transportsJSON, _ := json.Marshal(cred.Transport)
	credJSON, _ := json.Marshal(cred)
	now := time.Now().UTC().Format(time.RFC3339)

	res, err := p.db.ExecContext(ctx, `
		INSERT INTO passkey_credentials (
			user_id, credential_id, public_key, attestation_type, aaguid, sign_count,
			clone_warning, transports, label, created_at, credential_json
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, userID, cred.ID, cred.PublicKey, cred.AttestationType, cred.Authenticator.AAGUID,
		cred.Authenticator.SignCount, boolToInt(cred.Authenticator.CloneWarning),
		string(transportsJSON), cleanLabel, now, string(credJSON))
	if err != nil {
		return nil, fmt.Errorf("store passkey credential: %w", err)
	}
	id, _ := res.LastInsertId()
	return &PasskeyInfo{ID: id, Label: cleanLabel, CreatedAt: now}, nil
}

// BeginLogin initiates either username-scoped or discoverable passkey login.
func (p *PasskeyService) BeginLogin(w http.ResponseWriter, r *http.Request, username string) (*protocol.CredentialAssertion, error) {
	var (
		assertion *protocol.CredentialAssertion
		session   *webauthn.SessionData
		uidPtr    *int64
		err       error
	)

	uname := strings.TrimSpace(strings.ToLower(username))
	if uname != "" {
		var userID int64
		if qErr := p.db.QueryRowContext(r.Context(), `SELECT id FROM users WHERE username = ? AND is_active = 1`, uname).Scan(&userID); qErr != nil {
			return nil, errors.New("user not found or inactive")
		}
		u, lErr := p.loadUserByID(r.Context(), userID)
		if lErr != nil {
			return nil, lErr
		}
		if len(u.credentials) == 0 {
			return nil, errors.New("no passkeys registered for this user")
		}
		assertion, session, err = p.wa.BeginLogin(u)
		uidPtr = &userID
	} else {
		assertion, session, err = p.wa.BeginDiscoverableLogin()
	}
	if err != nil {
		return nil, err
	}

	token, err := p.saveChallenge(r.Context(), uidPtr, "login", session)
	if err != nil {
		return nil, err
	}
	p.setChallengeCookie(w, webAuthnLoginCookie, token)
	return assertion, nil
}

// FinishLogin validates a login assertion and returns the authenticated User.
func (p *PasskeyService) FinishLogin(w http.ResponseWriter, r *http.Request) (*model.User, error) {
	token := readChallengeToken(r, webAuthnLoginCookie)
	p.clearChallengeCookie(w, webAuthnLoginCookie)

	session, uidPtr, err := p.consumeChallenge(r.Context(), token, "login")
	if err != nil {
		return nil, err
	}

	var (
		authedUser *waUser
		cred       *webauthn.Credential
	)

	if uidPtr != nil {
		u, err := p.loadUserByID(r.Context(), *uidPtr)
		if err != nil {
			return nil, err
		}
		cred, err = p.wa.FinishLogin(u, *session, r)
		if err != nil {
			return nil, err
		}
		authedUser = u
	} else {
		var matched *waUser
		_, cred, err = p.wa.FinishPasskeyLogin(func(rawID, userHandle []byte) (webauthn.User, error) {
			var userID int64
			if err := p.db.QueryRowContext(r.Context(), `
				SELECT user_id FROM passkey_credentials WHERE credential_id = ?
			`, rawID).Scan(&userID); err != nil {
				return nil, errors.New("unknown passkey credential")
			}
			u, err := p.loadUserByID(r.Context(), userID)
			if err != nil {
				return nil, err
			}
			if len(userHandle) > 0 && !bytes.Equal(u.handle, userHandle) {
				return nil, errors.New("passkey user handle mismatch")
			}
			matched = u
			return u, nil
		}, *session, r)
		if err != nil {
			return nil, err
		}
		authedUser = matched
	}

	if cred != nil {
		credJSON, _ := json.Marshal(cred)
		now := time.Now().UTC().Format(time.RFC3339)
		_, _ = p.db.ExecContext(r.Context(), `
			UPDATE passkey_credentials
			SET sign_count = ?, clone_warning = ?, last_used_at = ?, credential_json = ?
			WHERE credential_id = ?
		`, cred.Authenticator.SignCount, boolToInt(cred.Authenticator.CloneWarning), now, string(credJSON), cred.ID)
	}

	return &authedUser.user, nil
}

// ListPasskeys returns all registered passkeys for userID.
func (p *PasskeyService) ListPasskeys(ctx context.Context, userID int64) ([]PasskeyInfo, error) {
	rows, err := p.db.QueryContext(ctx, `
		SELECT id, label, created_at, last_used_at
		FROM passkey_credentials
		WHERE user_id = ?
		ORDER BY id DESC
	`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]PasskeyInfo, 0)
	for rows.Next() {
		var info PasskeyInfo
		var lastUsed sql.NullString
		if err := rows.Scan(&info.ID, &info.Label, &info.CreatedAt, &lastUsed); err != nil {
			return nil, err
		}
		if lastUsed.Valid {
			v := lastUsed.String
			info.LastUsedAt = &v
		}
		out = append(out, info)
	}
	return out, rows.Err()
}

// DeletePasskey removes a passkey owned by userID.
func (p *PasskeyService) DeletePasskey(ctx context.Context, userID, passkeyID int64) error {
	_, err := p.db.ExecContext(ctx, `DELETE FROM passkey_credentials WHERE id = ? AND user_id = ?`, passkeyID, userID)
	return err
}

func (p *PasskeyService) setChallengeCookie(w http.ResponseWriter, name, value string) {
	http.SetCookie(w, &http.Cookie{
		Name:     name,
		Value:    value,
		Path:     "/",
		MaxAge:   300,
		HttpOnly: true,
		Secure:   p.cfg.CookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
}

func (p *PasskeyService) clearChallengeCookie(w http.ResponseWriter, name string) {
	http.SetCookie(w, &http.Cookie{
		Name:     name,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   p.cfg.CookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
}

func readChallengeToken(r *http.Request, cookieName string) string {
	if c, err := r.Cookie(cookieName); err == nil && c.Value != "" {
		return c.Value
	}
	return strings.TrimSpace(r.Header.Get("X-Challenge-Token"))
}

func credentialDescriptors(creds []webauthn.Credential) []protocol.CredentialDescriptor {
	out := make([]protocol.CredentialDescriptor, len(creds))
	for i, c := range creds {
		out[i] = c.Descriptor()
	}
	return out
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
