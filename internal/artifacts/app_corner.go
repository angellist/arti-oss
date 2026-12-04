package artifacts

import (
	"bytes"
	"encoding/json"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	sqlc "github.com/angellist/arti-oss/gen/sqlc"
	"github.com/angellist/arti-oss/internal/store/pgstore"
)

// appChrome is what arti overlays on its own top-level /app page. Embed
// surfaces pass nil: their host owns the chrome.
type appChrome struct {
	stale  *staleNotice
	corner *appCorner
}

// appCorner is the /app counterpart of the ?v=full corner strip: a ✕ back to
// the normal viewer, the read-access dot, and the version link.
type appCorner struct {
	ExitHref     string
	AccessHref   string
	VersionsHref string
	Version      int32
	Dot          string
	Tooltip      string
}

// appCornerFor builds the strip for row as reached at /app/{ident}. A UUID
// ident returns to /a/{uuid}; a slug returns to the slug view, pinned when the
// URL pinned a version.
func appCornerFor(row sqlc.Artifact, identIsUUID, versionPinned bool) *appCorner {
	c := &appCorner{}
	slug := ""
	if row.NamedSlug != nil {
		slug = *row.NamedSlug
	}
	switch {
	case identIsUUID || slug == "":
		c.ExitHref = "/a/" + pgstore.UUIDFromPG(row.ArtifactID).String()
	case versionPinned && row.Version != nil:
		c.ExitHref = "/s/" + url.PathEscape(slug) + "/" + strconv.Itoa(int(*row.Version))
	default:
		c.ExitHref = "/s/" + url.PathEscape(slug)
	}
	c.AccessHref = c.ExitHref + "?access=1"
	if slug != "" && row.Version != nil {
		c.Version = *row.Version
		c.VersionsHref = "/?slug=" + url.QueryEscape(slug) + "&order_by=version&order_dir=desc"
	}
	c.Dot, c.Tooltip = accessDot(row.AllowedAccess)
	return c
}

var domainPattern = regexp.MustCompile(`^\*@[^*?]+$`)

// accessDot mirrors accessTier in web/components/AccessButton.tsx: the dot
// colour and tooltip for a read-access list.
func accessDot(patterns []string) (dot, tooltip string) {
	const (
		public     = "#34d399"
		domain     = "#fbbf24"
		restricted = "#f43f5e"
	)
	if len(patterns) == 0 {
		return restricted, "creator and admins only"
	}
	allDomain := true
	for _, p := range patterns {
		if p == "*" {
			return public, "any authenticated user"
		}
		if !domainPattern.MatchString(p) {
			allDomain = false
		}
	}
	if allDomain {
		ds := make([]string, len(patterns))
		for i, p := range patterns {
			ds[i] = p[2:]
		}
		return domain, "restricted to: " + strings.Join(ds, ", ")
	}
	return restricted, "restricted to: " + strings.Join(patterns, ", ")
}

