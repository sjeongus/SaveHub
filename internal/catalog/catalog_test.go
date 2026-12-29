package catalog

import "testing"

func TestGameKey(t *testing.T) {
	same := [][]string{
		{"Chrono Trigger", "Chrono Trigger (U) [!]", "Chrono Trigger (USA)", "chrono trigger.sfc"},
		{"Fire Emblem (USA, Australia)", "Fire Emblem (USA, Australia).gba", "Fire Emblem"},
		{"Super Metroid (Japan, USA) (En,Ja)", "Super Metroid"},
	}
	for _, g := range same {
		for _, s := range g[1:] {
			if GameKey(s) != GameKey(g[0]) {
				t.Errorf("%q and %q should share a key (%q vs %q)", g[0], s, GameKey(g[0]), GameKey(s))
			}
		}
	}
	different := [][2]string{
		{"Final Fantasy VII (USA) (Disc 1)", "Final Fantasy VII (USA) (Disc 2)"},
		{"Pokemon Red", "Pokemon Red (Hack)"},
		{"Pokemon Red", "Pokemon Blue"},
		{"ドラゴンクエスト3", "ファイナルファンタジー3"},
	}
	for _, d := range different {
		if GameKey(d[0]) == GameKey(d[1]) {
			t.Errorf("%q and %q must not share a key", d[0], d[1])
		}
	}
	if StripROMExt("Pokemon FireRed Rocket Edition.gba") != "Pokemon FireRed Rocket Edition" || StripROMExt("Golden Sun") != "Golden Sun" {
		t.Fatal("StripROMExt")
	}
	if c, ok := Lookup("gambatte"); !ok || len(c.Systems) != 2 || c.Companions == "" {
		t.Fatalf("gambatte entry: %+v", c)
	}
}

func TestAccentsFold(t *testing.T) {
	if GameKey("Pokémon Unbound") != GameKey("Pokemon Unbound") {
		t.Fatal("accented title should match the plain ROM name")
	}
}
