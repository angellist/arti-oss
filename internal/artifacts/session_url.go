package artifacts

import (
	"net/url"
	"strings"

	"github.com/angellist/arti-oss/internal/writeorigin"
)

func (s *Service) SetSessionURLTemplates(templates map[string]string) {
	s.sessionURLTemplates = templates
}

func originSessionURL(o *writeorigin.Origin, templates map[string]string) string {
	if o == nil || o.Harness == "" || o.Session == "" || len(templates) == 0 {
		return ""
	}
	template := templates[o.Harness+"/"+o.Env]
	if template == "" {
		template = templates[o.Harness]
	}
	if !strings.Contains(template, "{session}") {
		return ""
	}
	derived := strings.ReplaceAll(template, "{session}", url.PathEscape(o.Session))
	parsed, err := url.Parse(derived)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "https" && parsed.Scheme != "http") {
		return ""
	}
	return derived
}
