package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
)

const (
	sessionCookieName = "hub_session"
	sessionLifetime   = 30 * 24 * time.Hour
	stepUpWindow      = 10 * time.Minute
	ceremonyLifetime  = 5 * time.Minute
	pairCodeLifetime  = 10 * time.Minute
)

type ctxKey int

const sessionKey ctxKey = iota

type sessionContext struct {
	session SessionRecord
	hash    string
}

type ceremony struct {
	kind      string
	sd        webauthn.SessionData
	name      string
	pairing   bool
	expiresAt time.Time
}

type pairCode struct {
	expiresAt time.Time
}

type hubUser struct {
	id          []byte
	name        string
	displayName string
	creds       []webauthn.Credential
}

func (u *hubUser) WebAuthnID() []byte                         { return u.id }
func (u *hubUser) WebAuthnName() string                       { return u.name }
func (u *hubUser) WebAuthnDisplayName() string                { return u.displayName }
func (u *hubUser) WebAuthnCredentials() []webauthn.Credential { return u.creds }

type AuthService struct {
	store      *Store
	wa         *webauthn.WebAuthn
	cfg        config
	mu         sync.Mutex
	ceremonies map[string]ceremony
	pairCodes  map[string]pairCode
}

func newAuthService(store *Store, cfg config) (*AuthService, error) {
	wa, err := webauthn.New(&webauthn.Config{
		RPDisplayName: "ele-a-be Hub",
		RPID:          cfg.rpID,
		RPOrigins:     []string{cfg.origin},
	})
	if err != nil {
		return nil, err
	}
	return &AuthService{
		store:      store,
		wa:         wa,
		cfg:        cfg,
		ceremonies: map[string]ceremony{},
		pairCodes:  map[string]pairCode{},
	}, nil
}

func (a *AuthService) registerRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/auth/status", a.handleStatus)
	mux.HandleFunc("POST /api/auth/register/begin", a.handleRegisterBegin)
	mux.HandleFunc("POST /api/auth/register/finish", a.handleRegisterFinish)
	mux.HandleFunc("POST /api/auth/login/begin", a.handleLoginBegin)
	mux.HandleFunc("POST /api/auth/login/finish", a.handleLoginFinish)
	mux.HandleFunc("POST /api/auth/logout", a.handleLogout)
	mux.HandleFunc("POST /api/auth/pair", a.RequireStepUp(a.handlePair))
}

func (a *AuthService) currentSession(r *http.Request) (SessionRecord, string, bool) {
	cookie, err := r.Cookie(sessionCookieName)
	if err != nil || cookie.Value == "" {
		return SessionRecord{}, "", false
	}
	hash := hashToken(cookie.Value)
	session, ok := a.store.GetSession(hash)
	return session, hash, ok
}

func (a *AuthService) sessionFromContext(ctx context.Context) (sessionContext, bool) {
	value, ok := ctx.Value(sessionKey).(sessionContext)
	return value, ok
}

func (a *AuthService) RequireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		session, hash, ok := a.currentSession(r)
		if !ok {
			writeError(w, http.StatusUnauthorized, "authentication_required")
			return
		}
		ctx := context.WithValue(r.Context(), sessionKey, sessionContext{session: session, hash: hash})
		next(w, r.WithContext(ctx))
	}
}

func (a *AuthService) RequireStepUp(next http.HandlerFunc) http.HandlerFunc {
	return a.RequireAuth(func(w http.ResponseWriter, r *http.Request) {
		sc, ok := a.sessionFromContext(r.Context())
		if !ok {
			writeError(w, http.StatusUnauthorized, "authentication_required")
			return
		}
		if time.Since(sc.session.ElevatedAt) > stepUpWindow {
			writeError(w, http.StatusForbidden, "step_up_required")
			return
		}
		next(w, r)
	})
}

func (a *AuthService) handleStatus(w http.ResponseWriter, r *http.Request) {
	creds := a.store.Credentials()
	session, _, authenticated := a.currentSession(r)
	writeJSON(w, http.StatusOK, map[string]any{
		"authenticated":      authenticated,
		"has_passkey":        len(creds) > 0,
		"passkey_count":      len(creds),
		"bootstrap":          len(creds) == 0,
		"push_subscriptions": a.store.PushCount(),
		"elevated":           authenticated && time.Since(session.ElevatedAt) <= stepUpWindow,
		"user": map[string]string{
			"name":         a.cfg.userName,
			"display_name": a.cfg.userDisplayName,
		},
	})
}

