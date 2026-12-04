// Package config owns arti-server's runtime configuration. It is the only
// package allowed to read the process environment or configuration files.
//
// Configuration resolves in precedence order:
//
//  1. Safe defaults (Defaults).
//  2. An optional YAML file named by ARTI_CONFIG_FILE — structured,
//     non-secret settings only. Secret fields are invisible to the YAML
//     decoder (yaml:"-"), so a secret in the file fails as an unknown key.
//  3. Environment-variable overrides (the same names ServeCmd has always
//     used, so existing deployments keep working unchanged).
//
// Downstream packages receive the section they need, never the environment.
package config

import (
	"fmt"
	"time"

	yaml "go.yaml.in/yaml/v3"
)

// Config is the typed root configuration for arti-server.
type Config struct {
	WriteOrigin   WriteOrigin   `yaml:"write_origin"`
	Server        Server        `yaml:"server"`
	Database      Database      `yaml:"database"`
	Storage       Storage       `yaml:"storage"`
	Auth          Auth          `yaml:"auth"`
	Admin         Admin         `yaml:"admin"`
	Search        Search        `yaml:"search"`
	Apps          Apps          `yaml:"apps"`
	Embedding     Embedding     `yaml:"embedding"`
	Share         Share         `yaml:"share"`
	Maps          Maps          `yaml:"maps"`
	HTMLEdit      HTMLEdit      `yaml:"html_edit"`
	Comments      Comments      `yaml:"comments"`
	Notifications Notifications `yaml:"notifications"`
	LLM           LLM           `yaml:"llm"`
	Dictation     Dictation     `yaml:"dictation"`
	Audit         Audit         `yaml:"audit"`
}

// WriteOrigin maps harness or harness/env to a session URL template.
type WriteOrigin struct {
	SessionURLTemplates map[string]string `yaml:"session_url_templates"`
}

// Server holds listener addressing and canonical URLs.
type Server struct {
	Addr         string `yaml:"addr"`
	BaseURL      string `yaml:"base_url"`
	WebURL       string `yaml:"web_url"`
	CookieSecure bool   `yaml:"cookie_secure"`
}

// Database holds the Postgres connection. The DSN embeds credentials, so it
// is environment-only.
type Database struct {
	URL string `yaml:"-"` // ARTI_DATABASE_URL, required
	// MaxConns is the server's connection-pool size. Left to pgx it is
	// max(4, NumCPU), which ties the pool to the pod's CPU allocation and
	// gives a small pod four connections. 0 restores that behaviour, or lets
	// a `pool_max_conns` in the DSN decide.
	MaxConns int `yaml:"max_conns"`
}

// Storage configures the S3-compatible blob store.
type Storage struct {
	Endpoint  string `yaml:"endpoint"` // empty = real AWS S3
	Region    string `yaml:"region"`
	Bucket    string `yaml:"bucket"` // required
	AccessKey string `yaml:"-"`      // AWS_ACCESS_KEY_ID; empty = ambient credential chain
	SecretKey string `yaml:"-"`      // AWS_SECRET_ACCESS_KEY
	UseSSL    bool   `yaml:"use_ssl"`
}

