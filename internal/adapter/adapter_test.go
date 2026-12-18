package adapter

import (
	"strings"
	"testing"

	"savehub/internal/db"
)

func mustPreset(t *testing.T, preset, sys, core, dir, ext string) db.Adapter {
	t.Helper()
	a, err := FromPreset(preset, "dev", sys, core, dir, ext)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestLayouts(t *testing.T) {
	cases := []struct {
		name    string
		adapter db.Adapter
		rel     string
		want    *Match // nil = no match
	}{
		// RetroArch (sorted by core)
		{"ra battery", mustPreset(t, "retroarch", "gba", "mgba", "mGBA", ".srm"),
			"saves/mGBA/Pokemon Unbound.srm", &Match{Kind: KindBattery, Stem: "Pokemon Unbound", Slot: -1}},
		{"ra state slot0", mustPreset(t, "retroarch", "gba", "mgba", "mGBA", ".srm"),
			"states/mGBA/Pokemon Unbound.state", &Match{Kind: KindState, Stem: "Pokemon Unbound", Slot: 0}},
		{"ra state slot3", mustPreset(t, "retroarch", "gba", "mgba", "mGBA", ".srm"),
			"states/mGBA/Pokemon Unbound.state3", &Match{Kind: KindState, Stem: "Pokemon Unbound", Slot: 3}},
		{"ra state auto", mustPreset(t, "retroarch", "gba", "mgba", "mGBA", ".srm"),
			"states/mGBA/Pokemon Unbound.state.auto", &Match{Kind: KindState, Stem: "Pokemon Unbound", Slot: db.SlotAuto}},
		{"ra thumb", mustPreset(t, "retroarch", "gba", "mgba", "mGBA", ".srm"),
			"states/mGBA/Pokemon Unbound.state3.png", &Match{Kind: KindThumb, Stem: "Pokemon Unbound", Slot: 3}},
		{"ra stem with dots", mustPreset(t, "retroarch", "snes", "snes9x", "Snes9x", ".srm"),
			"saves/Snes9x/Super Mario World (U) [!].v1.1.srm", &Match{Kind: KindBattery, Stem: "Super Mario World (U) [!].v1.1", Slot: -1}},
		{"ra wrong core dir", mustPreset(t, "retroarch", "gba", "mgba", "mGBA", ".srm"),
			"saves/gpSP/Pokemon Unbound.srm", nil},
		{"ra wrong ext", mustPreset(t, "retroarch", "gba", "mgba", "mGBA", ".srm"),
			"saves/mGBA/Pokemon Unbound.sav", nil},
		{"ra nested dir is not a stem", mustPreset(t, "retroarch", "gba", "mgba", "mGBA", ".srm"),
			"saves/mGBA/sub/Pokemon.srm", nil},

		// OnionOS
		{"onion battery", mustPreset(t, "onion", "gba", "gpsp", "gpSP", ".srm"),
			"Saves/CurrentProfile/saves/gpSP/Pokemon Unbound.srm", &Match{Kind: KindBattery, Stem: "Pokemon Unbound", Slot: -1}},
		{"onion state", mustPreset(t, "onion", "gba", "gpsp", "gpSP", ".srm"),
			"Saves/CurrentProfile/states/gpSP/Pokemon Unbound.state1", &Match{Kind: KindState, Stem: "Pokemon Unbound", Slot: 1}},
		{"onion thumb", mustPreset(t, "onion", "gba", "gpsp", "gpSP", ".srm"),
			"Saves/CurrentProfile/states/gpSP/Pokemon Unbound.state1.png", &Match{Kind: KindThumb, Stem: "Pokemon Unbound", Slot: 1}},
		{"onion case sensitive", mustPreset(t, "onion", "gba", "gpsp", "gpSP", ".srm"),
			"saves/CurrentProfile/saves/gpSP/Pokemon Unbound.srm", nil},

		// muOS
		{"muos battery", mustPreset(t, "muos", "gba", "mgba", "mGBA", ".srm"),
			"MUOS/save/file/mGBA/Pokemon Unbound.srm", &Match{Kind: KindBattery, Stem: "Pokemon Unbound", Slot: -1}},
		{"muos state", mustPreset(t, "muos", "gba", "mgba", "mGBA", ".srm"),
			"MUOS/save/state/mGBA/Pokemon Unbound.state0", &Match{Kind: KindState, Stem: "Pokemon Unbound", Slot: 0}},
		{"muos thumb", mustPreset(t, "muos", "gba", "mgba", "mGBA", ".srm"),
			"MUOS/save/state/mGBA/Pokemon Unbound.state.png", &Match{Kind: KindThumb, Stem: "Pokemon Unbound", Slot: 0}},
		{"muos ps1 .mcd", mustPreset(t, "muos", "ps1", "swanstation", "SwanStation", ".mcd"),
			"MUOS/save/file/SwanStation/Final Fantasy VII (Disc 1).mcd", &Match{Kind: KindBattery, Stem: "Final Fantasy VII (Disc 1)", Slot: -1}},

		// Syncthing conflict copies and ignored files
		{"conflict battery", mustPreset(t, "retroarch", "gba", "mgba", "mGBA", ".srm"),
			"saves/mGBA/Pokemon Unbound.sync-conflict-20261201-101500-ABCDEF1.srm",
			&Match{Kind: KindBattery, Stem: "Pokemon Unbound", Slot: -1, ConflictCopy: true}},
		{"conflict state", mustPreset(t, "retroarch", "gba", "mgba", "mGBA", ".srm"),
			"states/mGBA/Pokemon Unbound.sync-conflict-20261201-101500-ABCDEF1.state2",
			&Match{Kind: KindState, Stem: "Pokemon Unbound", Slot: 2, ConflictCopy: true}},
		{"syncthing tmp ignored", mustPreset(t, "retroarch", "gba", "mgba", "mGBA", ".srm"),
			"saves/mGBA/.syncthing.Pokemon Unbound.srm.tmp", nil},
		{"stfolder ignored", mustPreset(t, "retroarch", "gba", "mgba", "mGBA", ".srm"),
			".stfolder/saves/mGBA/x.srm", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := NewMatcher([]db.Adapter{tc.adapter})
			if len(m.Errors) > 0 {
				t.Fatalf("compile errors: %v", m.Errors)
			}
			got, ok := m.Match(tc.rel)
			if tc.want == nil {
				if ok {
					t.Fatalf("expected no match, got %+v", got)
				}
				return
			}
			if !ok {
				t.Fatalf("expected match for %q", tc.rel)
			}
			if got.Kind != tc.want.Kind || got.Stem != tc.want.Stem || got.Slot != tc.want.Slot || got.ConflictCopy != tc.want.ConflictCopy {
				t.Fatalf("got kind=%s stem=%q slot=%d conflict=%v; want kind=%s stem=%q slot=%d conflict=%v",
					got.Kind, got.Stem, got.Slot, got.ConflictCopy, tc.want.Kind, tc.want.Stem, tc.want.Slot, tc.want.ConflictCopy)
			}
		})
	}
}

