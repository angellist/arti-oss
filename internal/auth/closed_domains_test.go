package auth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func withClosedDomains(t *testing.T, known map[string]bool, lookupErr error) {
	t.Helper()
	SetAllowedEmails([]string{"example.com", "old.example"})
	SetClosedDomains([]string{"Old.Example=example.com"})
	SetKnownUserCheck(func(_ context.Context, email string) (bool, error) {
		return known[email], lookupErr
	})
	t.Cleanup(func() {
		SetAllowedEmails([]string{"example.com", "example.org"})
		SetClosedDomains(nil)
		SetKnownUserCheck(nil)
	})
}

func ingressLogin(email string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, "/auth/google/login?return_to=/", nil)
	req.Header.Set(IngressEmailHeader, email)
	rec := httptest.NewRecorder()
	newIngressHandler(newFakeStore()).ServeHTTP(rec, req)
	return rec
}

func TestClosedDomainRefusesNewAccount(t *testing.T) {
	withClosedDomains(t, map[string]bool{"existing@old.example": true}, nil)

	rec := ingressLogin("new@old.example")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("new closed-domain login: status %d, want 403", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "Log in with your example.com email instead.") || !strings.Contains(body, `action="/auth/logout"`) {
		t.Fatalf("refusal page missing replacement domain or log-out button:\n%s", body)
	}
	if rec.Header().Get("Set-Cookie") != "" {
		t.Fatal("refused login must not mint a session cookie")
	}
}

func TestClosedDomainAdmitsExistingAccount(t *testing.T) {
	withClosedDomains(t, map[string]bool{"existing@old.example": true}, nil)

	if rec := ingressLogin("existing@old.example"); rec.Code != http.StatusFound {
		t.Fatalf("existing closed-domain login: status %d, want 302", rec.Code)
	}
	if rec := ingressLogin("someone@example.com"); rec.Code != http.StatusFound {
		t.Fatalf("open-domain login: status %d, want 302", rec.Code)
	}
}

func TestClosedDomainLookupFailureRefuses(t *testing.T) {
	withClosedDomains(t, nil, errors.New("db down"))

	if rec := ingressLogin("existing@old.example"); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("lookup failure: status %d, want 503", rec.Code)
	}
}

func TestClosedDomainBlocksMCPAuthorizeForNewAccount(t *testing.T) {
	at := strings.LastIndex(testUser, "@")
	withClosedDomains(t, nil, nil)
	SetAllowedEmails([]string{testUser[at+1:]})
	SetClosedDomains([]string{testUser[at+1:] + "=new.example"})
	st := newFakeMCPStore()
	st.register(testClientID, "Test Gateway", testRedirectURI)

	w := authorizeGET(t, testAuthorizeCfg(st), "")
	if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "new.example") {
		t.Fatalf("new closed-domain MCP authorize: %d %s", w.Code, w.Body.String())
	}
	if len(st.codes) != 0 {
		t.Fatal("minted a code for a new closed-domain account")
	}
}