// Auth configures every authentication surface: interactive login, OIDC
// verification, session signing, device grants, API keys, and OBO brokering.
type Auth struct {
	// Mode selects how humans sign in:
	//
	//	"oidc"     built-in OpenID Connect login: arti runs the
	//	           authorization-code flow itself (requires issuer_url +
	//	           client_id, and normally a client secret).
	//	"proxy"    a trusted reverse proxy (oauth2-proxy, Cloudflare Access,
	//	           …) terminates authentication and injects identity
	//	           headers; arti must not be reachable except through it.
	//	"disabled" local development only; equivalent to ARTI_AUTH_DISABLED.
	//	""         legacy default: behaves like "proxy".
	Mode string `yaml:"mode"`

	IssuerURL string `yaml:"issuer_url"` // empty → OIDC disabled
	Audience  string `yaml:"audience"`
	// ClientID / ClientSecret are the OAuth client arti is registered as at
	// the issuer, used by the built-in "oidc" login mode.
	ClientID     string `yaml:"client_id"`
	ClientSecret string `yaml:"-"` // AUTH_OIDC_CLIENT_SECRET
	// Scopes requested during built-in login.
	Scopes []string `yaml:"scopes"`
	// GroupsClaim is the ID-token claim carrying group membership; providers
	// disagree on its name and some need it enabled explicitly.
	GroupsClaim    string   `yaml:"groups_claim"`
	RequiredGroups []string `yaml:"required_groups"`
	AllowedEmails  []string `yaml:"allowed_emails"`
	// AcceptedDomains may request an account at login (AUTH_ACCEPTED_DOMAINS).
	AcceptedDomains []string `yaml:"accepted_domains"`
	// ClosedDomains take no new accounts (AUTH_CLOSED_DOMAINS): `domain` or
	// `domain=replacement`, where replacement is the domain to log in with.
	ClosedDomains []string `yaml:"closed_domains"`
	// IdPGroupsMaxAge bounds how stale a login-captured IdP-group snapshot may
	// be before its `idp:<name>` access grants stop resolving (fail closed).
	// `idp:` grants therefore require an interactive login at least this often.
	// Zero disables `idp:` resolution entirely.
	IdPGroupsMaxAge Duration `yaml:"idp_groups_max_age"`
	ServiceSecret   string   `yaml:"-"` // ARTI_SERVICE_SECRET
	// ServiceEmail is the synthetic identity attributed to service-secret
	// callers.
	ServiceEmail string `yaml:"service_email"`
	SigningKey   string `yaml:"-"` // JWT_SIGNING_KEY
	TestMode     bool   `yaml:"test_mode"`
	Disabled     bool   `yaml:"disabled"`
	LocalEmail   string `yaml:"local_email"`
	// LogoutURL is where /auth/logout redirects after clearing the session
	// (e.g. an SSO proxy's sign-out endpoint). Empty → redirect to the app
	// base URL.
	LogoutURL        string  `yaml:"logout_url"`
	OAuthRegisterRPM int     `yaml:"oauth_register_rpm"`
	Device           Device  `yaml:"device"`
	APIKeys          APIKeys `yaml:"api_keys"`
	OBO              OBO     `yaml:"obo"`
}

// Duration is a time.Duration that round-trips through YAML in Go duration
// syntax ("24h"), so a dumped effective configuration is loadable again
// (plain time.Duration would marshal as bare nanoseconds, which the loader
// rejects as ambiguous).
type Duration time.Duration

// MarshalYAML emits the Go duration string form.
func (d Duration) MarshalYAML() (any, error) { return time.Duration(d).String(), nil }

// UnmarshalYAML accepts Go duration strings and rejects bare integers.
func (d *Duration) UnmarshalYAML(node *yaml.Node) error {
	parsed, err := time.ParseDuration(node.Value)
	if err != nil {
		return fmt.Errorf("invalid duration %q (want Go syntax like 24h)", node.Value)
	}
	*d = Duration(parsed)
	return nil
}

// Std returns the standard-library form.
func (d Duration) Std() time.Duration { return time.Duration(d) }

// Device configures the RFC 8628 device authorization grant.
type Device struct {
	TokenTTL       Duration `yaml:"token_ttl"`
	TokenMaxTTL    Duration `yaml:"token_max_ttl"`
	MaxUploadBytes int      `yaml:"max_upload_bytes"`
	CodeRPM        int      `yaml:"code_rpm"`
}

// APIKeys configures self-serve API keys.
type APIKeys struct {
	MaxTTL  Duration `yaml:"max_ttl"`
	MintRPM int      `yaml:"mint_rpm"`
}

// Share configures external timed share links: time-limited URLs that let a
// person with no arti account read one document. Disabled by default — the
// flag is the feature's backout, so nothing is exposed until it is set.
type Share struct {
	Enabled bool     `yaml:"enabled"`
	MaxTTL  Duration `yaml:"max_ttl"`
	OpenRPM int      `yaml:"open_rpm"`
	MintRPM int      `yaml:"mint_rpm"`
}

// Maps configures the MAP artifact type (DD-0079): a keyed key/value store
// per slug. Disabled by default — the flag is the feature's backout, and
// turning it off leaves stored entries untouched while the map routes 404.
type Maps struct {
	Enabled bool `yaml:"enabled"`
}

// HTMLEdit configures in-place text editing of HTML artifacts in the viewer.
// Disabled by default; the flag is the feature's backout.
type HTMLEdit struct {
	Enabled bool `yaml:"enabled"`
}

