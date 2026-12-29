// Typed client for the SaveHub REST API.

export type Policy = { battery: boolean; states: boolean; source: string; prefer_core?: string };

export type DeviceFolder = { syncthing_folder_id: string; sub_path: string };
export type Device = {
  id: string;
  display_name: string;
  root_path: string;
  kind: "device" | "shared";
  members?: string[];
  folders?: DeviceFolder[];
  icon?: string;
};

export type DeviceCard = Device & {
  icon: string;
  systems: string[];
  games: number;
  last_sync: number;
  deferred?: string;
  disabled?: string;
  member_names?: string[];
  connected?: boolean;
  companion_paired?: boolean;
  apps: string[];
};

export type CompanionReport = {
  installed_packages?: string[];
  local_folders?: { id: string; label?: string; path?: string; state?: string }[];
  log?: string[];
  model?: string;
  os_version?: string;
  sync_mode?: "syncthing" | "direct";
};

export type CompanionStatus = {
  paired: boolean;
  model?: string;
  os_version?: string;
  syncthing_id?: string;
  sync_mode?: "syncthing" | "direct";
  last_seen?: number;
  installed_apps: string[];
  installed_packages?: string[];
  report?: CompanionReport;
};

export type CompanionCode = { code: string; expires_at: number };

export type CleanupItem = { path: string; game_id: string; game_title: string; system_id: string; save_type: string; size: number; mtime: number; in_history: boolean };

export type HubPath = { prefix: string; found: boolean; source: string; root_base: string };
export type OnboardDevice = { id: string; name: string; kind: string; os: string; icon: string; peer_id?: string; connected: boolean; folders: number; apps: number; companion: boolean; direct: boolean };
export type OnboardMember = { id: string; name: string; connected: boolean; move?: string; new_device?: string };
export type OnboardPeer = { id: string; name: string; connected: boolean; address?: string; pending: boolean; time?: number };
export type Onboarding = {
  dry_run: boolean;
  syncthing: { ok: boolean; error?: string; hub_id?: string; hub_name?: string };
  hub_path?: HubPath;
  devices: OnboardDevice[];
  shared: { id: string; name: string; members: OnboardMember[] }[];
  peers: OnboardPeer[];
};
export type ConnFolder = { id: string; label: string; sub_path: string; kind?: string; app?: string; state: "accepted" | "waiting" | "offline" | "missing"; completion: number };
export type Connection = {
  peer_id: string;
  peer_name?: string;
  hub_id?: string;
  hub_name?: string;
  connected?: boolean;
  address?: string;
  gui_url?: string;
  companion: CompanionStatus;
  folders: ConnFolder[];
  offers: { id: string; label: string; offered_by: string }[];
};
export type CompatApp = { device?: string; app: string; ext?: string };
export type CompatSystem = {
  id: string;
  name: string;
  saves_here: CompatApp[];
  saves_elsewhere: CompatApp[];
  notes: string[];
  states: { app: string; shared_with: string[]; not_with: CompatApp[] }[];
  syncing: boolean;
};

export type Peer = { id: string; name: string; connected: boolean; adopted: boolean; ignored: boolean };
export type IgnoredPeer = { id: string; name: string; ignored_at: number };

export type Overview = {
  devices: DeviceCard[];
  peers: Peer[];
  ignored_peers: IgnoredPeer[];
  stats: { games: number; open_conflicts: number; unmatched: number; queue: number };
  dry_run: boolean;
};

export type SystemCard = {
  id: string;
  display_name: string;
  apps: string[] | null;
  policy: Policy;
  rule_exists: boolean;
  games: number;
  games_on_device: number;
  supported: boolean;
  mode: "all" | "pick" | "off";
  picked: number;
  excluded: number;
  pending: boolean;
  default_app: string;
};

export type PendingChange = { id: number; kind: string; device_id: string; device_name: string; target: string; description: string; created_at: number };