func TestRenderRoundTrip(t *testing.T) {
	for _, preset := range PresetNames() {
		a := mustPreset(t, preset, "gba", "mgba", "mGBA", ".sav")
		m := NewMatcher([]db.Adapter{a})
		slots := []int{0, 1, 9, db.SlotAuto}
		byCRC := strings.Contains(a.StateTemplate, "{crc32}")
		if byCRC {
			slots = []int{0, 1, 9} // {slotn} has no auto slot
		}
		for _, slot := range slots {
			rel, err := RenderVars(a.StateTemplate, Vars{Ext: a.BatteryExt, Core: a.CoreName, Stem: "Metroid Fusion", CRC: "1a2b3c4d", Slot: slot})
			if err != nil {
				t.Fatal(err)
			}
			got, ok := m.Match(rel)
			wantStem, wantCRC := "Metroid Fusion", ""
			if byCRC {
				wantStem, wantCRC = "", "1A2B3C4D"
			}
			if !ok || got.Kind != KindState || got.Slot != slot || got.Stem != wantStem || got.CRC != wantCRC {
				t.Fatalf("%s slot %d: rendered %q, matched %+v ok=%v", preset, slot, rel, got, ok)
			}
		}
		rel, _ := Render(a.BatteryTemplate, a.BatteryExt, a.CoreName, "Metroid Fusion", -1)
		if got, ok := m.Match(rel); !ok || got.Kind != KindBattery {
			t.Fatalf("%s battery round trip failed for %q", preset, rel)
		}
	}
}

func TestSlotnAndCorePlaceholders(t *testing.T) {
	a := db.Adapter{SystemID: "psp", CoreName: "ppsspp", BatteryExt: ".bin",
		BatteryTemplate: "{core}/SAVEDATA/{stem}{ext}", StateTemplate: "{core}/PPSSPP_STATE/{stem}_{slotn}.ppst"}
	m := NewMatcher([]db.Adapter{a})
	got, ok := m.Match("ppsspp/PPSSPP_STATE/ULUS10336_1.00_4.ppst")
	if !ok || got.Kind != KindState || got.Slot != 4 || got.Stem != "ULUS10336_1.00" {
		t.Fatalf("unexpected %+v %v", got, ok)
	}
	if _, err := Render(a.StateTemplate, a.BatteryExt, a.CoreName, "X", db.SlotAuto); err == nil {
		t.Fatal("expected error rendering auto slot into {slotn}")
	}
}

func TestRenderRejectsTraversal(t *testing.T) {
	if _, err := Render("saves/{stem}.srm", ".srm", "", "../etc/passwd", -1); err == nil {
		t.Fatal("expected traversal rejection")
	}
}

func TestCompileErrors(t *testing.T) {
	if _, err := Compile("saves/game.srm", ".srm", ""); err == nil {
		t.Fatal("template without {stem} must fail")
	}
	if _, err := Compile("{stem}.{slot}.{slotn}", ".srm", ""); err == nil {
		t.Fatal("two slot placeholders must fail")
	}
}

