package main

import (
	"os"
	"strings"
	"sync"

	"github.com/angellist/arti-oss/internal/writeorigin"
)

// Write-origin environment variables. A harness that shells out to the CLI —
// a cron job, an agent runner, a CI step — exports these once and every
// subsequent `arti add` / `arti append` carries them, with no per-command
// flag to remember and no wrapper script to maintain.
//
// ARTI_WRITE_ORIGIN is the escape hatch: the raw header form
// ("harness=sandbox, session=…"), for a caller that already builds it, or that
// prefers that representation. When both are set, the
// specific variables win key by key.
const (
	envOriginRaw     = "ARTI_WRITE_ORIGIN"
	envOriginEnv     = "ARTI_ORIGIN_ENV"
	envOriginClient  = "ARTI_ORIGIN_CLIENT"
	envOriginHarness = "ARTI_ORIGIN_HARNESS"
	envOriginAgent   = "ARTI_ORIGIN_AGENT"
	envOriginSession = "ARTI_ORIGIN_SESSION"
	envOriginTurn    = "ARTI_ORIGIN_TURN"
	envOriginRun     = "ARTI_ORIGIN_RUN"
	envOriginTrigger = "ARTI_ORIGIN_TRIGGER"
)

var (
	originOnce   sync.Once
	originHeader string
)

// originHeaderFromEnv builds the declaration this CLI process sends on every
// write.
//
// `client` is always set, even when the environment declares nothing: "this
// came from arti-cli v1.4.2" is itself provenance, and it is the one fact the
// CLI knows for certain about the write. Everything else is whatever the
// surrounding harness chose to export.
//
// Values go out unclipped and the raw pairs go first: the server keeps the last
// value per key, so the specific variables win, and only the server may clip a
// value and mark the record `truncated`.
func originHeaderFromEnv() string {
	env := writeorigin.Origin{
		Env:     os.Getenv(envOriginEnv),
		Harness: os.Getenv(envOriginHarness),
		Agent:   os.Getenv(envOriginAgent),
		Session: os.Getenv(envOriginSession),
		Turn:    os.Getenv(envOriginTurn),
		Run:     os.Getenv(envOriginRun),
		Trigger: os.Getenv(envOriginTrigger),
		Client:  "arti-cli/" + displayVersion(),
	}
	if client := os.Getenv(envOriginClient); client != "" {
		env.Client = client
	}
	// Control bytes would make net/http refuse the request, failing the write.
	raw := strings.TrimSpace(strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, os.Getenv(envOriginRaw)))
	if raw != "" {
		return raw + ", " + env.Header()
	}
	return env.Header()
}

// originHeaderValue caches the rendered header for the process lifetime. The
// environment cannot change under a single CLI invocation, and this runs on
// every request.
func originHeaderValue() string {
	originOnce.Do(func() { originHeader = originHeaderFromEnv() })
	return originHeader
}
