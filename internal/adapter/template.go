// Package adapter compiles device path templates into matchers and renderers.
//
// Template placeholders:
//
//	{stem}   game filename stem (no directory separators)
//	{ext}    the adapter's battery_ext (e.g. ".srm"), matched literally
//	{slot}   RetroArch slot suffix: "" = slot 0, "N" = slot N, ".auto" = auto slot
//	{slotn}  plain numeric slot (always digits)
//	{core}   the adapter's core_name, matched literally
//	{crc32}  the ROM's CRC32 as 8 hex digits (frontends that key folders by ROM
//	         checksum, e.g. Pokedaisy states); taken from games.rom_crc32
//
// Everything else is matched literally. Paths always use forward slashes and are
// relative to the device folder root.
package adapter

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"savehub/internal/db"
)

var crcRe = regexp.MustCompile(`^[0-9A-Fa-f]{8}$`)

var placeholderRe = regexp.MustCompile(`\{(stem|ext|slot|slotn|pdslot|core|crc32)\}`)

// Template is a compiled path template.
type Template struct {
	Raw      string
	re       *regexp.Regexp
	slotKind string // "", "slot" or "slotn"
}

// Fields extracted by a successful match.
type Fields struct {
	Stem string
	CRC  string // upper-case hex, when the template has {crc32}
	Slot int
}

// Compile turns a template into an anchored regular expression.
func Compile(tmpl, ext, core string) (*Template, error) {
	tmpl = strings.TrimPrefix(strings.ReplaceAll(tmpl, "\\", "/"), "/")
	if tmpl == "" {
		return nil, fmt.Errorf("empty template")
	}
	if !strings.Contains(tmpl, "{stem}") && !strings.Contains(tmpl, "{crc32}") {
		return nil, fmt.Errorf("template %q has no {stem} or {crc32}", tmpl)
	}
	t := &Template{Raw: tmpl}
	var b strings.Builder
	b.WriteString("^")
	last := 0
	seen := map[string]bool{}
	for _, loc := range placeholderRe.FindAllStringSubmatchIndex(tmpl, -1) {
		b.WriteString(regexp.QuoteMeta(tmpl[last:loc[0]]))
		name := tmpl[loc[2]:loc[3]]
		switch name {
		case "stem":
			if seen["stem"] {
				b.WriteString(`(?:[^/]+?)`) // repeated stem: not captured twice
			} else {
				b.WriteString(`(?P<stem>[^/]+?)`)
			}
		case "ext":
			b.WriteString(regexp.QuoteMeta(ext))
		case "crc32":
			if seen["crc32"] {
				b.WriteString(`(?:[0-9A-Fa-f]{8})`)
			} else {
				b.WriteString(`(?P<crc32>[0-9A-Fa-f]{8})`)
			}
		case "core":
			b.WriteString(regexp.QuoteMeta(core))
		case "slot":
			if t.slotKind != "" {
				return nil, fmt.Errorf("template %q has more than one slot placeholder", tmpl)
			}
			t.slotKind = "slot"
			b.WriteString(`(?P<slot>\d+|\.auto)?`)
		case "slotn":
			if t.slotKind != "" {
				return nil, fmt.Errorf("template %q has more than one slot placeholder", tmpl)
			}
			t.slotKind = "slotn"
			b.WriteString(`(?P<slot>\d+)`)
		case "pdslot":
			// Pokedaisy: slots are "ss0".."ss9", the auto state is "resume".
			if t.slotKind != "" {
				return nil, fmt.Errorf("template %q has more than one slot placeholder", tmpl)
			}
			t.slotKind = "pdslot"
			b.WriteString(`(?P<slot>ss\d|resume)`)
		}
		seen[name] = true
		last = loc[1]
	}
	b.WriteString(regexp.QuoteMeta(tmpl[last:]))
	b.WriteString("$")
	re, err := regexp.Compile(b.String())
	if err != nil {
		return nil, err
	}
	t.re = re
	return t, nil
}

// HasSlot reports whether the template carries a slot placeholder.
func (t *Template) HasSlot() bool { return t.slotKind != "" }

// Match extracts fields from a device-relative path.
func (t *Template) Match(rel string) (Fields, bool) {
	m := t.re.FindStringSubmatch(rel)
	if m == nil {
		return Fields{}, false
	}
	f := Fields{Slot: db.SlotBattery}
	for i, name := range t.re.SubexpNames() {
		switch name {
		case "stem":
			f.Stem = m[i]
		case "slot":
			f.Slot = parseSlot(m[i])
		case "crc32":
			f.CRC = strings.ToUpper(m[i])
		}
	}
	if strings.TrimSpace(f.Stem) == "" && f.CRC == "" {
		return Fields{}, false
	}
	if t.slotKind == "" {
		f.Slot = db.SlotBattery
	}
	return f, true
}

func parseSlot(s string) int {
	switch {
	case s == "":
		return 0
	case s == ".auto", s == "resume":
		return db.SlotAuto
	case strings.HasPrefix(s, "ss"):
		s = s[2:]
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0
	}
	return n
}

// Render produces a device-relative path for stem/slot (templates without
// {crc32}).
func Render(tmpl, ext, core, stem string, slot int) (string, error) {
	return RenderVars(tmpl, Vars{Ext: ext, Core: core, Stem: stem, Slot: slot})
}

// Vars are the values substituted into a template.
type Vars struct {
	Ext, Core, Stem, CRC string
	Slot                 int
}

// RenderVars produces a device-relative path.
func RenderVars(tmpl string, v Vars) (string, error) {
	ext, core, stem, slot := v.Ext, v.Core, v.Stem, v.Slot
	tmpl = strings.TrimPrefix(strings.ReplaceAll(tmpl, "\\", "/"), "/")
	if strings.Contains(tmpl, "{stem}") && (strings.ContainsAny(stem, "/\\") || stem == "" || stem == "." || stem == "..") {
		return "", fmt.Errorf("invalid stem %q", stem)
	}
	if strings.Contains(tmpl, "{crc32}") && !crcRe.MatchString(v.CRC) {
		return "", fmt.Errorf("template %q needs the game's ROM CRC32 (set rom_crc32 for this game)", tmpl)
	}
	var rerr error
	out := placeholderRe.ReplaceAllStringFunc(tmpl, func(ph string) string {
		switch ph {
		case "{stem}":
			return stem
		case "{crc32}":
			// Frontends that key folders by ROM checksum (Pokedaisy) use
			// lowercase hex; SaveHub stores it uppercase and matches either.
			return strings.ToLower(v.CRC)
		case "{pdslot}":
			switch {
			case slot == db.SlotAuto:
				return "resume"
			case slot >= 0 && slot <= 9:
				return "ss" + strconv.Itoa(slot)
			}
			rerr = fmt.Errorf("slot %d has no Pokedaisy equivalent (ss0-ss9, resume)", slot)
			return ""
		case "{ext}":
			return ext
		case "{core}":
			return core
		case "{slot}":
			switch {
			case slot == db.SlotAuto:
				return ".auto"
			case slot <= 0:
				return ""
			default:
				return strconv.Itoa(slot)
			}
		case "{slotn}":
			if slot < 0 {
				rerr = fmt.Errorf("slot %d cannot be rendered into {slotn}", slot)
				return ""
			}
			return strconv.Itoa(slot)
		}
		return ph
	})
	return out, rerr
}
