package auth

import (
	"context"
	"log"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
)

// closedDomains are allowlisted domains that take no new accounts: an email
// there logs in only if arti already holds a users row for it. Each maps to
// the domain a new person should log in with instead ("" when none).
var (
	closedDomainsMu sync.RWMutex
	closedDomains   map[string]string
	knownUserCheck  atomic.Pointer[func(ctx context.Context, email string) (bool, error)]
)

// SetClosedDomains replaces the closed-domain list (AUTH_CLOSED_DOMAINS).
// Each entry is `domain` or `domain=replacement`.
func SetClosedDomains(entries []string) {
	m := map[string]string{}
	for _, e := range entries {
		dom, use, _ := strings.Cut(e, "=")
		dom = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(dom)), "@")
		use = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(use)), "@")
		if dom != "" {
			m[dom] = use
		}
	}
	closedDomainsMu.Lock()
	defer closedDomainsMu.Unlock()
	closedDomains = m
}

// ClosedDomains returns a copy of the closed-domain map.
func ClosedDomains() map[string]string {
	closedDomainsMu.RLock()
	defer closedDomainsMu.RUnlock()
	out := make(map[string]string, len(closedDomains))
	for k, v := range closedDomains {
		out[k] = v
	}
	return out
}

// SetKnownUserCheck installs the lookup reporting whether email already has a
// users row of any kind. nil removes it, which refuses every closed-domain login.
func SetKnownUserCheck(fn func(ctx context.Context, email string) (bool, error)) {
	if fn == nil {
		knownUserCheck.Store(nil)
		return
	}
	knownUserCheck.Store(&fn)
}

func closedDomain(email string) (use string, closed bool) {
	at := strings.LastIndex(email, "@")
	if at < 0 {
		return "", false
	}
	closedDomainsMu.RLock()
	defer closedDomainsMu.RUnlock()
	use, closed = closedDomains[strings.ToLower(email[at+1:])]
	return use, closed
}

// newAtClosedDomain reports whether email is at a closed domain and holds no
// account yet, with the domain to log in with instead.
func newAtClosedDomain(ctx context.Context, email string) (use string, blocked bool, err error) {
	use, closed := closedDomain(email)
	if !closed {
		return "", false, nil
	}
	if fn := knownUserCheck.Load(); fn != nil {
		known, err := (*fn)(ctx, email)
		if err != nil || known {
			return use, false, err
		}
	}
	return use, true, nil
}

func closedDomainMessage(email, use string) string {
	msg := "New accounts can't be created with a " + email[strings.LastIndex(email, "@")+1:] + " address."
	if use != "" {
		msg += " Log in with your " + use + " email instead."
	}
	return msg
}

// refuseClosedDomain writes the refusal and returns true when email is at a
// closed domain and holds no account yet.
func refuseClosedDomain(w http.ResponseWriter, r *http.Request, email string) bool {
	use, blocked, err := newAtClosedDomain(r.Context(), email)
	if err != nil {
		log.Printf("closed-domain account lookup failed: %v", err)
		http.Error(w, "could not check your account, try again", http.StatusServiceUnavailable)
		return true
	}
	if !blocked {
		return false
	}
	brandPage{
		Title:   "arti — use a different account",
		Heading: "Use a different account",
		Intro:   closedDomainMessage(email, use),
		Email:   email,
		Action:  &brandAction{Method: "GET", URL: "/auth/logout", Submit: "Log out"},
	}.renderStatus(w, http.StatusForbidden)
	return true
}
