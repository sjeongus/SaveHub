package adapter

import (
	"fmt"
	"path"
	"regexp"
	"strings"

	"savehub/internal/db"
)

// Kind of file a path maps to.
const (
	KindBattery = "battery"
	KindState   = "state"
	KindThumb   = "thumb"
)

// Match is the result of mapping a device-relative path onto an adapter.
type Match struct {
	Adapter      db.Adapter
	Kind         string // battery | state | thumb
	Stem         string
	CRC          string // ROM CRC32 when the template is keyed by it
	Slot         int
	Part         string // companion part name ("" for the main battery save / states)
	ConflictCopy bool   // path is a Syncthing *.sync-conflict-* copy
	OriginalRel  string // for conflict copies: the path the conflict shadows; else the path itself
}

// SaveType maps the kind onto the save_type column (thumbs belong to states).
func (m Match) SaveType() string {
	if m.Kind == KindBattery {
		return db.SaveBattery
	}
	return db.SaveState
}

// CoreName is the save_revisions core for this match: ” for battery saves,
// the adapter core for states (states are never portable across cores).
func (m Match) CoreName() string {
	if m.Kind == KindBattery {
		if m.Part != "" {
			return db.PartPrefix + m.Part
		}
		return ""
	}
	return m.Adapter.CoreName
}

// StateRel renders the paired state path for a thumbnail match (or the path itself for states).
func (m Match) StateRel() (string, error) {
	return m.Render(m.Adapter.StateTemplate)
}

// Render renders another template of the same adapter with this match's values.
func (m Match) Render(tmpl string) (string, error) {
	return RenderVars(tmpl, Vars{Ext: m.Adapter.BatteryExt, Core: m.Adapter.CoreName, Stem: m.Stem, CRC: m.CRC, Slot: m.Slot})
}

type compiled struct {
	a                     db.Adapter
	battery, state, thumb *Template
	parts                 []compiledPart
}

type compiledPart struct {
	name string
	t    *Template
}

// Matcher maps paths for one device.
type Matcher struct {
	adapters []compiled
	Errors   []error // templates that failed to compile (adapter skipped)
}

// NewMatcher compiles every adapter of a device.
func NewMatcher(adapters []db.Adapter) *Matcher {
	m := &Matcher{}
	for _, a := range adapters {
		c := compiled{a: a}
		var err error
		if c.battery, err = Compile(a.BatteryTemplate, a.BatteryExt, a.CoreName); err != nil {
			m.Errors = append(m.Errors, err)
			continue
		}
		if a.StateTemplate != "" {
			if c.state, err = Compile(a.StateTemplate, a.BatteryExt, a.CoreName); err != nil {
				m.Errors = append(m.Errors, err)
				c.state = nil
			}
		}
		if a.StateThumbTemplate != "" && c.state != nil {
			if c.thumb, err = Compile(a.StateThumbTemplate, a.BatteryExt, a.CoreName); err != nil {
				m.Errors = append(m.Errors, err)
				c.thumb = nil
			}
		}
		comps, err := ParseCompanions(a.Companions)
		if err != nil {
			m.Errors = append(m.Errors, err)
		}
		for _, cp := range comps {
			t, err := Compile(cp.Template, a.BatteryExt, a.CoreName)
			if err != nil {
				m.Errors = append(m.Errors, fmt.Errorf("companion %s: %w", cp.Name, err))
				continue
			}
			c.parts = append(c.parts, compiledPart{cp.Name, t})
		}
		m.adapters = append(m.adapters, c)
	}
	return m
}

// syncConflictRe matches Syncthing conflict copies:
// <base>.sync-conflict-YYYYMMDD-HHMMSS-<DEVICEID7><ext>
var syncConflictRe = regexp.MustCompile(`^(.*)\.sync-conflict-\d{8}-\d{6}-[A-Z0-9]{7}(\.[^/.]*)?$`)

// StripSyncConflict returns the original path for a Syncthing conflict copy.
func StripSyncConflict(rel string) (string, bool) {
	dir, file := path.Split(rel)
	m := syncConflictRe.FindStringSubmatch(file)
	if m == nil {
		return rel, false
	}
	return dir + m[1] + m[2], true
}

// IsIgnored reports paths SaveHub never ingests: Syncthing internals and temp files.
func IsIgnored(rel string) bool {
	rel = strings.ReplaceAll(rel, "\\", "/")
	for _, part := range strings.Split(rel, "/") {
		switch {
		case part == ".stfolder", part == ".stversions", part == ".stignore":
			return true
		case strings.HasPrefix(part, ".syncthing.") && strings.HasSuffix(part, ".tmp"):
			return true
		case strings.HasPrefix(part, "~syncthing~") && strings.HasSuffix(part, ".tmp"):
			return true
		}
	}
	return false
}

// MatchAll returns every adapter interpretation of rel (thumb > state > battery
// within an adapter; adapters in id order). Callers use the first entry and may
// report ambiguity when more than one is returned.
func (m *Matcher) MatchAll(rel string) []Match {
	rel = strings.TrimPrefix(strings.ReplaceAll(rel, "\\", "/"), "/")
	if IsIgnored(rel) {
		return nil
	}
	orig, isConflict := StripSyncConflict(rel)
	var out []Match
	for _, c := range m.adapters {
		try := func(t *Template, kind string) bool {
			if t == nil {
				return false
			}
			f, ok := t.Match(orig)
			if !ok {
				return false
			}
			out = append(out, Match{Adapter: c.a, Kind: kind, Stem: f.Stem, CRC: f.CRC, Slot: f.Slot, ConflictCopy: isConflict, OriginalRel: orig})
			return true
		}
		if try(c.thumb, KindThumb) || try(c.state, KindState) {
			continue
		}
		// Companions before the main save: "{stem}.1.mcr" must not be read as
		// a main save with stem "X.1" when battery_ext is ".mcr".
		matchedPart := false
		for _, p := range c.parts {
			if f, ok := p.t.Match(orig); ok {
				out = append(out, Match{Adapter: c.a, Kind: KindBattery, Part: p.name, Stem: f.Stem, CRC: f.CRC, Slot: db.SlotBattery, ConflictCopy: isConflict, OriginalRel: orig})
				matchedPart = true
				break
			}
		}
		if matchedPart {
			continue
		}
		try(c.battery, KindBattery)
	}
	return out
}

// Match returns the first interpretation of rel.
func (m *Matcher) Match(rel string) (Match, bool) {
	all := m.MatchAll(rel)
	if len(all) == 0 {
		return Match{}, false
	}
	return all[0], true
}
