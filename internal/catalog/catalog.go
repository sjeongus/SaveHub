// Package catalog knows how common frontends lay out saves: which on-disk core
// folders exist and which systems each one serves. It lets SaveHub present a
// system-based view and detect a device's layout without manual core setup.
package catalog

import (
	"regexp"
	"strings"
	"unicode"
)

// Core describes one emulator core's save folder.
type Core struct {
	Dir        string   // folder name on disk (RetroArch library name), e.g. "Gambatte"
	ID         string   // stable core id used in SaveHub, e.g. "gambatte"
	Systems    []string // systems whose saves live in this folder
	Companions string   // companion templates relative to the core folder, "rtc={stem}.rtc"
	// Primary is the system assumed for an unregistered game in this folder
	// when the folder serves several systems ("" = no assumption: ask).
	Primary string
}

// Pokedaisy is the flat-folder Pokedaisy app (not a RetroArch core folder).
var Pokedaisy Core

// Cores is keyed by lower-cased folder name.
var Cores = map[string]Core{}

func add(dir, id string, systems []string, companions string) {
	Cores[strings.ToLower(dir)] = Core{Dir: dir, ID: id, Systems: systems, Companions: companions}
}

func init() {
	gbx := []string{"gb", "gbc"}
	add("mGBA", "mgba", []string{"gba", "gb", "gbc"}, "")
	setPrimary("mGBA", "gba")
	add("gpSP", "gpsp", []string{"gba"}, "")
	add("VBA-M", "vbam", []string{"gba", "gb", "gbc"}, "")
	setPrimary("VBA-M", "gba")
	add("VBA Next", "vba_next", []string{"gba"}, "")
	add("Beetle GBA", "mednafen_gba", []string{"gba"}, "")
	add("Gambatte", "gambatte", gbx, "rtc={stem}.rtc")
	add("SameBoy", "sameboy", gbx, "")
	add("Gearboy", "gearboy", gbx, "")
	add("TGB Dual", "tgbdual", gbx, "")
	add("FCEUmm", "fceumm", []string{"nes", "fds"}, "")
	add("Nestopia", "nestopia", []string{"nes", "fds"}, "")
	add("Mesen", "mesen", []string{"nes", "fds"}, "")
	add("QuickNES", "quicknes", []string{"nes"}, "")
	for _, d := range []string{"Snes9x", "Snes9x 2002", "Snes9x 2005", "Snes9x 2005 Plus", "Snes9x 2010", "bsnes", "bsnes-hd beta",
		"bsnes-mercury Accuracy", "bsnes-mercury Balanced", "bsnes-mercury Performance", "Beetle bsnes", "Supafaust", "Beetle Supafaust", "Mesen-S"} {
		add(d, coreID(d), []string{"snes"}, "")
	}
	add("Mupen64Plus-Next", "mupen64plus_next", []string{"n64"}, "")
	add("ParaLLEl N64", "parallel_n64", []string{"n64"}, "")
	add("DeSmuME", "desmume", []string{"nds"}, "")
	add("melonDS", "melonds", []string{"nds"}, "")
	add("melonDS DS", "melondsds", []string{"nds"}, "")
	mcr := "mcr1={stem}.1.mcr; mcr2={stem}.2.mcr"
	add("Beetle PSX", "mednafen_psx", []string{"ps1"}, mcr)
	add("Beetle PSX HW", "mednafen_psx_hw", []string{"ps1"}, mcr)
	add("SwanStation", "swanstation", []string{"ps1"}, "")
	add("PCSX-ReARMed", "pcsx_rearmed", []string{"ps1"}, "")
	add("DuckStation", "duckstation", []string{"ps1"}, "")
	add("Genesis Plus GX", "genesis_plus_gx", []string{"genesis", "sms", "gg", "segacd"}, "")
	add("Genesis Plus GX Wide", "genesis_plus_gx_wide", []string{"genesis", "sms", "gg", "segacd"}, "")
	add("PicoDrive", "picodrive", []string{"genesis", "sms", "segacd", "32x"}, "")
	add("BlastEm", "blastem", []string{"genesis"}, "")
	add("Gearsystem", "gearsystem", []string{"sms", "gg"}, "")
	add("Beetle PCE", "mednafen_pce", []string{"pce", "pcecd"}, "")
	add("Beetle PCE Fast", "mednafen_pce_fast", []string{"pce", "pcecd"}, "")
	add("Beetle SuperGrafx", "mednafen_supergrafx", []string{"pce"}, "")
	add("Beetle Saturn", "mednafen_saturn", []string{"saturn"}, "")
	add("Yabause", "yabause", []string{"saturn"}, "")
	add("Kronos", "kronos", []string{"saturn"}, "")
	add("YabaSanshiro", "yabasanshiro", []string{"saturn"}, "")
	add("Flycast", "flycast", []string{"dc"}, "")
	add("Beetle NeoPop", "mednafen_ngp", []string{"ngp", "ngpc"}, "")
	add("RACE", "race", []string{"ngp", "ngpc"}, "")
	add("Beetle Cygne", "mednafen_wswan", []string{"ws", "wsc"}, "")
	add("Handy", "handy", []string{"lynx"}, "")
	add("Beetle Lynx", "mednafen_lynx", []string{"lynx"}, "")
	add("Beetle VB", "mednafen_vb", []string{"vb"}, "")
	// Pokedaisy keeps all its saves in one flat folder; its states are its own
	// (mGBA-based "extended .ss") format, so they only sync between Pokedaisy installs.
	Pokedaisy = Core{Dir: "", ID: "pokedaisy", Systems: []string{"gba", "gb", "gbc", "nds"}}

	// Folders named after the system (standalone emulators, some Android
	// frontends): e.g. "GBA/Pokemon Unbound.sav".
	for dir, sys := range map[string]string{"GBA": "gba", "GB": "gb", "GBC": "gbc", "NES": "nes", "FC": "nes", "SNES": "snes", "SFC": "snes",
		"N64": "n64", "NDS": "nds", "PS": "ps1", "PSX": "ps1", "PS1": "ps1", "MD": "genesis", "Genesis": "genesis", "SMS": "sms",
		"GG": "gg", "PCE": "pce", "NGP": "ngp", "WS": "ws"} {
		add(dir, "dir_"+strings.ToLower(dir), []string{sys}, "")
	}
}