// Comments configures comment writes and notifications. RPM knobs are keyed by
// principal, not client IP, so programmatic callers cannot share an ingress bucket.
type Comments struct {
	GlobalRPM   int `yaml:"global_rpm"`
	ArtifactRPM int `yaml:"artifact_rpm"`
}

// OBO configures the on-behalf-of OAuth broker.
type OBO struct {
	CallbackBase string `yaml:"callback_base"` // empty → Server.BaseURL
	EncKey       string `yaml:"-"`             // ARTI_OBO_ENC_KEY; empty → derive from SigningKey
}

// Admin holds the administrator bootstrap allowlist.
type Admin struct {
	Emails []string `yaml:"emails"`
}

// Search configures OpenSearch. Empty endpoint disables it.
type Search struct {
	Endpoint string `yaml:"endpoint"`
	Username string `yaml:"username"`
	Password string `yaml:"-"` // OPENSEARCH_PASSWORD
	Region   string `yaml:"region"`
	// ReindexBatchSize is the page size for `arti-server reindex`.
	ReindexBatchSize int `yaml:"reindex_batch_size"`
}

// Apps configures APP-artifact serving.
type Apps struct {
	// MCPServersJSON is the raw ARTI_APP_MCP_SERVERS JSON map. It seeds the
	// app_mcp_servers table once, while that table is empty.
	MCPServersJSON string `yaml:"-"`
	// MCPAllowedHosts limits the hosts an admin may register a connector on:
	// exact hostnames, or ".example.com" for subdomains. Unset, it defaults to
	// the hosts ARTI_APP_MCP_SERVERS uses.
	MCPAllowedHosts []string `yaml:"mcp_allowed_hosts"`
	FrameAncestors  string   `yaml:"frame_ancestors"`
	// CallTimeoutMax caps the per-call timeout_ms an app may request through
	// the tool proxy. Keep it under the edge's read timeout.
	CallTimeoutMax Duration `yaml:"call_timeout_max"`
	// CallMaxInflight bounds concurrent upstream tool calls per process; 0
	// removes the bound.
	CallMaxInflight int `yaml:"call_max_inflight"`
}

// Embedding configures embed surfaces. The JSON carries per-surface shared
// secrets, so it is environment-only.
type Embedding struct {
	SurfacesJSON string `yaml:"-"` // ARTI_EMBED_SURFACES
}

// Notifications configures outbound notifications.
type Notifications struct {
	SlackBotToken string `yaml:"-"` // ARTI_SLACK_BOT_TOKEN
	// AccessRequestChannel receives new access requests; empty → not announced.
	AccessRequestChannel string `yaml:"-"` // ACCESS_REQUEST_SLACK_CHANNEL
	AccessRequestMention string `yaml:"-"` // ACCESS_REQUEST_SLACK_MENTION (Slack user ID)
}

// LLM configures the built-in llm.complete service.
type LLM struct {
	APIKey          string   `yaml:"-"` // ANTHROPIC_API_KEY; empty → llm disabled
	DefaultModel    string   `yaml:"default_model"`
	AllowedModels   []string `yaml:"allowed_models"`
	RPMPerViewer    int      `yaml:"rpm_per_viewer"`
	TPHPerViewer    int64    `yaml:"tph_per_viewer"`
	TPHPerApp       int64    `yaml:"tph_per_app"`
	TPDPerOrg       int64    `yaml:"tpd_per_org"`
	USDPerViewerDay int64    `yaml:"usd_per_viewer_day"`
}

// Dictation configures voice input in the comment box (POST /api/dictate).
type Dictation struct {
	APIKey       string `yaml:"-"`              // OPENAI_API_KEY; empty → dictation disabled
	Language     string `yaml:"language"`       // ISO-639-1 sent to the provider; empty → detect per clip
	RPMPerViewer int    `yaml:"rpm_per_viewer"` // 0 = no cap
}

// LookupFn abstracts the process environment so Load is testable.
type LookupFn func(key string) (string, bool)

// Audit configures the access audit archive. Every request is always logged as
// an "audit" line; with Bucket set, the same events are also written to S3 as
// gzipped JSONL batches.
type Audit struct {
	Bucket        string   `yaml:"bucket"`
	Region        string   `yaml:"region"`   // empty = storage.region
	Endpoint      string   `yaml:"endpoint"` // empty = storage.endpoint
	FlushInterval Duration `yaml:"flush_interval"`
}
