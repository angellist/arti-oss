package apikeys

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/angellist/arti-oss/gen/sqlc"
	"github.com/angellist/arti-oss/internal/auth"
)

const (
	defaultTTL = 90 * 24 * time.Hour
	minTTL     = 24 * time.Hour
)

// serviceStore is the minimal store interface needed by Service.
type serviceStore interface {
	InsertAPIKey(ctx context.Context, arg sqlc.InsertAPIKeyParams) (sqlc.ApiKey, error)
	ListAPIKeysByOwner(ctx context.Context, email string) ([]sqlc.ApiKey, error)
	ListAllAPIKeys(ctx context.Context) ([]sqlc.ApiKey, error)
	RevokeAPIKey(ctx context.Context, arg sqlc.RevokeAPIKeyParams) (int64, error)
	RevokeAPIKeyByID(ctx context.Context, id pgtype.UUID) (int64, error)
	IsActiveServicePrincipal(ctx context.Context, email string) bool
}

// Minted describes a key that has just been created, for notifying its owner.
type Minted struct {
	OwnerEmail string
	// MintedBy is the admin who minted a service principal's key; empty when the
	// owner minted it. The notification goes to them, since a service principal
	// has no inbox.
	MintedBy  string
	Name      string
	KeyPrefix string
	Scopes    []string
	ExpiresAt *time.Time // nil: never expires
}

// Service handles the mint/list/revoke HTTP layer for API keys.
type Service struct {
	store        serviceStore
	maxTTL       time.Duration
	canManageAll func(ctx context.Context, email string) (bool, error)
	notifyMint   func(ctx context.Context, ev Minted)
	usage        usageStore
}

// NewService returns a Service backed by store with the given TTL cap.
// canManageAll is called to decide whether the caller may see/revoke all users'
// keys (the cross-owner admin view). Wire it to pgstoreInst.HasPermission with
// rbac.ManageAPIKeys in production.
func NewService(store serviceStore, maxTTL time.Duration, canManageAll func(ctx context.Context, email string) (bool, error)) *Service {
	return &Service{store: store, maxTTL: maxTTL, canManageAll: canManageAll}
}

// OnMint registers a notifier called after each successful mint, so the owner
// of the identity a key was created under always hears about it. Called in a
// goroutine; a nil notifier disables the notification.
func (s *Service) OnMint(fn func(ctx context.Context, ev Minted)) { s.notifyMint = fn }

// WithUsage attaches the credential-usage reader behind GET /api/keys/usage.
// Without it that route answers an empty record rather than failing, so the
// settings page works against a deployment that has no usage store wired.
func (s *Service) WithUsage(u usageStore) *Service { s.usage = u; return s }

// Mount registers the API key routes on r. mintLimiter is applied only to POST
// (the mint path); list and revoke are authenticated but not separately rate-limited.
func (s *Service) Mount(r chi.Router, mintLimiter func(http.Handler) http.Handler) {
	r.With(mintLimiter).Post("/api/keys", s.httpCreate)
	r.With(mintLimiter).Post("/api/admin/service-keys", s.httpMintServiceKey)
	r.Get("/api/keys", s.httpList)
	r.Get("/api/keys/usage", s.httpUsage)
	r.Delete("/api/keys/{id}", s.httpRevoke)
}

// ─── request/response types ─────────────────────────────────────────────────

type serviceKeyReq struct {
	OwnerEmail   string `json:"owner_email"`
	Name         string `json:"name"`
	TTLDays      int    `json:"ttl_days"`
	NeverExpires bool   `json:"never_expires"`
}

type createReq struct {
	Name         string   `json:"name"`
	Scopes       []string `json:"scopes"`
	TTLDays      int      `json:"ttl_days"`
	NeverExpires bool     `json:"never_expires"`
}

// apiKeyView is the JSON view of an api_keys row; never exposes key_hash.
type apiKeyView struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	KeyPrefix  string     `json:"key_prefix"`
	OwnerEmail string     `json:"owner_email"`
	Scopes     []string   `json:"scopes"`
	CreatedAt  time.Time  `json:"created_at"`
	ExpiresAt  *time.Time `json:"expires_at"` // null: never expires
	LastUsedAt *time.Time `json:"last_used_at"`
	RevokedAt  *time.Time `json:"revoked_at"`
}

// createdKeyView extends apiKeyView with the one-time plaintext key.
type createdKeyView struct {
	apiKeyView
	Key string `json:"key"`
}

func toView(row sqlc.ApiKey) apiKeyView {
	v := apiKeyView{
		ID:         uuid.UUID(row.ID.Bytes).String(),
		Name:       row.Name,
		KeyPrefix:  row.KeyPrefix,
		OwnerEmail: row.OwnerEmail,
		Scopes:     row.Scopes,
		CreatedAt:  row.CreatedAt.Time,
		ExpiresAt:  timePtr(row.ExpiresAt),
	}
	if row.LastUsedAt.Valid {
		t := row.LastUsedAt.Time
		v.LastUsedAt = &t
	}
	if row.RevokedAt.Valid {
		t := row.RevokedAt.Time
		v.RevokedAt = &t
	}
	return v
}

