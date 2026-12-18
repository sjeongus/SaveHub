// Package plugins defines the deterministic extension points of SaveHub:
// FormatConverter (layout/format transforms between cores) and MetadataParser
// (optional facts extracted from save bytes, stored in save_revisions.metadata_json).
//
// Implementations must be pure functions of their input: no network, no clocks,
// no randomness. Register them from an init() in this package (or a package
// imported by cmd/savehub) and reference them by ID from device_adapters.converter_id.
package plugins

import (
	"fmt"
	"sort"
	"sync"
)

// ConvertRequest describes one conversion.
type ConvertRequest struct {
	SystemID string
	SaveType string // "battery" | "state" | "part:<name>" (companion file; pass through if unknown)
	Core     string // the device adapter's core
	Ext      string // the device adapter's battery_ext
}

// FormatConverter maps between SaveHub's canonical bytes and a device-native
// representation. ToCanonical runs on ingest from a device whose adapter names
// this converter; FromCanonical runs on push to such a device.
// FromCanonical(ToCanonical(x)) should equal x for lossless converters.
type FormatConverter interface {
	ID() string
	ToCanonical(data []byte, req ConvertRequest) ([]byte, error)
	FromCanonical(data []byte, req ConvertRequest) ([]byte, error)
}

// MetadataParser extracts deterministic metadata (playtime, badges, save type…).
type MetadataParser interface {
	ID() string
	Supports(systemID, saveType string) bool
	Parse(data []byte, systemID, saveType string) (map[string]any, error)
}

var (
	mu         sync.RWMutex
	converters = map[string]FormatConverter{}
	parsers    = map[string]MetadataParser{}
)

// RegisterConverter adds a converter; duplicate IDs panic (programming error).
func RegisterConverter(c FormatConverter) {
	mu.Lock()
	defer mu.Unlock()
	if _, dup := converters[c.ID()]; dup {
		panic("duplicate converter " + c.ID())
	}
	converters[c.ID()] = c
}

// RegisterParser adds a metadata parser.
func RegisterParser(p MetadataParser) {
	mu.Lock()
	defer mu.Unlock()
	if _, dup := parsers[p.ID()]; dup {
		panic("duplicate parser " + p.ID())
	}
	parsers[p.ID()] = p
}

// Converter looks up a converter by ID. An empty ID means raw copy (nil, nil).
func Converter(id string) (FormatConverter, error) {
	if id == "" {
		return nil, nil
	}
	mu.RLock()
	defer mu.RUnlock()
	c, ok := converters[id]
	if !ok {
		return nil, fmt.Errorf("unknown converter %q", id)
	}
	return c, nil
}

// ConverterIDs lists registered converters.
func ConverterIDs() []string {
	mu.RLock()
	defer mu.RUnlock()
	var ids []string
	for id := range converters {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// ParseAll runs every parser supporting (system, type) and merges results under
// each parser's ID. Parser errors are recorded, never fatal.
func ParseAll(data []byte, systemID, saveType string) map[string]any {
	mu.RLock()
	var ps []MetadataParser
	for _, p := range parsers {
		if p.Supports(systemID, saveType) {
			ps = append(ps, p)
		}
	}
	mu.RUnlock()
	sort.Slice(ps, func(i, j int) bool { return ps[i].ID() < ps[j].ID() })
	if len(ps) == 0 {
		return nil
	}
	out := map[string]any{}
	for _, p := range ps {
		m, err := p.Parse(data, systemID, saveType)
		if err != nil {
			out[p.ID()] = map[string]any{"error": err.Error()}
			continue
		}
		if len(m) > 0 {
			out[p.ID()] = m
		}
	}
	return out
}
