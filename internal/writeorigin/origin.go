package writeorigin

import (
	"encoding/json"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Caps. Provenance is a debugging aid riding on every write, so the budget is
// deliberately small: enough for the closed schema,
// far too little to be used as a side-channel store. Exceeding any of them
// trims rather than rejects — see Normalize.
const (
	// MaxHeaderBytes bounds the work the middleware does per request before
	// it has decided anything. Beyond it the header is ignored wholesale
	// (a half-parsed 8 KiB header is not better data than none).
	MaxHeaderBytes = 2048
	// MaxValueLen bounds one value. 256 bytes holds a UUID, a
	// slug-ish agent name or a short trigger description with room to spare.
	MaxValueLen = 256
)

// Origin is closed, client-declared provenance, never used for authorization.
type Origin struct {
	// Harness is the software that ran the agent — "sandbox", "claude-code",
	// "cursor", "cron". The coarsest useful bucket, and the one a human
	// reaches for first.
	Harness string `json:"harness,omitempty"`
	// Agent is the configured agent identity within that harness ("coder",
	// "reviewer"). Distinct from `creator`: many agents share one
	// service identity.
	Agent string `json:"agent,omitempty"`
	// Session identifies the conversation/run. This is the key that makes
	// the whole mechanism worth having: given a surprising document, it is
	// what leads back to the transcript that produced it.
	Session string `json:"session,omitempty"`
	// Turn locates the write within that session.
	Turn string `json:"turn,omitempty"`
	// Run is the unit of work the session was executing (a run id, a
	// workflow run, a ticket).
	Run string `json:"run,omitempty"`
	// Trigger is what started the session — "slack", "cron", "github",
	// "api". Answers "was a human in the loop at all".
	Trigger string `json:"trigger,omitempty"`
	// Client is the writing program and version ("arti-cli/1.4.2"). Narrower
	// than Harness: the same harness writes through the CLI, the REST API
	// and MCP.
	Client  string `json:"client,omitempty"`
	Env     string `json:"env,omitempty"`
	unknown bool
	// Truncated marks a declaration that did not survive Normalize intact —
	// a value clipped or an unknown key dropped. Set by the server, never by the
	// caller: it is the difference between "the harness sent nothing else"
	// and "arti did not keep it".
	Truncated bool `json:"truncated,omitempty"`
}

// canonical maps a wire key to its setter. Single source of truth for which
// keys are canonical — the header parser, the JSON decoder and the docs all
// derive from it.
var canonical = map[string]func(*Origin, string){
	"env":     func(o *Origin, v string) { o.Env = v },
	"harness": func(o *Origin, v string) { o.Harness = v },
	"agent":   func(o *Origin, v string) { o.Agent = v },
	"session": func(o *Origin, v string) { o.Session = v },
	"turn":    func(o *Origin, v string) { o.Turn = v },
	"run":     func(o *Origin, v string) { o.Run = v },
	"trigger": func(o *Origin, v string) { o.Trigger = v },
	"client":  func(o *Origin, v string) { o.Client = v },
}

// CanonicalKeys returns the canonical wire keys, sorted. For docs and tests.
func CanonicalKeys() []string {
	out := make([]string, 0, len(canonical))
	for k := range canonical {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// IsZero reports a declaration with nothing in it — the common case, and the
// one that must store SQL NULL rather than `{}` so "declared nothing" and
// "predates the column" read alike.
func (o Origin) IsZero() bool {
	return o.Harness == "" && o.Agent == "" && o.Session == "" && o.Turn == "" &&
		o.Run == "" && o.Trigger == "" && o.Client == "" && o.Env == "" && !o.Truncated && !o.unknown
}

// UnmarshalJSON tolerates malformed annotations without failing a write.
func (o *Origin) UnmarshalJSON(b []byte) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil {
		*o = Origin{unknown: true}
		return nil
	}
	*o = Origin{}
	for k, rv := range raw {
		if k == "truncated" {
			// Decoded so a STORED record round-trips its marker. Request
			// bodies are stripped of it in Resolve instead — the decoder is
			// shared by both directions, and only one of them is a caller.
			_ = json.Unmarshal(rv, &o.Truncated)
			continue
		}
		v := scalarString(rv)
		if set, ok := canonical[strings.ToLower(k)]; ok {
			set(o, v)
			if v == "" && string(rv) != `""` {
				o.unknown = true
			}
			continue
		}
		o.unknown = true
	}
	return nil
}

// scalarString renders a JSON scalar as a string. Objects and arrays are
// dropped: provenance is flat by design, and a nested blob is how this column
// would quietly become a document store.
func scalarString(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var f json.Number
	if json.Unmarshal(raw, &f) == nil {
		return f.String()
	}
	var bl bool
	if json.Unmarshal(raw, &bl) == nil {
		return strconv.FormatBool(bl)
	}
	return ""
}

// ParseHeader reads the `X-Arti-Write-Origin` header form: comma-separated
// `key=value` pairs, values percent-encoded when they contain `,`, `=` or
// anything non-ASCII.
//
//	X-Arti-Write-Origin: harness=sandbox, agent=coder, session=55efa0b5-…, turn=7
//
// Deliberately forgiving — a pair without `=`, an empty value, a repeated key
// (last wins) — because the value of this header is entirely in the parts
// that did parse. It returns a normalized Origin; the zero Origin means
// nothing usable was declared.
func ParseHeader(h string) Origin {
	var o Origin
	if h == "" {
		return o
	}
	if len(h) > MaxHeaderBytes {
		// Over the cap the whole header is dropped: a header that long is a
		// misuse, and truncating it mid-pair would invent a value.
		return Origin{Truncated: true}
	}
	for _, pair := range strings.Split(h, ",") {
		k, v, ok := strings.Cut(pair, "=")
		if !ok {
			continue
		}
		k = strings.ToLower(strings.TrimSpace(k))
		v = strings.TrimSpace(v)
		if dec, err := url.PathUnescape(v); err == nil {
			v = dec
		}
		if k == "" || v == "" || k == "truncated" {
			continue
		}
		if set, ok := canonical[k]; ok {
			set(&o, v)
			continue
		}
		o.unknown = true
	}
	return o.Normalize()
}

// Merge fills missing header keys from the body, then normalizes.
func Merge(header, body Origin) Origin {
	base, over := body, header
	out := base
	if over.Harness != "" {
		out.Harness = over.Harness
	}
	if over.Env != "" {
		out.Env = over.Env
	}
	if over.Agent != "" {
		out.Agent = over.Agent
	}
	if over.Session != "" {
		out.Session = over.Session
	}
	if over.Turn != "" {
		out.Turn = over.Turn
	}
	if over.Run != "" {
		out.Run = over.Run
	}
	if over.Trigger != "" {
		out.Trigger = over.Trigger
	}
	if over.Client != "" {
		out.Client = over.Client
	}
	out.Truncated = base.Truncated || over.Truncated
	out.unknown = base.unknown || over.unknown
	return out.Normalize()
}

// Normalize applies the caps and strips anything unprintable. It never
// returns an error: a write is not worth failing over its provenance, so the
// worst case is a clipped value and Truncated set.
func (o Origin) Normalize() Origin {
	out := Origin{Truncated: o.Truncated || o.unknown}
	clip := func(s string) string {
		s = clean(s)
		if len(s) > MaxValueLen {
			out.Truncated = true
			s = s[:MaxValueLen]
			for !utf8.ValidString(s) {
				s = s[:len(s)-1]
			}
			return s
		}
		return s
	}
	out.Env = clip(o.Env)
	if out.Env != "" && out.Env != "prod" && out.Env != "staging" && out.Env != "dev" {
		out.Env = ""
		out.Truncated = true
	}
	out.Harness = clip(o.Harness)
	out.Agent = clip(o.Agent)
	out.Session = clip(o.Session)
	out.Turn = clip(o.Turn)
	out.Run = clip(o.Run)
	out.Trigger = clip(o.Trigger)
	out.Client = clip(o.Client)

	return out
}

// clean drops control characters and trims surrounding space. Provenance is
// rendered in a browser, a terminal and a log line; a value carrying a
// newline or an escape sequence would corrupt at least one of them.
func clean(s string) string {
	s = strings.TrimSpace(s)
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, s)
}

// JSON renders the storable form, or nil when nothing was declared. nil is
// what the store writes as SQL NULL, keeping "declared nothing" and "written
// before this shipped" a single state rather than two that look different and
// mean the same.
func (o Origin) JSON() json.RawMessage {
	if o.IsZero() {
		return nil
	}
	b, err := json.Marshal(o)
	if err != nil {
		return nil
	}
	return b
}

// Header renders the header form. The inverse of ParseHeader, for clients
// (the CLI) and for tests that want to round-trip.
func (o Origin) Header() string {
	var parts []string
	add := func(k, v string) {
		if v != "" {
			parts = append(parts, k+"="+strings.ReplaceAll(url.QueryEscape(v), "+", "%20"))
		}
	}
	add("harness", o.Harness)
	add("agent", o.Agent)
	add("session", o.Session)
	add("turn", o.Turn)
	add("run", o.Run)
	add("trigger", o.Trigger)
	add("client", o.Client)
	add("env", o.Env)
	return strings.Join(parts, ", ")
}

// Describe renders a one-line human summary ("sandbox/coder session … turn 7"),
// for logs and CLI output. Empty when nothing was declared.
func (o Origin) Describe() string {
	if o.IsZero() {
		return ""
	}
	var b strings.Builder
	switch {
	case o.Harness != "" && o.Agent != "":
		b.WriteString(o.Harness + "/" + o.Agent)
	case o.Harness != "":
		b.WriteString(o.Harness)
	case o.Agent != "":
		b.WriteString(o.Agent)
	}
	if o.Session != "" {
		if b.Len() > 0 {
			b.WriteString(" ")
		}
		b.WriteString("session " + o.Session)
	}
	if o.Turn != "" {
		if b.Len() > 0 {
			b.WriteString(" ")
		}
		b.WriteString("turn " + o.Turn)
	}
	if b.Len() == 0 {
		return o.Header()
	}
	return b.String()
}