// ─── handlers ───────────────────────────────────────────────────────────────

func (s *Service) httpCreate(w http.ResponseWriter, r *http.Request) {
	// Belt-and-suspenders: api keys can't mint keys.
	if claims, ok := auth.ClaimsFromContext(r.Context()); ok && claims.Typ == auth.TokenTypeAPIKey {
		writeErr(w, http.StatusForbidden, "api keys cannot mint other keys")
		return
	}
	// Creating a credential is a person's act, so it takes the credential only
	// a person has: the browser session. A CLI or MCP bearer authenticates as
	// the same user with the same claims, and an agent holding one was minting
	// year-long keys under its owner's name that the owner never saw. Those
	// callers keep every other route; they lose this one.
	if cred := auth.CredentialFromContext(r.Context()); !cred.FromBrowser() {
		if cred.PredatesSessionMarker() {
			writeErr(w, http.StatusForbidden,
				"this browser session predates key-minting checks; sign out and sign in again, then retry")
			return
		}
		writeErr(w, http.StatusForbidden,
			"API keys are minted in the web UI only (Settings → API Keys); a bearer token cannot mint a key")
		return
	}
	email := auth.EmailFromContext(r.Context())
	if email == "" {
		writeErr(w, http.StatusUnauthorized, "unauthenticated")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	var body createReq
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}

	// Default scopes to ["upload"].
	if len(body.Scopes) == 0 {
		body.Scopes = []string{auth.UploadScope}
	}
	// v1: exactly one scope per key, so the stored scopes always match the key's
	// {scope} prefix (no divergence once more scopes are supported).
	if len(body.Scopes) != 1 {
		writeErr(w, http.StatusBadRequest, "exactly one scope is supported per key")
		return
	}
	scope := body.Scopes[0]
	if !IsSupportedScope(scope) {
		writeErr(w, http.StatusBadRequest, "unsupported scope: "+scope)
		return
	}
	if scope == auth.ServiceScope {
		writeErr(w, http.StatusBadRequest, "service keys are minted by an admin for a service principal (POST /api/admin/service-keys)")
		return
	}
	s.mint(w, r, email, "", scope, body.Name, body.TTLDays, body.NeverExpires)
}

// httpMintServiceKey is an admin minting a key for a service principal: a
// non-human identity nobody can log in as, so nobody could mint its key the
// self-serve way. Same browser-session rule as httpCreate, plus
// MANAGE_API_KEYS, and the owner must be an active admin-created service
// principal. The key carries the service scope and records who minted it.
func (s *Service) httpMintServiceKey(w http.ResponseWriter, r *http.Request) {
	if claims, ok := auth.ClaimsFromContext(r.Context()); ok && claims.Typ == auth.TokenTypeAPIKey {
		writeErr(w, http.StatusForbidden, "api keys cannot mint other keys")
		return
	}
	if cred := auth.CredentialFromContext(r.Context()); !cred.FromBrowser() {
		writeErr(w, http.StatusForbidden, "service keys are minted from a browser session")
		return
	}
	caller := auth.EmailFromContext(r.Context())
	if caller == "" {
		writeErr(w, http.StatusUnauthorized, "unauthenticated")
		return
	}
	ok, err := s.canManageAll(r.Context(), caller)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "permission check failed")
		return
	}
	if !ok {
		writeErr(w, http.StatusForbidden, "MANAGE_API_KEYS required")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	var body serviceKeyReq
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	owner := strings.ToLower(strings.TrimSpace(body.OwnerEmail))
	if !s.store.IsActiveServicePrincipal(r.Context(), owner) {
		writeErr(w, http.StatusBadRequest, "owner_email must be an active service principal added by an admin")
		return
	}
	s.mint(w, r, owner, caller, auth.ServiceScope, body.Name, body.TTLDays, body.NeverExpires)
}