export type ProfileCore = { dir: string; core: string; systems: string[]; ext: string; companions: string; states_with_saves: boolean; files?: number };
export type Profile = { id?: number; layout: string; base: string; cores: ProfileCore[]; root_id?: string };
export type ImportAsk = { folder: string; systems: string[]; stems: string[] };
export type DeviceImport = { direct: boolean; received: number; games: number; choosing: boolean; asks: ImportAsk[]; unknown_folders: { folder: string; files: number }[] };
export type LayoutDef = { id: string; name: string; description: string; saves: string; states: string; flat: boolean; platforms: string[]; available: boolean };
export type DeviceApps = {
  os: string;
  os_guessed: boolean;
  oses: { id: string; name: string }[];
  profiles: Profile[];
  staged_profiles: Profile[] | null;
  suggestion: Profile[];
  unknown_folders: string[] | null;
  layouts: LayoutDef[];
  catalog: { dir: string; core: string; systems: string[]; companions?: string }[];
  systems: { id: string; display_name: string }[];
  folders: DeviceFolder[] | null;
  manual_adapters: { id: number; system_id: string; core_name: string; battery_template: string }[];
  companion?: CompanionStatus;
};

export type DeviceDetail = {
  device: Device;
  icon: string;
  systems: SystemCard[];
  adapters: { id: number; system_id: string; core: string; app: string; battery_template: string; state_template: string; companions: string }[] | null;
  member_names: string[] | null;
  apps: string[];
  os: string;
  deferred?: string;
  disabled?: string;
  companion?: CompanionStatus;
};

export type Game = { id: string; system_id: string; canonical_stem: string; cover_url?: string; aliases?: string[]; rom_crc32?: string };

export type GameRow = Game & {
  policy: Policy;
  override: boolean;
  on_device: boolean;
  last_saved: number;
  revisions: number;
  has_conflict: boolean;
  states: number;
  pending: boolean;
};

export type Revision = {
  sha256: string;
  game_id: string;
  save_type: "battery" | "state";
  core_name: string;
  slot: number;
  byte_size: number;
  source_device_id?: string;
  source_mtime: number;
  ingested_at: number;
  storage_path: string;
  thumbnail_path?: string;
  metadata?: Record<string, unknown>;
  thumb_url?: string;
  file_url: string;
};

export type SaveKey = { game_id: string; save_type: string; core_name: string; slot: number };

export type Slot = {
  key: SaveKey;
  label: string;
  active_sha256: string;
  revisions: Revision[];
  holders: { device_id: string; name: string; icon: string; sha256: string; current: boolean; synced_at: number }[] | null;
};

export type Conflict = SaveKey & {
  id: number;
  device_id: string;
  incoming_sha256: string;
  expected_sha256: string;
  reason: string;
  status: string;
  created_at: number;
  resolved_at?: number;
  incoming_path?: string;
};

export type ConflictView = Conflict & {
  game: Game;
  device_name: string;
  incoming?: Revision;
  active?: Revision;
};

export type GameDetail = { game: Game; slots: Slot[]; conflicts: Conflict[] | null; device_names: Record<string, string> };

export type Activity = { revision: Revision; game: string; system_id: string; label: string; device: string };

export type Health = { status: string; sqlite: string; syncthing: string };

async function call<T>(method: string, path: string, body?: unknown): Promise<T> {
  const res = await fetch(path, {
    method,
    headers: body ? { "Content-Type": "application/json" } : {},
    body: body ? JSON.stringify(body) : undefined,
  });
  const data = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error((data as { error?: string }).error || res.statusText);
  return data as T;
}

