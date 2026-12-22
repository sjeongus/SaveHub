// Plain-language, per-platform hints for the setup wizard.

export type DeviceKind = { id: string; label: string; hint: string; os: string; icon: string };

/** First question when adding a device: just the broad family. The exact OS is asked during setup. */
export const deviceKinds: DeviceKind[] = [
  { id: "android", label: "Android handheld or phone", hint: "AYN Thor or Odin, Retroid, AYANEO Pocket, phones and tablets", os: "android", icon: "handheld" },
  { id: "handheld", label: "Linux-based handheld", hint: "Anbernic, Miyoo and other retro handhelds running custom firmware", os: "", icon: "handheld" },
  { id: "handheldpc", label: "Handheld PC", hint: "Steam Deck, ROG Ally, Legion Go, MSI Claw", os: "", icon: "console" },
  { id: "pc", label: "Computer", hint: "Windows, Mac or Linux desktop or laptop", os: "", icon: "pc" },
];

export type OSChoice = { os: string; label: string; hint: string };

/** Second question, asked in device setup: which OS exactly, narrowed by the family picked above. */
export const osChoices: Record<string, OSChoice[]> = {
  handheld: [
    { os: "slot", label: "slot", hint: "Anbernic handhelds with the slot frontend, such as the RG35XXH. Pairs with a code" },
    { os: "muos", label: "muOS", hint: "Anbernic RG35XX, RG40XX and others" },
    { os: "onion", label: "OnionOS", hint: "Miyoo Mini / Mini Plus" },
    { os: "linux", label: "Something else", hint: "Knulli, ROCKNIX, Batocera and other Linux firmware" },
  ],
  handheldpc: [
    { os: "steamos", label: "SteamOS", hint: "Steam Deck or another handheld on SteamOS, including EmuDeck setups" },
    { os: "windows", label: "Windows", hint: "ROG Ally, Legion Go, MSI Claw as they ship" },
    { os: "linux", label: "Other Linux", hint: "Bazzite, ChimeraOS and similar" },
  ],
  pc: [
    { os: "windows", label: "Windows", hint: "" },
    { os: "macos", label: "macOS", hint: "" },
    { os: "linux", label: "Linux", hint: "" },
  ],
};
osChoices.all = [{ os: "android", label: "Android", hint: "" }, ...osChoices.handheld.slice(0, 3), { os: "steamos", label: "SteamOS", hint: "" }, ...osChoices.pc];

const osLabels: Record<string, string> = { android: "Android", muos: "muOS", slot: "slot", onion: "OnionOS", steamos: "SteamOS", windows: "Windows", macos: "macOS", linux: "Linux", ios: "iOS" };

/** slot, a frontend for Anbernic handhelds, has SaveHub built in and pairs with a code like the Android app. */
export const isSlot = (os?: string) => os === "slot";

/** The companion's OS as people know it: Android reports a bare number, slot a name. */
export const companionOS = (version?: string) => (!version ? "" : /^\d/.test(version) ? `Android ${version}` : version);

export const installSyncthing: Record<string, string> = {
  android: "Install Syncthing-Fork (from Google Play or F-Droid) and open it once.",
  muos: "Turn on Syncthing in muOS: Configuration → Web Services → Syncthing.",
  slot: "Turn on Syncthing in slot: General → Wi-Fi → Syncthing.",
  onion: "Install Syncthing from Onion's Package Manager (Apps), then start it.",
  steamos: "In Desktop Mode, install Syncthing from the Discover store (SyncThingy works too).",
  windows: "Install Syncthing for Windows from syncthing.net (SyncTrayzor is an easy option).",
  macos: "Install Syncthing for macOS from syncthing.net.",
  linux: "Install Syncthing from your package manager, or enable it in your firmware's services menu.",
};

export const addHubSteps: Record<string, string[]> = {
  android: ["Open Syncthing on the device.", "Go to Devices and tap +.", "Scan the code below (or paste the ID) and save."],
  slot: ["On the handheld, open General → Wi-Fi → Syncthing → Device ID. It shows the address and login of Syncthing's web page.", "Open that page on a computer and click Add Remote Device.", "Paste the ID below and save."],
  default: ["Open Syncthing's web page on the device (usually http://localhost:8384).", "Click Add Remote Device.", "Paste the ID below (or scan the code) and save."],
};

type Dirs = { saves: string; states: string };
const ra: Record<string, Dirs> = {
  android: { saves: "/storage/emulated/0/RetroArch/saves", states: "/storage/emulated/0/RetroArch/states" },
  steamos: { saves: "~/.var/app/org.libretro.RetroArch/config/retroarch/saves", states: "~/.var/app/org.libretro.RetroArch/config/retroarch/states" },
  linux: { saves: "~/.config/retroarch/saves", states: "~/.config/retroarch/states" },
  windows: { saves: "C:\\RetroArch-Win64\\saves", states: "C:\\RetroArch-Win64\\states" },
  macos: { saves: "~/Documents/RetroArch/saves", states: "~/Documents/RetroArch/states" },
};
const dirs: Record<string, Record<string, Dirs>> = {
  retroarch: ra,
  "retroarch-flat": ra,
  pokedaisy: { android: { saves: "/storage/emulated/0/Pokedaisy/saves", states: "/storage/emulated/0/Pokedaisy/states" } },
  onion: { onion: { saves: "/mnt/SDCARD/Saves/CurrentProfile/saves", states: "/mnt/SDCARD/Saves/CurrentProfile/states" } },
  muos: { muos: { saves: "/mnt/mmc/MUOS/save/file", states: "/mnt/mmc/MUOS/save/state" } },
};

/** Where an app keeps its saves/states on a platform ("" when unknown). */
export function appDir(layout: string, os: string, kind: string): string {
  const d = dirs[layout]?.[os];
  if (!d) return "";
  return kind === "states" ? d.states : d.saves;
}

export const appDirTip: Record<string, string> = {
  retroarch: "Not sure? In RetroArch open Settings → Directory: use the Save Files and Save States folders shown there.",
  "retroarch-flat": "Not sure? In RetroArch open Settings → Directory: use the Save Files and Save States folders shown there.",
  pokedaisy: "Pokedaisy keeps its saves and states folders inside its own data folder.",
  muos: "If your games are on the second SD card, use /mnt/sdcard instead of /mnt/mmc.",
  onion: "",
};

export function osName(os: string) {
  return osLabels[os] || os || "this device";
}
