package scan

import (
	"testing"

	"savehub/internal/db"
)

func TestNormalizeAndSuggest(t *testing.T) {
	if got := NormalizeKey("Pokemon - Emerald Version (USA, Europe) [!]"); got != "pokemonemeraldversion" {
		t.Fatalf("got %q", got)
	}
	games := []db.Game{
		{ID: "gba/emerald", SystemID: "gba", CanonicalStem: "Pokemon - Emerald Version"},
		{ID: "gba/fusion", SystemID: "gba", CanonicalStem: "Metroid Fusion"},
		{ID: "snes/fusion", SystemID: "snes", CanonicalStem: "Metroid Fusion"},
	}
	if s := suggest(games, "gba", "Pokemon - Emerald Version (USA)"); s != "gba/emerald" {
		t.Fatalf("suggest = %q", s)
	}
	if s := suggest(games, "gba", "Zelda"); s != "" {
		t.Fatalf("unexpected suggestion %q", s)
	}
}