export const api = {
  overview: () => call<Overview>("GET", "/api/overview"),
  setPeerIgnored: (id: string, ignored: boolean, name = "") => call("PUT", `/api/peers/${encodeURIComponent(id)}/ignored`, { ignored, name }),
  address: () => call<HubAddress>("GET", "/api/address"),
  setPort: (port: number) => call<{ port: number; restarting: boolean }>("PUT", "/api/address/port", { port }),
  update: () => call<UpdateStatus>("GET", "/api/update"),
  checkUpdate: () => call<UpdateStatus>("POST", "/api/update/check"),
  installUpdate: () => call<UpdateStatus>("POST", "/api/update/install"),
  health: () => fetch("/api/health").then((r) => r.json() as Promise<Health>),
  device: (id: string) => call<DeviceDetail>("GET", `/api/devices/${encodeURIComponent(id)}`),
  patchDevice: (id: string, body: { display_name?: string; icon?: string }) => call("PATCH", `/api/devices/${encodeURIComponent(id)}`, body),
  systemGames: (dev: string, sys: string) =>
    call<{ system: { id: string; display_name: string }; games: GameRow[]; apps: { id: string; name: string; default: boolean }[] | null }>(
      "GET",
      `/api/devices/${encodeURIComponent(dev)}/systems/${encodeURIComponent(sys)}`,
    ),
  game: (id: string) => call<GameDetail>("GET", `/api/game?id=${encodeURIComponent(id)}`),
  conflicts: (status = "open") => call<ConflictView[]>("GET", `/api/conflicts?status=${status}`),
  resolve: (id: number, action: string) => call<{ branch_game_id?: string }>("POST", `/api/conflicts/${id}/resolve`, { action }),
  rollback: (key: SaveKey, sha256: string) => call("POST", "/api/rollback", { ...key, sha256 }),
  subscribe: (body: {
    device_id: string;
    system_id?: string;
    game_id?: string;
    sync_battery: boolean;
    sync_states: boolean;
    mode: string;
    prefer_core?: string;
    delete_files?: boolean;
    clear_games?: boolean;
  }) => call("PUT", "/api/subscriptions", { ...body, stage: true }), // staged until "Apply changes"
  subscribeNow: (body: { device_id: string; system_id: string; sync_battery: boolean; sync_states: boolean; mode: string }) => call("PUT", "/api/subscriptions", body),
  pending: () => call<PendingChange[]>("GET", "/api/pending"),
  applyPending: () => call<{ applied: number }>("POST", "/api/pending/apply"),
  discardPending: (id?: number) => call("DELETE", id ? `/api/pending/${id}` : "/api/pending"),
  apps: (id: string) => call<DeviceApps>("GET", `/api/devices/${encodeURIComponent(id)}/apps`),
  saveApps: (id: string, body: { os?: string; profiles?: Profile[]; stage?: boolean }) => call("PUT", `/api/devices/${encodeURIComponent(id)}/apps`, body),
  activity: () => call<Activity[]>("GET", "/api/activity"),
  unmatched: () => call<{ device_id: string; rel_path: string; system_id?: string; stem?: string; reason: string; last_seen: number }[]>("GET", "/api/unmatched"),
  games: () => call<Game[]>("GET", "/api/games"),
  createGame: (system_id: string, canonical_stem: string) => call("POST", "/api/games", { system_id, canonical_stem }),
  createGames: (games: { system_id: string; stem: string }[]) => call<{ added: number }>("POST", "/api/games/bulk", { games }),
  deviceImport: (id: string) => call<DeviceImport>("GET", `/api/devices/${encodeURIComponent(id)}/import`),
  alias: (alias_stem: string, game_id: string) => call("POST", "/api/aliases", { alias_stem, game_id }),
  setCRC: (game_id: string, rom_crc32: string) => call("POST", "/api/games/crc", { game_id, rom_crc32 }),
  discover: (apply: boolean, subscribe = false) => call<DiscoverReport>("POST", "/api/discover", { apply, subscribe }),
  adopt: (apply: boolean) => call<AdoptReport>("POST", "/api/adopt", { apply }),
  split: (group: string, member: string, apply: boolean) => call<{ plan: SplitPlan; applied: boolean }>("POST", "/api/split", { group, member, apply }),
  splits: () => call<SplitJob[]>("GET", "/api/splits"),
  cleanupPreview: (id: string) => call<{ files: CleanupItem[]; dry_run: boolean }>("GET", `/api/devices/${encodeURIComponent(id)}/cleanup`),
  cleanupApply: (id: string, paths: string[]) =>
    call<{ removed: string[]; kept: Record<string, string> }>("POST", `/api/devices/${encodeURIComponent(id)}/cleanup`, { paths }),
  onboarding: () => call<Onboarding>("GET", "/api/onboarding"),
  addDevice: (body: { name: string; os?: string; icon?: string; syncthing_id?: string }) => call<{ id: string; display_name: string }>("POST", "/api/onboarding/devices", body),
  dismissPeer: (id: string) => call("DELETE", `/api/peers/${encodeURIComponent(id)}/pending`),
  connection: (id: string) => call<Connection>("GET", `/api/devices/${encodeURIComponent(id)}/connection`),
  acceptFolder: (id: string, body: { folder_id: string; label: string; sub_path?: string }) => call("POST", `/api/devices/${encodeURIComponent(id)}/folders/accept`, body),
  linkPeer: (id: string, syncthing_id: string) => call("POST", `/api/devices/${encodeURIComponent(id)}/link`, { syncthing_id }),
  compat: (id: string) => call<{ systems: CompatSystem[] }>("GET", `/api/devices/${encodeURIComponent(id)}/compat`),
  recommendApps: (id: string, layouts: string[]) =>
    call<{ profiles: Profile[]; detected: boolean }>("GET", `/api/devices/${encodeURIComponent(id)}/recommended-apps?layouts=${encodeURIComponent(layouts.join(","))}`),
  rescan: (device_id?: string) => call<{ queued: number | string }>("POST", "/api/rescan", { device_id, force: true }),
  companionCode: (id: string) => call<CompanionCode>("POST", `/api/devices/${encodeURIComponent(id)}/companion/code`),
  companionStatus: (id: string) => call<CompanionStatus>("GET", `/api/devices/${encodeURIComponent(id)}/companion`),
  companionUnpair: (id: string) => call<{ ok: boolean }>("DELETE", `/api/devices/${encodeURIComponent(id)}/companion`),
};