// mint stores a new key for owner and returns its plaintext once. mintedBy is
// empty when the owner mints their own key. Only a MANAGE_API_KEYS admin may
// mint a key that never expires.
func (s *Service) mint(w http.ResponseWriter, r *http.Request, owner, mintedBy, scope, name string, ttlDays int, neverExpires bool) {
	scopes := []string{scope}
	if name == "" {
		writeErr(w, http.StatusBadRequest, "name is required")
		return
	}
	if neverExpires {
		caller := owner
		if mintedBy != "" {
			caller = mintedBy
		}
		ok, err := s.canManageAll(r.Context(), caller)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "permission check failed")
			return
		}
		if !ok {
			writeErr(w, http.StatusForbidden, "only an admin with MANAGE_API_KEYS can mint a key that never expires")
			return
		}
	}

	// Clamp TTL: default 90d, minimum 1d, maximum maxTTL.
	ttl := defaultTTL
	if ttlDays > 0 {
		ttl = time.Duration(ttlDays) * 24 * time.Hour
	}
	if ttl < minTTL {
		ttl = minTTL
	}
	if ttl > s.maxTTL {
		ttl = s.maxTTL
	}

	expiresAt := pgtype.Timestamptz{Time: time.Now().Add(ttl), Valid: true}
	if neverExpires {
		expiresAt = pgtype.Timestamptz{}
	}

	plaintext, hash, prefix, err := GenerateKey(scope)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "key generation failed")
		return
	}

	row, err := s.store.InsertAPIKey(r.Context(), sqlc.InsertAPIKeyParams{
		KeyHash:    hash,
		KeyPrefix:  prefix,
		OwnerEmail: owner,
		Name:       name,
		Scopes:     scopes,
		ExpiresAt:  expiresAt,
		MintedBy:   nilIfEmpty(mintedBy),
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "failed to store key")
		return
	}

	slog.Info("api key minted",
		"owner", owner,
		"minted_by", mintedBy,
		"id", uuid.UUID(row.ID.Bytes).String(),
		"scopes", scopes,
	)

	if s.notifyMint != nil {
		ev := Minted{
			OwnerEmail: owner,
			MintedBy:   mintedBy,
			Name:       row.Name,
			KeyPrefix:  row.KeyPrefix,
			Scopes:     row.Scopes,
			ExpiresAt:  timePtr(row.ExpiresAt),
		}
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			s.notifyMint(ctx, ev)
		}()
	}

	writeJSON(w, http.StatusCreated, createdKeyView{
		apiKeyView: toView(row),
		Key:        plaintext,
	})
}

func (s *Service) httpList(w http.ResponseWriter, r *http.Request) {
	email := auth.EmailFromContext(r.Context())
	if email == "" {
		writeErr(w, http.StatusUnauthorized, "unauthenticated")
		return
	}

	var rows []sqlc.ApiKey
	var err error
	all := false
	if r.URL.Query().Get("all") == "true" {
		ok, cerr := s.canManageAll(r.Context(), email)
		if cerr != nil {
			// Degrade to own-keys rather than 500: a permission-check blip must
			// not block a user from listing their own keys. Non-admins already
			// fall back to own-keys for ?all=true, so this stays consistent.
			slog.Error("api key list: canManageAll failed; showing own keys", "email", email, "err", cerr)
		}
		all = ok
	}
	if all {
		rows, err = s.store.ListAllAPIKeys(r.Context())
	} else {
		rows, err = s.store.ListAPIKeysByOwner(r.Context(), email)
	}
	if err != nil {
		slog.Error("api key list failed", "email", email, "err", err)
		writeErr(w, http.StatusInternalServerError, "failed to list keys")
		return
	}

	out := make([]apiKeyView, 0, len(rows))
	for _, row := range rows {
		out = append(out, toView(row))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Service) httpRevoke(w http.ResponseWriter, r *http.Request) {
	email := auth.EmailFromContext(r.Context())
	if email == "" {
		writeErr(w, http.StatusUnauthorized, "unauthenticated")
		return
	}

	u, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid id")
		return
	}
	pgID := pgtype.UUID{Bytes: u, Valid: true}

	// Self-service first: revoking your OWN key must not depend on the
	// (DB-backed, fallible) admin permission check. Only when the owner-scoped
	// revoke matches nothing do we consult canManageAll to let an admin revoke
	// another user's key.
	n, err := s.store.RevokeAPIKey(r.Context(), sqlc.RevokeAPIKeyParams{
		ID:         pgID,
		OwnerEmail: email,
	})
	if err != nil {
		slog.Error("api key revoke failed", "revoker", email, "err", err)
		writeErr(w, http.StatusInternalServerError, "failed to revoke key")
		return
	}
	if n == 0 {
		ok, cerr := s.canManageAll(r.Context(), email)
		if cerr != nil {
			slog.Error("api key revoke: canManageAll failed", "revoker", email, "err", cerr)
			writeErr(w, http.StatusInternalServerError, "failed to check permissions")
			return
		}
		if ok {
			n, err = s.store.RevokeAPIKeyByID(r.Context(), pgID)
			if err != nil {
				slog.Error("api key revoke (admin) failed", "revoker", email, "err", err)
				writeErr(w, http.StatusInternalServerError, "failed to revoke key")
				return
			}
		}
	}
	if n == 0 {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}

	slog.Info("api key revoked",
		"revoker", email,
		"id", u.String(),
	)

	w.WriteHeader(http.StatusNoContent)
}

// ─── JSON helpers ────────────────────────────────────────────────────────────

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func timePtr(t pgtype.Timestamptz) *time.Time {
	if !t.Valid {
		return nil
	}
	return &t.Time
}

func nilIfEmpty(v string) *string {
	if v == "" {
		return nil
	}
	return &v
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"detail": msg, "code": http.StatusText(code)})
}
