// Plain-language, per-platform hints for the setup wizard.

export type DeviceKind = { id: string; label: string; hint: string; os: string; icon: string };

export const deviceKinds: DeviceKind[] = [
  { id: "android", label: "Android handheld", hint: "AYN Thor or Odin, Retroid, AYANEO Pocket, phones", os: "android", icon: "handheld" },
  { id: "muos", label: "muOS handheld", hint: "Anbernic RG35XX, RG40XX and others running muOS", os: "muos", icon: "handheld" },
  { id: "onion", label: "Miyoo Mini", hint: "Miyoo Mini / Mini Plus running OnionOS", os: "onion", icon: "handheld" },
  { id: "steamos", label: "Steam Deck", hint: "SteamOS, including EmuDeck setups", os: "steamos", icon: "console" },
  { id: "windows", label: "Windows PC", hint: "RetroArch on Windows", os: "windows", icon: "pc" },
  { id: "macos", label: "Mac", hint: "RetroArch on macOS", os: "macos", icon: "pc" },
  { id: "linux", label: "Linux", hint: "Desktop Linux and other Linux handhelds", os: "linux", icon: "pc" },
];

export const installSyncthing: Record<string, string> = {
  android: "Install Syncthing-Fork (from Google Play or F-Droid) and open it once.",
  muos: "Turn on Syncthing in muOS: Configuration → Web Services → Syncthing.",
  onion: "Install Syncthing from Onion's Package Manager (Apps), then start it.",
  steamos: "In Desktop Mode, install Syncthing from the Discover store (SyncThingy works too).",
  windows: "Install Syncthing for Windows from syncthing.net (SyncTrayzor is an easy option).",
  macos: "Install Syncthing for macOS from syncthing.net.",
  linux: "Install Syncthing from your package manager, or enable it in your firmware's services menu.",
};

export const addHubSteps: Record<string, string[]> = {
  android: ["Open Syncthing on the device.", "Go to Devices and tap +.", "Scan the code below (or paste the ID) and save."],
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
  return deviceKinds.find((k) => k.os === os)?.label.replace(" handheld", "") || (os ? os : "this device");
}