func setPrimary(dir, sys string) {
	c := Cores[strings.ToLower(dir)]
	c.Primary = sys
	Cores[strings.ToLower(dir)] = c
}

// LookupID finds a core by its SaveHub id.
func LookupID(id string) (Core, bool) {
	for _, c := range Cores {
		if c.ID == id {
			return c, true
		}
	}
	return Core{}, false
}

func coreID(dir string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(dir) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	return strings.Trim(b.String(), "_")
}

// Lookup finds a core folder by name (case-insensitive).
func Lookup(dir string) (Core, bool) {
	c, ok := Cores[strings.ToLower(dir)]
	return c, ok
}

// romExts are ROM extensions some frontends keep in save filenames
// ("Fire Emblem (USA).gba.sav").
var romExts = []string{".gba", ".gbc", ".gb", ".nes", ".fds", ".sfc", ".smc", ".n64", ".z64", ".v64", ".nds", ".md", ".gen", ".smd",
	".sms", ".gg", ".pce", ".cue", ".chd", ".iso", ".pbp", ".bin", ".zip", ".7z", ".ngp", ".ngc", ".ws", ".wsc", ".lnx", ".vb"}

// StripROMExt removes a trailing ROM extension from a filename stem.
func StripROMExt(stem string) string {
	l := strings.ToLower(stem)
	for _, e := range romExts {
		if strings.HasSuffix(l, e) && len(stem) > len(e) {
			return stem[:len(stem)-len(e)]
		}
	}
	return stem
}

var accentFold = strings.NewReplacer(
	"á", "a", "à", "a", "â", "a", "ä", "a", "ã", "a", "å", "a", "Á", "A", "À", "A", "Â", "A", "Ä", "A",
	"é", "e", "è", "e", "ê", "e", "ë", "e", "É", "E", "È", "E", "Ê", "E", "Ë", "E",
	"í", "i", "ì", "i", "î", "i", "ï", "i", "Í", "I",
	"ó", "o", "ò", "o", "ô", "o", "ö", "o", "õ", "o", "Ó", "O", "Ö", "O",
	"ú", "u", "ù", "u", "û", "u", "ü", "u", "Ú", "U", "Ü", "U",
	"ñ", "n", "Ñ", "N", "ç", "c", "Ç", "C", "ß", "ss",
)

// FoldAccents replaces common accented Latin letters with plain ones
// ("Pokémon" -> "Pokemon"), so titles and ROM filenames compare equal.
func FoldAccents(s string) string { return accentFold.Replace(s) }

// tagRe matches dump/region/language/revision tags that do not change which
// game (and save format) a ROM is: (USA), (Europe), (En,Ja), (Rev 1), [!], (U).
var tagRe = regexp.MustCompile(`(?i)\s*(\((usa|europe|japan|world|korea|asia|australia|brazil|canada|china|france|germany|italy|spain|sweden|netherlands|u|e|j|ue|uj|jue|en|ja|fr|de|es|it|[a-z]{2}(,[a-z]{2})+|rev ?[0-9a-z.]+|v[0-9.]+|disc ?[0-9]+)` +
	`(, ?(usa|europe|japan|world|korea|asia|australia|brazil|canada|en|ja|fr|de|es|it))*\)|\[(!|a[0-9]*|b[0-9]*|h[0-9]*|o[0-9]*|t[0-9]*|f[0-9]*|p[0-9]*)\])`)

// GameKey is a deterministic grouping key for filename stems that name the
// same game on different devices: ROM extension and region/dump tags are
// removed, case and punctuation ignored. "(Disc 1)" is kept so multi-disc
// games stay separate; anything else in brackets (e.g. "(Hack)") is kept.
func GameKey(stem string) string {
	s := FoldAccents(StripROMExt(stem))
	disc := ""
	if m := regexp.MustCompile(`(?i)\(disc ?([0-9]+)\)`).FindStringSubmatch(s); m != nil {
		disc = "disc" + m[1]
	}
	s = tagRe.ReplaceAllString(s, "")
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		// Letters of any script count: dropping them would make every Japanese
		// title that ends in "3" the same game.
		if unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r) {
			b.WriteRune(r)
		}
	}
	return b.String() + disc
}