func TestCompanions(t *testing.T) {
	gb := db.Adapter{SystemID: "gbc", CoreName: "gambatte", BatteryExt: ".srm", BatteryTemplate: "saves/Gambatte/{stem}{ext}",
		Companions: "rtc=saves/Gambatte/{stem}.rtc"}
	psx := db.Adapter{SystemID: "ps1", CoreName: "mednafen_psx_hw", BatteryExt: ".mcr",
		BatteryTemplate: "saves/Beetle PSX HW/{stem}{ext}", Companions: "mcr1=saves/Beetle PSX HW/{stem}.1.mcr; mcr2=saves/Beetle PSX HW/{stem}.2.mcr"}
	psp := db.Adapter{SystemID: "psp", CoreName: "ppsspp", BatteryExt: ".BIN", BatteryTemplate: "saves/PPSSPP-Ext/{stem}/DATA{ext}",
		Companions: "sfo=saves/PPSSPP-Ext/{stem}/PARAM.SFO; icon=saves/PPSSPP-Ext/{stem}/ICON0.PNG"}
	m := NewMatcher([]db.Adapter{gb, psx, psp})
	if len(m.Errors) > 0 {
		t.Fatal(m.Errors)
	}
	cases := []struct{ rel, stem, part string }{
		{"saves/Gambatte/Pokemon Crystal Clear.srm", "Pokemon Crystal Clear", ""},
		{"saves/Gambatte/Pokemon Crystal Clear.rtc", "Pokemon Crystal Clear", "rtc"},
		{"saves/Beetle PSX HW/Xenogears (USA) (Disc 1).mcr", "Xenogears (USA) (Disc 1)", ""},
		{"saves/Beetle PSX HW/Xenogears (USA) (Disc 1).1.mcr", "Xenogears (USA) (Disc 1)", "mcr1"},
		{"saves/PPSSPP-Ext/ULUS10025SAVE000/DATA.BIN", "ULUS10025SAVE000", ""},
		{"saves/PPSSPP-Ext/ULUS10025SAVE000/PARAM.SFO", "ULUS10025SAVE000", "sfo"},
		{"saves/Gambatte/Pokemon Crystal Clear.sync-conflict-20261201-101500-ABCDEF1.rtc", "Pokemon Crystal Clear", "rtc"},
	}
	for _, c := range cases {
		got, ok := m.Match(c.rel)
		if !ok || got.Stem != c.stem || got.Part != c.part || got.Kind != KindBattery {
			t.Errorf("%s: got %+v ok=%v, want stem=%q part=%q", c.rel, got, ok, c.stem, c.part)
		}
		if c.part != "" && got.CoreName() != db.PartPrefix+c.part {
			t.Errorf("%s: core name %q", c.rel, got.CoreName())
		}
	}
	k := db.SaveKey{SaveType: db.SaveBattery, CoreName: "part:mcr2", Slot: -1}
	if tmpl, ok := TemplateFor(psx, k); !ok || tmpl != "saves/Beetle PSX HW/{stem}.2.mcr" {
		t.Fatalf("TemplateFor = %q %v", tmpl, ok)
	}
	if _, ok := TemplateFor(gb, k); ok {
		t.Fatal("adapter without that part must not provide a template")
	}
	for _, bad := range []string{"rtc", "RTC=x/{stem}", "a=x/{stem}; a=y/{stem}"} {
		if _, err := ParseCompanions(bad); err == nil {
			t.Errorf("ParseCompanions(%q) should fail", bad)
		}
	}
}

func TestPokedaisySlots(t *testing.T) {
	a := db.Adapter{SystemID: "gba", CoreName: "pokedaisy", BatteryExt: ".sav", BatteryTemplate: "saves/{stem}{ext}",
		StateTemplate: "states/{crc32}/{pdslot}", StateThumbTemplate: "states/{crc32}/{pdslot}.png"}
	m := NewMatcher([]db.Adapter{a})
	for rel, want := range map[string]int{"states/4b3d4957/ss3": 3, "states/4b3d4957/resume": db.SlotAuto, "states/4B3D4957/ss0": 0} {
		got, ok := m.Match(rel)
		if !ok || got.Kind != KindState || got.Slot != want || got.CRC != "4B3D4957" {
			t.Fatalf("%s: %+v %v", rel, got, ok)
		}
	}
	if got, ok := m.Match("states/4b3d4957/resume.png"); !ok || got.Kind != KindThumb || got.Slot != db.SlotAuto {
		t.Fatalf("resume thumbnail: %+v %v", got, ok)
	}
	for slot, want := range map[int]string{db.SlotAuto: "states/4b3d4957/resume", 7: "states/4b3d4957/ss7"} {
		if rel, err := RenderVars(a.StateTemplate, Vars{CRC: "4B3D4957", Slot: slot}); err != nil || rel != want {
			t.Fatalf("render %d: %q %v", slot, rel, err)
		}
	}
	if _, err := RenderVars(a.StateTemplate, Vars{CRC: "4B3D4957", Slot: 12}); err == nil {
		t.Fatal("slot 12 has no Pokedaisy file name")
	}
}
