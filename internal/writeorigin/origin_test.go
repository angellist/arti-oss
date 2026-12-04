package writeorigin_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/angellist/arti-oss/internal/writeorigin"
)

func TestParseHeaderReadsTheCanonicalKeys(t *testing.T) {
	o := writeorigin.ParseHeader("harness=sandbox, agent=coder, session=55efa0b5-99e6, turn=7, trigger=slack")
	if o.Harness != "sandbox" || o.Agent != "coder" || o.Session != "55efa0b5-99e6" || o.Turn != "7" || o.Trigger != "slack" {
		t.Fatalf("parsed %+v", o)
	}
	if o.Truncated {
		t.Errorf("truncated on a well-formed header")
	}
}

// A value can hold a comma or an equals sign (a run description), so
// the header form percent-encodes and the parser decodes.
func TestParseHeaderDecodesEncodedValues(t *testing.T) {
	in := writeorigin.Origin{Harness: "sandbox", Run: "backfill funds, then reindex"}
	got := writeorigin.ParseHeader(in.Header())
	if got.Run != in.Run {
		t.Fatalf("run = %q, want %q (header was %q)", got.Run, in.Run, in.Header())
	}
}

// The parser keeps whatever parsed and drops the rest. A harness that emits
// one malformed pair should not lose the session id sitting next to it.
func TestParseHeaderKeepsTheUsableParts(t *testing.T) {
	o := writeorigin.ParseHeader("garbage, session=abc, =novalue, turn=")
	if o.Session != "abc" {
		t.Fatalf("session = %q, want the one pair that parsed", o.Session)
	}
	if o.Turn != "" {
		t.Errorf("turn = %q, want empty", o.Turn)
	}
}

func TestUnknownKeysAreDropped(t *testing.T) {
	o := writeorigin.ParseHeader("harness=sandbox, url=https%3A%2F%2Fexample.com, extra=value")
	if !o.Truncated {
		t.Fatal("unknown keys not marked truncated")
	}
	b := string(o.JSON())
	if strings.Contains(b, "url") || strings.Contains(b, "extra") {
		t.Fatalf("stored unknown keys: %s", b)
	}
}

// A caller cannot set `truncated`: it is the server's statement about its own
// storage, and a client that could set it could hide a clipped value.
func TestTruncatedIsNotCallerSettable(t *testing.T) {
	o := writeorigin.ParseHeader("harness=sandbox, truncated=false")
	if o.Truncated {
		t.Fatal("header set truncated")
	}
	// A stored record round-trips its marker (the read path shares this
	// decoder)…
	var stored writeorigin.Origin
	if err := json.Unmarshal([]byte(`{"harness":"sandbox","truncated":true}`), &stored); err != nil {
		t.Fatal(err)
	}
	if !stored.Truncated {
		t.Fatal("stored record lost its truncated marker")
	}
	// …but the same field arriving in a request body is dropped, so a
	// caller cannot claim its declaration was clipped when it was not.
	if got := writeorigin.Resolve(t.Context(), &stored); got.Truncated {
		t.Fatal("caller-supplied truncated survived Resolve")
	}
}

// Caps trim; they never reject. A write must not fail because its provenance
// was oversized — the document is the thing that matters.
func TestNormalizeTrimsAndMarks(t *testing.T) {
	o := writeorigin.Origin{Harness: strings.Repeat("x", writeorigin.MaxValueLen+50)}.Normalize()
	if len(o.Harness) != writeorigin.MaxValueLen || !o.Truncated {
		t.Fatalf("normalized %+v", o)
	}
}

// Control characters would corrupt a log line, a terminal, or the HTML the
// viewer renders this into.
func TestNormalizeStripsControlCharacters(t *testing.T) {
	o := writeorigin.Origin{Agent: "coder\n\x1b[31mred", Session: "  abc  "}.Normalize()
	if strings.ContainsAny(o.Agent, "\n\x1b") {
		t.Errorf("agent = %q, want control characters stripped", o.Agent)
	}
	if o.Session != "abc" {
		t.Errorf("session = %q, want trimmed", o.Session)
	}
}

// An oversized header is dropped whole rather than cut mid-pair (half a
// session id is a wrong answer), but the record still says it lost something.
func TestOversizedHeaderIsDroppedAndMarkedTruncated(t *testing.T) {
	got := writeorigin.ParseHeader("session=" + strings.Repeat("a", writeorigin.MaxHeaderBytes))
	if !got.Truncated || got.Session != "" {
		t.Fatalf("parsed %+v, want no keys and truncated", got)
	}
}

// Header keys win; body keys fill gaps.
func TestMergeIsPerKeyWithHeaderWinning(t *testing.T) {
	header := writeorigin.Origin{Harness: "sandbox", Session: "s-1", Turn: "1"}
	body := writeorigin.Origin{Turn: "9"}
	got := writeorigin.Merge(header, body)
	if got.Turn != "1" {
		t.Errorf("turn = %q, want the header's", got.Turn)
	}
	if got.Session != "s-1" || got.Harness != "sandbox" {
		t.Errorf("merged %+v, want the header's session and harness preserved", got)
	}
}