// appCornerJS builds the strip from the DOM (no innerHTML). The page has an
// opaque origin, so every control is a plain link: the access dot opens the
// normal viewer with its access dialog already open. Hidden when framed.
const appCornerJS = `(function(){
  var cfg = window.__ARTI_CORNER__;
  if(!cfg || !cfg.exit || window.top !== window){ return; }
  var ID = "arti-corner-strip", queued = false, S = 18;
  // Same rules as hostIsDark in web/lib/commentsOverlay.ts.
  function bright(c){
    var m = /^rgba?\(([^)]+)\)/.exec(c || "");
    if(!m){ return null; }
    var p = m[1].split(/[,/]+/).map(function(s){ return parseFloat(s.trim()); });
    if(p.length < 3 || isNaN(p[0]) || isNaN(p[1]) || isNaN(p[2])){ return null; }
    if(p.length > 3 && !isNaN(p[3]) && p[3] < 0.5){ return null; }
    return (0.2126*p[0] + 0.7152*p[1] + 0.0722*p[2]) / 255;
  }
  function dark(){
    var els = [document.body, document.documentElement];
    for(var i = 0; i < els.length; i++){
      if(!els[i]){ continue; }
      var bg = bright(getComputedStyle(els[i]).backgroundColor);
      if(bg !== null){ return bg < 0.5; }
    }
    if(document.body){
      var ink = bright(getComputedStyle(document.body).color);
      if(ink !== null && ink > 0.6){ return true; }
    }
    var cs = (getComputedStyle(document.documentElement).colorScheme || "").toLowerCase();
    if(!/\bdark\b/.test(cs)){ return false; }
    if(!/\blight\b/.test(cs)){ return true; }
    try { return !!(window.matchMedia && window.matchMedia("(prefers-color-scheme: dark)").matches); }
    catch(e){ return false; }
  }
  function cell(tag, left, label, title, href){
    var el = document.createElement(tag);
    el.href = href;
    el.title = title;
    el.setAttribute("aria-label", label);
    var d = dark();
    el.setAttribute("style", "position:fixed;top:var(--arti-top-strip,0px);left:" + left + "px;z-index:2147483645;" +
      "box-sizing:border-box;height:" + S + "px;min-width:" + S + "px;display:grid;place-items:center;padding:0;" +
      "border:0 solid " + (d ? "rgba(255,255,255,.14)" : "rgba(230,229,225,.9)") + ";border-width:0 1px 1px 0;" +
      "background:" + (d ? "rgba(32,32,30,.78)" : "rgba(255,255,255,.72)") + ";color:#9b9b95;opacity:.7;" +
      "-webkit-backdrop-filter:blur(12px);backdrop-filter:blur(12px);text-decoration:none;" +
      "font-family:ui-monospace,SFMono-Regular,Menlo,monospace;font-size:10px;line-height:1");
    el.addEventListener("mouseenter", function(){ el.style.opacity = "1"; });
    el.addEventListener("mouseleave", function(){ el.style.opacity = ".7"; });
    return el;
  }
  function mount(){
    if(!document.body || document.getElementById(ID)){ return; }
    var box = document.createElement("div");
    box.id = ID;
    var x = cell("a", 0, "back to normal view", "back to normal view", cfg.exit);
    var ns = "http://www.w3.org/2000/svg", svg = document.createElementNS(ns, "svg");
    svg.setAttribute("width", "11"); svg.setAttribute("height", "11"); svg.setAttribute("viewBox", "0 0 24 24");
    svg.setAttribute("fill", "none"); svg.setAttribute("stroke", "currentColor");
    svg.setAttribute("stroke-width", "2"); svg.setAttribute("stroke-linecap", "round");
    svg.setAttribute("aria-hidden", "true");
    var p = document.createElementNS(ns, "path");
    p.setAttribute("d", "M18 6 6 18M6 6l12 12");
    svg.appendChild(p); x.appendChild(svg); box.appendChild(x);
    var a = cell("a", S, "access: " + cfg.tooltip, cfg.tooltip, cfg.access);
    var dot = document.createElement("span");
    dot.setAttribute("aria-hidden", "true");
    dot.setAttribute("style", "display:block;width:7px;height:7px;border-radius:50%;background:" + cfg.dot);
    a.appendChild(dot); box.appendChild(a);
    if(cfg.versions){
      var v = cell("a", 2*S, "version " + cfg.version + ": show every version", "show every version of this slug", cfg.versions);
      v.style.padding = "0 4px";
      v.textContent = "v" + cfg.version;
      box.appendChild(v);
    }
    document.body.appendChild(box);
  }
  // Re-mount after an SPA replaces document.body, coalesced to one check a frame.
  function watch(){
    if(!window.MutationObserver){ return; }
    new MutationObserver(function(){
      if(queued || document.getElementById(ID)){ return; }
      queued = true;
      requestAnimationFrame(function(){ queued = false; mount(); });
    }).observe(document.documentElement, { childList: true, subtree: true });
  }
  function boot(){ mount(); watch(); }
  if(document.readyState === "loading"){ document.addEventListener("DOMContentLoaded", boot); }
  else { boot(); }
})();`

// injectAppCorner appends the corner strip to a served APP page. No-op for
// non-HTML and for a nil corner.
func injectAppCorner(body []byte, ct string, c *appCorner) []byte {
	if c == nil || !strings.HasPrefix(strings.ToLower(ct), "text/html") {
		return body
	}
	cfg := map[string]any{
		"exit":    c.ExitHref,
		"access":  c.AccessHref,
		"dot":     c.Dot,
		"tooltip": c.Tooltip,
	}
	if c.VersionsHref != "" {
		cfg["versions"] = c.VersionsHref
		cfg["version"] = c.Version
	}
	// json.Marshal escapes <, >, & — no value can break out of the <script>.
	raw, err := json.Marshal(cfg)
	if err != nil {
		return body
	}
	snippet := []byte("<script>window.__ARTI_CORNER__=" + string(raw) + ";</script><script>" + appCornerJS + "</script>")
	if i := bytes.LastIndex(bytes.ToLower(body), []byte("</body>")); i >= 0 {
		out := make([]byte, 0, len(body)+len(snippet))
		out = append(out, body[:i]...)
		out = append(out, snippet...)
		return append(out, body[i:]...)
	}
	return append(body, snippet...)
}
