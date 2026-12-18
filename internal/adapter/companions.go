package adapter

import (
	"fmt"
	"path"
	"regexp"
	"strings"

	"savehub/internal/db"
)

// Companion is a file that travels with a battery save (an RTC file, an extra
// memory card, a PSP PARAM.SFO, ...).
type Companion struct {
	Name     string
	Template string
}

var partNameRe = regexp.MustCompile(`^[a-z0-9_]+$`)

// ParseCompanions parses "name=template; name=template" (also newline separated).
func ParseCompanions(s string) ([]Companion, error) {
	var out []Companion
	seen := map[string]bool{}
	for _, item := range strings.FieldsFunc(s, func(r rune) bool { return r == ';' || r == '\n' }) {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		name, tmpl, ok := strings.Cut(item, "=")
		name, tmpl = strings.TrimSpace(name), strings.TrimSpace(tmpl)
		if !ok || name == "" || tmpl == "" {
			return out, fmt.Errorf("companion %q: want name=template", item)
		}
		if !partNameRe.MatchString(name) {
			return out, fmt.Errorf("companion name %q: use lowercase letters, digits and _", name)
		}
		if seen[name] {
			return out, fmt.Errorf("companion %q listed twice", name)
		}
		seen[name] = true
		out = append(out, Companion{name, tmpl})
	}
	return out, nil
}

// FormatCompanions is the inverse of ParseCompanions.
func FormatCompanions(cs []Companion) string {
	var parts []string
	for _, c := range cs {
		parts = append(parts, c.Name+"="+c.Template)
	}
	return strings.Join(parts, "; ")
}

// TemplateFor returns the adapter template that stores key's save type / part.
func TemplateFor(a db.Adapter, k db.SaveKey) (string, bool) {
	if k.SaveType == db.SaveState {
		return a.StateTemplate, a.StateTemplate != ""
	}
	part := k.PartOf()
	if part == "" {
		return a.BatteryTemplate, true
	}
	comps, _ := ParseCompanions(a.Companions)
	for _, c := range comps {
		if c.Name == part {
			return c.Template, true
		}
	}
	return "", false
}

// PartExt is the file extension used to store a companion part in history.
func PartExt(tmpl string) string {
	if e := path.Ext(tmpl); e != "" && !strings.ContainsAny(e, "{}") {
		return e
	}
	return ".bin"
}
