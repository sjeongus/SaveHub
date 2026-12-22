package profiles

import "testing"

func TestAdaptersFromProfiles(t *testing.T) {
	ps := []Profile{
		{Layout: "onion", Base: "", Cores: []Core{{Dir: "Gambatte", Core: "gambatte", Systems: []string{"gb", "gbc"}, Ext: ".srm", Companions: "rtc={stem}.rtc"}}},
		{Layout: "retroarch", Base: "retroarch", Cores: []Core{{Dir: "GBA", Core: "dir_gba", Systems: []string{"gba"}, Ext: "sav", StatesWithSaves: true}}},
		{Layout: "pokedaisy", Base: "pokedaisy", Cores: []Core{{Core: "pokedaisy", Systems: []string{"gba"}, Ext: ".sav"}}},
	}
	ads, err := Adapters("thor", ps)
	if err != nil {
		t.Fatal(err)
	}
	if len(ads) != 4 {
		t.Fatalf("want 4 adapters, got %d", len(ads))
	}
	want := map[string][2]string{
		"gb|gambatte":   {"Saves/CurrentProfile/saves/Gambatte/{stem}{ext}", "Saves/CurrentProfile/states/Gambatte/{stem}.state{slot}"},
		"gba|dir_gba":   {"retroarch/saves/GBA/{stem}{ext}", "retroarch/saves/GBA/{stem}.state{slot}"},
		"gba|pokedaisy": {"pokedaisy/saves/{stem}{ext}", "pokedaisy/states/{crc32}/{pdslot}"},
	}
	for _, a := range ads {
		if w, ok := want[a.SystemID+"|"+a.CoreName]; ok && (a.BatteryTemplate != w[0] || a.StateTemplate != w[1]) {
			t.Errorf("%s/%s: %s | %s", a.SystemID, a.CoreName, a.BatteryTemplate, a.StateTemplate)
		}
		if a.CoreName == "gambatte" && a.Companions != "rtc=Saves/CurrentProfile/saves/Gambatte/{stem}.rtc" {
			t.Errorf("companions %q", a.Companions)
		}
		if a.CoreName == "dir_gba" && a.BatteryExt != ".sav" {
			t.Errorf("ext not normalised: %q", a.BatteryExt)
		}
	}
	// The same core serving the same system twice is rejected.
	if _, err := Adapters("thor", append(ps, Profile{Layout: "retroarch", Cores: []Core{{Dir: "Gambatte", Core: "gambatte", Systems: []string{"gb"}}}})); err == nil {
		t.Fatal("duplicate core/system must be rejected")
	}
	if l, _ := LayoutByID("pokedaisy"); l.AvailableOn("onion") || !l.AvailableOn("android") || !l.AvailableOn("") {
		t.Fatal("pokedaisy availability")
	}
	for _, l := range Layouts {
		if l.AvailableOn("slot") != (l.ID == "retroarch") {
			t.Fatalf("slot keeps saves as sorted RetroArch does, and only so: %s", l.ID)
		}
	}
	if GuessOS("AYN Thor") != "android" || GuessOS("Miyoo Mini Plus - OnionOS") != "onion" || GuessOS("Steam Deck") != "steamos" || GuessOS("rg35xxh_muos") != "muos" {
		t.Fatal("GuessOS")
	}
}