// Harnesses that number their turns send a JSON number. Refusing it would
// fail the write over a type mismatch in an annotation.
func TestUnmarshalAcceptsNumericTurn(t *testing.T) {
	var o writeorigin.Origin
	if err := json.Unmarshal([]byte(`{"harness":"sandbox","turn":7,"extra":{"attempt":2}}`), &o); err != nil {
		t.Fatal(err)
	}
	if o.Turn != "7" {
		t.Errorf("turn = %q, want \"7\"", o.Turn)
	}
	if !o.Truncated && !writeorigin.Resolve(t.Context(), &o).Truncated {
		t.Fatal("unknown extra not marked")
	}
}

// A nested object is not provenance; keeping it is how this column becomes a
// document store.
func TestUnmarshalDropsNestedValues(t *testing.T) {
	var o writeorigin.Origin
	if err := json.Unmarshal([]byte(`{"harness":"sandbox","payload":{"a":1},"list":[1,2]}`), &o); err != nil {
		t.Fatal(err)
	}
	if !writeorigin.Resolve(t.Context(), &o).Truncated {
		t.Fatal("unknown payload not marked")
	}

}

// Nothing declared must store SQL NULL, so "declared nothing" and "written
// before this shipped" stay one state rather than two that look different and
// mean the same.
func TestJSONIsNilWhenNothingDeclared(t *testing.T) {
	if b := (writeorigin.Origin{}).JSON(); b != nil {
		t.Fatalf("JSON() = %s, want nil", b)
	}
	if b := (writeorigin.Origin{Harness: "sandbox"}).JSON(); b == nil {
		t.Fatal("JSON() = nil for a declared origin")
	}
}

func TestMiddlewarePutsTheHeaderInContext(t *testing.T) {
	var seen writeorigin.Origin
	h := writeorigin.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		seen = writeorigin.FromContext(r.Context())
	}))

	req := httptest.NewRequest(http.MethodPost, "/api/artifacts", nil)
	req.Header.Set(writeorigin.Header, "harness=sandbox, session=s-1")
	h.ServeHTTP(httptest.NewRecorder(), req)
	if seen.Session != "s-1" {
		t.Fatalf("session = %q, want s-1", seen.Session)
	}

	// Reads skip the parse entirely — the header is only ever consumed by a
	// write, and arti serves far more reads than writes.
	seen = writeorigin.Origin{}
	get := httptest.NewRequest(http.MethodGet, "/api/artifacts", nil)
	get.Header.Set(writeorigin.Header, "harness=sandbox, session=s-1")
	h.ServeHTTP(httptest.NewRecorder(), get)
	if !seen.IsZero() {
		t.Errorf("GET parsed %+v, want zero", seen)
	}
}

func TestResolveMergesContextAndBody(t *testing.T) {
	ctx := writeorigin.WithOrigin(t.Context(), writeorigin.Origin{Harness: "sandbox", Session: "s-1"})
	body := &writeorigin.Origin{Turn: "3"}
	got := writeorigin.Resolve(ctx, body)
	if got.Session != "s-1" || got.Turn != "3" {
		t.Fatalf("resolved %+v", got)
	}
	if bare := writeorigin.Resolve(t.Context(), nil); !bare.IsZero() {
		t.Errorf("resolved %+v from an undeclared request, want zero", bare)
	}
}

func TestDescribeReadsAsASentenceFragment(t *testing.T) {
	o := writeorigin.Origin{Harness: "sandbox", Agent: "coder", Session: "s-1", Turn: "7"}
	if got, want := o.Describe(), "sandbox/coder session s-1 turn 7"; got != want {
		t.Errorf("Describe() = %q, want %q", got, want)
	}
	if got := (writeorigin.Origin{}).Describe(); got != "" {
		t.Errorf("Describe() = %q for an empty origin, want \"\"", got)
	}
}

func TestClosedSchemaAndMalformedValues(t *testing.T) {
	for _, input := range []string{`{"env":"invalid"}`, `{"url":"https://example.com"}`, `{"session":{"nested":true}}`, `[]`, `"invalid"`} {
		var o writeorigin.Origin
		if err := json.Unmarshal([]byte(input), &o); err != nil {
			t.Fatal(err)
		}
		got := writeorigin.Resolve(t.Context(), &o)
		if !got.Truncated {
			t.Fatalf("missing truncation for %s: %+v", input, got)
		}
	}
	for _, env := range []string{"prod", "staging", "dev"} {
		o := writeorigin.ParseHeader("env=" + env + ", run=weekly")
		if o.Env != env || o.Run != "weekly" || o.Truncated {
			t.Fatalf("%+v", o)
		}
	}
}

func TestHeaderPreservesPlusAndEscapesDelimiters(t *testing.T) {
	if got := writeorigin.ParseHeader("session=ab+cd"); got.Session != "ab+cd" {
		t.Fatalf("%+v", got)
	}
	for _, session := range []string{"ab+cd", "ab cd", "ab+cd, e=f", ""} {
		in := writeorigin.Origin{Session: session}
		header := in.Header()
		if strings.Contains(header, "+") {
			t.Fatalf("unescaped plus: %q", header)
		}
		if got := writeorigin.ParseHeader(header); got.Session != session {
			t.Fatalf("header %q: %+v", header, got)
		}
	}
}
