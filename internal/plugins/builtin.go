package plugins

import "fmt"

func init() {
	RegisterConverter(identity{})
	RegisterParser(batterySizeParser{})
}

// identity is an explicit no-op converter (useful for testing the hook).
type identity struct{}

func (identity) ID() string                                               { return "identity" }
func (identity) ToCanonical(b []byte, _ ConvertRequest) ([]byte, error)   { return b, nil }
func (identity) FromCanonical(b []byte, _ ConvertRequest) ([]byte, error) { return b, nil }

// batterySizeParser records a human-readable guess of the battery save chip
// from the file size. Deterministic, metadata only.
type batterySizeParser struct{}

func (batterySizeParser) ID() string { return "size_class" }

func (batterySizeParser) Supports(system, saveType string) bool {
	return saveType == "battery" && (system == "gba" || system == "gb" || system == "gbc")
}

func (batterySizeParser) Parse(b []byte, system, _ string) (map[string]any, error) {
	class := "unknown"
	switch len(b) {
	case 512, 8 * 1024:
		class = "eeprom"
	case 32 * 1024:
		class = "sram"
	case 64 * 1024:
		class = "flash64k"
	case 128 * 1024:
		class = "flash128k"
	}
	if system != "gba" {
		class = fmt.Sprintf("%d KiB", len(b)/1024)
	}
	return map[string]any{"bytes": len(b), "class": class}, nil
}