func (a *AuthService) loadUser() (*hubUser, error) {
	creds := a.store.Credentials()
	waCreds := make([]webauthn.Credential, 0, len(creds))
	for _, record := range creds {
		waCreds = append(waCreds, record.Credential)
	}
	return &hubUser{
		id:          a.store.UserHandle(),
		name:        a.cfg.userName,
		displayName: a.cfg.userDisplayName,
		creds:       waCreds,
	}, nil
}

func (a *AuthService) handleRegisterBegin(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name        string `json:"name"`
		PairingCode string `json:"pairing_code"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&body)
	}
	name := strings.TrimSpace(body.Name)
	if name == "" {
		name = "Passkey"
	}
	if len(name) > 64 {
		name = name[:64]
	}

	creds := a.store.Credentials()
	hasCredentials := len(creds) > 0
	session, _, authenticated := a.currentSession(r)
	allowed := !hasCredentials
	pairing := false
	if hasCredentials {
		if code := strings.TrimSpace(body.PairingCode); code != "" && a.consumePairCode(code) {
			allowed = true
			pairing = true
		} else if authenticated && time.Since(session.ElevatedAt) <= stepUpWindow {
			allowed = true
		}
	}
	if !allowed {
		if authenticated {
			writeError(w, http.StatusForbidden, "step_up_required")
		} else {
			writeError(w, http.StatusUnauthorized, "authentication_required")
		}
		return
	}

	user, err := a.loadUser()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "unable to load passkey user")
		return
	}
	options := []webauthn.RegistrationOption{
		webauthn.WithResidentKeyRequirement(protocol.ResidentKeyRequirementPreferred),
		webauthn.WithExclusions(webauthn.Credentials(user.WebAuthnCredentials()).CredentialDescriptors()),
		webauthn.WithExtensions(webauthn.WithExtensionCredProps()),
	}
	creation, sd, err := a.wa.BeginRegistration(user, options...)
	if err != nil {
		log.Printf("auth: begin registration: %v", err)
		writeError(w, http.StatusInternalServerError, "unable to start passkey registration")
		return
	}
	id := randomToken(24)
	a.mu.Lock()
	a.cleanupCeremoniesLocked(time.Now().UTC())
	a.ceremonies[id] = ceremony{
		kind:      "register",
		sd:        *sd,
		name:      name,
		pairing:   pairing,
		expiresAt: time.Now().UTC().Add(ceremonyLifetime),
	}
	a.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"ceremony_id": id,
		"options":     creation,
	})
}

func (a *AuthService) handleRegisterFinish(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("ceremony")
	c, ok := a.takeCeremony(id, "register")
	if !ok {
		writeError(w, http.StatusBadRequest, "registration ceremony expired or invalid")
		return
	}
	user, err := a.loadUser()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "unable to load passkey user")
		return
	}
	credential, err := a.wa.FinishRegistration(user, c.sd, r)
	if err != nil {
		log.Printf("auth: finish registration: %v", err)
		writeError(w, http.StatusBadRequest, "passkey registration failed")
		return
	}
	now := time.Now().UTC()
	record := CredentialRecord{
		Credential: *credential,
		Name:       c.name,
		CreatedAt:  now,
		LastUsedAt: now,
	}
	if err := a.store.AddCredential(record); err != nil {
		log.Printf("auth: store credential: %v", err)
		writeError(w, http.StatusInternalServerError, "unable to store passkey")
		return
	}
	if err := a.createSession(w, r); err != nil {
		log.Printf("auth: create session: %v", err)
		writeError(w, http.StatusInternalServerError, "unable to create session")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "pairing": c.pairing})
}

func (a *AuthService) handleLoginBegin(w http.ResponseWriter, r *http.Request) {
	creds := a.store.Credentials()
	if len(creds) == 0 {
		writeError(w, http.StatusBadRequest, "no_passkey_registered")
		return
	}
	user, err := a.loadUser()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "unable to load passkey user")
		return
	}
	assertion, sd, err := a.wa.BeginLogin(user)
	if err != nil {
		log.Printf("auth: begin login: %v", err)
		writeError(w, http.StatusInternalServerError, "unable to start passkey login")
		return
	}
	id := randomToken(24)
	a.mu.Lock()
	a.cleanupCeremoniesLocked(time.Now().UTC())
	a.ceremonies[id] = ceremony{
		kind:      "login",
		sd:        *sd,
		expiresAt: time.Now().UTC().Add(ceremonyLifetime),
	}
	a.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"ceremony_id": id,
		"options":     assertion,
	})
}

func (a *AuthService) handleLoginFinish(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("ceremony")
	c, ok := a.takeCeremony(id, "login")
	if !ok {
		writeError(w, http.StatusBadRequest, "login ceremony expired or invalid")
		return
	}
	user, err := a.loadUser()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "unable to load passkey user")
		return
	}
	credential, err := a.wa.FinishLogin(user, c.sd, r)
	if err != nil {
		log.Printf("auth: finish login: %v", err)
		writeError(w, http.StatusUnauthorized, "passkey login failed")
		return
	}
	updated, err := a.store.TouchCredential(*credential, time.Now().UTC())
	if err != nil {
		log.Printf("auth: update credential: %v", err)
		writeError(w, http.StatusInternalServerError, "unable to update passkey")
		return
	}
	if !updated {
		writeError(w, http.StatusUnauthorized, "unknown passkey")
		return
	}
	// A new session is issued on every login; this is also the step-up flow.
	if oldSession, oldHash, ok := a.currentSession(r); ok {
		_ = oldSession
		_ = a.store.DeleteSession(oldHash)
	}
	if err := a.createSession(w, r); err != nil {
		log.Printf("auth: create session: %v", err)
		writeError(w, http.StatusInternalServerError, "unable to create session")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (a *AuthService) handleLogout(w http.ResponseWriter, r *http.Request) {
	if _, hash, ok := a.currentSession(r); ok {
		_ = a.store.DeleteSession(hash)
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   strings.HasPrefix(a.cfg.origin, "https://"),
		SameSite: http.SameSiteLaxMode,
	})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (a *AuthService) handlePair(w http.ResponseWriter, r *http.Request) {
	code := randomPairCode(8)
	a.mu.Lock()
	now := time.Now().UTC()
	for existing, record := range a.pairCodes {
		if !record.expiresAt.After(now) {
			delete(a.pairCodes, existing)
		}
	}
	expires := now.Add(pairCodeLifetime)
	a.pairCodes[code] = pairCode{expiresAt: expires}
	a.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"code":       code,
		"expires_at": expires.Format(time.RFC3339),
	})
}

func (a *AuthService) consumePairCode(code string) bool {
	code = strings.ToUpper(strings.TrimSpace(code))
	a.mu.Lock()
	defer a.mu.Unlock()
	now := time.Now().UTC()
	for existing, record := range a.pairCodes {
		if !record.expiresAt.After(now) {
			delete(a.pairCodes, existing)
			continue
		}
		if subtle.ConstantTimeCompare([]byte(existing), []byte(code)) == 1 {
			delete(a.pairCodes, existing)
			return true
		}
	}
	return false
}

func (a *AuthService) takeCeremony(id, kind string) (ceremony, bool) {
	if id == "" {
		return ceremony{}, false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	c, ok := a.ceremonies[id]
	if !ok || c.kind != kind || !c.expiresAt.After(time.Now().UTC()) {
		delete(a.ceremonies, id)
		return ceremony{}, false
	}
	delete(a.ceremonies, id)
	return c, true
}

func (a *AuthService) cleanupCeremoniesLocked(now time.Time) {
	for id, c := range a.ceremonies {
		if !c.expiresAt.After(now) {
			delete(a.ceremonies, id)
		}
	}
}

func (a *AuthService) createSession(w http.ResponseWriter, r *http.Request) error {
	token := randomToken(32)
	hash := hashToken(token)
	now := time.Now().UTC()
	record := SessionRecord{
		CreatedAt:  now,
		ExpiresAt:  now.Add(sessionLifetime),
		AuthAt:     now,
		ElevatedAt: now,
		UserAgent:  truncate(r.UserAgent(), 160),
	}
	if err := a.store.AddSession(hash, record); err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    token,
		Path:     "/",
		Expires:  record.ExpiresAt,
		HttpOnly: true,
		Secure:   strings.HasPrefix(a.cfg.origin, "https://"),
		SameSite: http.SameSiteLaxMode,
	})
	return nil
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func randomToken(n int) string {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(buf)
}

func randomPairCode(length int) string {
	const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	buf := make([]byte, length)
	if _, err := rand.Read(buf); err != nil {
		panic(err)
	}
	out := make([]byte, length)
	for i, b := range buf {
		out[i] = alphabet[int(b)%len(alphabet)]
	}
	return string(out)
}

func truncate(value string, max int) string {
	if len(value) <= max {
		return value
	}
	return value[:max]
}

var errNotAuthenticated = errors.New("authentication required")
