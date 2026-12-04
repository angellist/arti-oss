package main

import (
	"strings"
	"testing"

	"golang.org/x/net/http/httpguts"

	"github.com/angellist/arti-oss/internal/writeorigin"
)

func clearOriginEnv(t *testing.T) {
	for _, key := range []string{envOriginRaw, envOriginHarness, envOriginEnv, envOriginAgent, envOriginSession, envOriginTurn, envOriginRun, envOriginTrigger, envOriginClient} {
		t.Setenv(key, "")
	}
}

func TestOriginFromEnv(t *testing.T) {
	clearOriginEnv(t)
	if got := writeorigin.ParseHeader(originHeaderFromEnv()); got.Client == "" || got.Harness != "" {
		t.Fatalf("%+v", got)
	}
	t.Setenv(envOriginRaw, "harness=runner, session=raw, unknown=value")
	t.Setenv(envOriginSession, "specific+session, turn=one two")
	t.Setenv(envOriginEnv, "prod")
	t.Setenv(envOriginRun, "weekly")
	t.Setenv(envOriginClient, "test-client")
	got := writeorigin.ParseHeader(originHeaderFromEnv())
	if got.Harness != "runner" || got.Session != "specific+session, turn=one two" || got.Env != "prod" || got.Run != "weekly" || got.Client != "test-client" || !got.Truncated {
		t.Fatalf("%+v", got)
	}
}

func TestOriginRawPlusRoundTrip(t *testing.T) {
	clearOriginEnv(t)
	t.Setenv(envOriginRaw, "session=ab+cd")
	got := writeorigin.ParseHeader(originHeaderFromEnv())
	if got.Session != "ab+cd" {
		t.Fatalf("%+v", got)
	}
}

func TestOriginOverCapReachesServerAsTruncated(t *testing.T) {
	clearOriginEnv(t)
	t.Setenv(envOriginRun, strings.Repeat("r", writeorigin.MaxValueLen+50))
	got := writeorigin.ParseHeader(originHeaderFromEnv())
	if !got.Truncated || len(got.Run) != writeorigin.MaxValueLen {
		t.Fatalf("truncated=%v run len=%d", got.Truncated, len(got.Run))
	}
}

func TestOriginRawControlBytesDoNotBreakTheRequest(t *testing.T) {
	clearOriginEnv(t)
	t.Setenv(envOriginRaw, "harness=runner,\nsession=multi\r\nline")
	h := originHeaderFromEnv()
	if !httpguts.ValidHeaderFieldValue(h) {
		t.Fatalf("invalid header value %q", h)
	}
	if got := writeorigin.ParseHeader(h); got.Harness != "runner" || got.Session != "multiline" {
		t.Fatalf("%+v", got)
	}
}