export type DiscoverReport = {
  devices: { device: string; layout: string; systems: string[]; folders: { path: string; core: string; systems: string[]; battery_ext: string; files: number }[]; unknown_folders?: string[] }[];
  games: { system: string; canonical_stem: string; aliases?: string[]; devices: string[]; existing_game_id?: string }[];
  needs_system: { stem: string; candidate_systems: string[]; paths: string[] }[];
  applied: boolean;
};

export type AdoptReport = {
  folders: { id: string; label: string; syncthing_path: string; members: string[]; save_files: number; state_files: number; status: string }[];
  groups: { device_id: string; display_name: string; root: string; folders: DeviceFolder[]; members: string[]; shared: boolean }[];
  discovery?: DiscoverReport;
  applied: boolean;
  notes: string[];
};

/** Updating SaveHub for Windows from the web UI. */
export type UpdateStatus = {
  supported: boolean;
  current: string;
  latest?: string;
  available: boolean;
  notes_url?: string;
  checked_at?: number;
  check_error?: string;
  phase: "idle" | "downloading" | "installing" | "failed";
  progress: number;
  error?: string;
};

export type HubAddress = { port: number; urls: string[]; desktop: boolean; docker: boolean };

export type SplitPlan = {
  group: string;
  member_id: string;
  member_name: string;
  new_device_id: string;
  folders: { old_folder_id: string; old_label: string; new_folder_id: string; new_label: string; sub_path: string; hub_syncthing_path: string }[];
  hub_changes: string[];
  device_steps: string[];
  warnings: string[];
};

export type SplitJob = { id: number; group_device_id: string; member_syncthing_id: string; new_device_id: string; status: string; message?: string; updated_at: number };
