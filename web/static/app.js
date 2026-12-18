"use strict";
// SaveHub UI: dependency-free, talks to the REST API on the same origin.

const $ = (sel, root = document) => root.querySelector(sel);
const esc = (s) => String(s ?? "").replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));
const fmtTime = (unix) => (unix ? new Date(unix * 1000).toLocaleString() : "—");
const fmtSize = (n) => (n == null ? "—" : n < 1024 ? `${n} B` : n < 1048576 ? `${(n / 1024).toFixed(1)} KiB` : `${(n / 1048576).toFixed(2)} MiB`);
const shortSha = (s) => (s ? s.slice(0, 12) : "—");
const slotLabel = (t, slot) => (t === "battery" ? "battery" : slot === -2 ? "auto slot" : `slot ${slot}`);
// Companion files are battery saves whose core_name is "part:<name>".
const saveLabel = (t, core, slot) =>
  core && core.startsWith("part:") ? `companion file: ${core.slice(5)}` : slotLabel(t, slot) + (core ? ` · ${core}` : "");

async function api(method, path, body) {
  const res = await fetch(path, {
    method,
    headers: body ? { "Content-Type": "application/json" } : {},
    body: body ? JSON.stringify(body) : undefined,
  });
  const data = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(data.error || res.statusText);
  return data;
}

function toast(msg, isError) {
  const t = $("#toast");
  t.textContent = msg;
  t.className = "toast" + (isError ? " error" : "");
  t.hidden = false;
  clearTimeout(toast._t);
  toast._t = setTimeout(() => (t.hidden = true), isError ? 6000 : 2500);
}

async function guarded(fn) {
  try {
    await fn();
  } catch (e) {
    toast(e.message, true);
  }
}

// ---------------- header status ----------------

async function refreshStatus() {
  try {
    const s = await api("GET", "/api/status");
    $("#dryrun").hidden = !s.dry_run;
    const cb = $("#conflict-badge");
    cb.hidden = !s.open_conflicts;
    cb.textContent = s.open_conflicts;
    const ub = $("#unmatched-badge");
    ub.hidden = !s.unmatched;
    ub.textContent = s.unmatched;
  } catch (_) {}
  try {
    const res = await fetch("/api/health");
    const h = await res.json();
    const dot = (ok) => `<span class="dot" style="background:var(${ok ? "--ok" : "--bad"})"></span>`;
    $("#health").innerHTML = `${dot(h.sqlite === "ok")}SQLite ${dot(h.syncthing === "ok")}Syncthing`;
    $("#health").title = `sqlite: ${h.sqlite}\nsyncthing: ${h.syncthing}`;
  } catch (_) {}
}

// ---------------- matrix ----------------

async function viewMatrix(el) {
  const m = await api("GET", "/api/matrix");
  if (!m.devices.length) {
    el.innerHTML = `<div class="panel empty">No devices yet. Add one under <a href="#setup">Setup</a>.</div>`;
    return;
  }
  const sysRule = (dev, sys) => m.subscriptions.find((s) => s.device_id === dev && s.system_id === sys && !s.game_id);
  const gameRule = (dev, gid) => m.subscriptions.find((s) => s.device_id === dev && s.game_id === gid);
  const hasAdapter = (dev, sys) => !!(m.adapter_systems[dev] || {})[sys];

  let html = `<h2>Subscriptions</h2>
  <p class="muted">Pick the systems each device should sync. Rows are systems and their games, columns are devices.
  <b>B</b> = battery saves, <b>S</b> = save states (only between identical cores). SaveHub writes each save into the folder
  that device's frontend expects for that system (shown under the checkboxes). Game rows inherit from their system unless overridden (↺ clears an override).</p>
  <div class="panel scroll"><table><thead><tr><th>System / Game</th>`;
  for (const d of m.devices) html += `<th class="cell">${esc(d.display_name)}<br><span class="muted mono">${esc(d.id)}</span></th>`;
  html += `</tr></thead><tbody>`;

  for (const sys of m.systems) {
    html += `<tr class="system-row"><td>${esc(sys.display_name)} <span class="muted mono">${esc(sys.id)}</span></td>`;
    for (const d of m.devices) {
      if (!hasAdapter(d.id, sys.id)) {
        html += `<td class="cell na" title="No adapter for this system">—</td>`;
        continue;
      }
      const r = sysRule(d.id, sys.id);
      const on = r && r.mode === "include";
      const coreList = (m.adapter_cores[d.id] || {})[sys.id] || [];
      const cores =
        coreList.length > 1 && on
          ? `new games → <select class="small" data-prefer="${esc(d.id)}|${esc(sys.id)}"><option value="">auto</option>${coreList
              .map((c) => `<option value="${esc(c.id)}" ${r.prefer_core === c.id ? "selected" : ""}>${esc(c.name)}</option>`)
              .join("")}</select>`
          : esc(coreList.map((c) => c.name).join(", "));
      html += `<td class="cell">
        <label><input type="checkbox" data-kind="sys" data-dev="${esc(d.id)}" data-sys="${esc(sys.id)}" data-field="b" ${on && r.sync_battery ? "checked" : ""}>B</label>
        <label><input type="checkbox" data-kind="sys" data-dev="${esc(d.id)}" data-sys="${esc(sys.id)}" data-field="s" ${on && r.sync_states ? "checked" : ""}>S</label>
        <div class="muted" style="font-size:11px;font-weight:normal">${cores}</div></td>`;
    }
    html += `</tr>`;
    for (const g of m.games.filter((g) => g.system_id === sys.id)) {
      html += `<tr><td>&nbsp;&nbsp;${esc(g.canonical_stem)} <a class="muted mono" href="#timeline/${encodeURIComponent(g.id)}">${esc(g.id)}</a></td>`;
      for (const d of m.devices) {
        if (!hasAdapter(d.id, sys.id)) {
          html += `<td class="cell na">—</td>`;
          continue;
        }
        const eff = m.effective[d.id][g.id];
        const override = gameRule(d.id, g.id);
        const gCores = (m.adapter_cores[d.id] || {})[sys.id] || [];
        const pref =
          gCores.length > 1 && eff.battery
            ? `<div><select class="small" title="App that receives this game on this device" data-gprefer="${esc(d.id)}|${esc(g.id)}">
                <option value="">${override && override.prefer_core ? "auto" : "as system"}</option>${gCores
                  .map((c) => `<option value="${esc(c.id)}" ${override && override.prefer_core === c.id ? "selected" : ""}>${esc(c.name)}</option>`)
                  .join("")}</select></div>`
            : "";
        html += `<td class="cell ${override ? "" : "inherited"}">
          <label><input type="checkbox" data-kind="game" data-dev="${esc(d.id)}" data-game="${esc(g.id)}" data-field="b" ${eff.battery ? "checked" : ""}>B</label>
          <label><input type="checkbox" data-kind="game" data-dev="${esc(d.id)}" data-game="${esc(g.id)}" data-field="s" ${eff.states ? "checked" : ""}>S</label>
          ${override ? `<button class="small" title="Clear override" data-reset="${esc(d.id)}|${esc(g.id)}">↺</button>` : ""}${pref}</td>`;
      }
      html += `</tr>`;
    }
  }
  html += `</tbody></table></div>`;
  el.innerHTML = html;

  el.querySelectorAll("input[type=checkbox]").forEach((cb) =>
    cb.addEventListener("change", () =>
      guarded(async () => {
        const td = cb.closest("td");
        const b = td.querySelector('[data-field="b"]').checked;
        const s = td.querySelector('[data-field="s"]').checked;
        const body = { device_id: cb.dataset.dev, sync_battery: b, sync_states: s };
        if (cb.dataset.kind === "sys") {
          body.system_id = cb.dataset.sys;
          body.mode = b || s ? "include" : "";
        } else {
          body.game_id = cb.dataset.game;
          body.mode = b || s ? "include" : "exclude";
        }
        if (!cb.checked) {
          body.delete_files = confirm(
            "Also delete the now-unsubscribed save files from this device's folder?\n\n" +
              "Files are only deleted after SaveHub verifies they are in history. Cancel keeps them on the device."
          );
        }
        await api("PUT", "/api/subscriptions", body);
        toast("Subscription updated");
        route();
      })
    )
  );
  el.querySelectorAll("[data-prefer]").forEach((sel) =>
    sel.addEventListener("change", () =>
      guarded(async () => {
        const [dev, sys] = sel.dataset.prefer.split("|");
        const r = sysRule(dev, sys);
        await api("PUT", "/api/subscriptions", {
          device_id: dev, system_id: sys, sync_battery: r.sync_battery, sync_states: r.sync_states, mode: r.mode, prefer_core: sel.value,
        });
        toast(sel.value ? "New games on this device will go to the chosen app" : "Automatic folder choice");
      })
    )
  );
  el.querySelectorAll("[data-gprefer]").forEach((sel) =>
    sel.addEventListener("change", () =>
      guarded(async () => {
        const [dev, gid] = sel.dataset.gprefer.split("|");
        const eff = m.effective[dev][gid];
        await api("PUT", "/api/subscriptions", {
          device_id: dev, game_id: gid, sync_battery: eff.battery, sync_states: eff.states, mode: "include", prefer_core: sel.value,
        });
        toast("Saved");
        route();
      })
    )
  );
  el.querySelectorAll("[data-reset]").forEach((btn) =>
    btn.addEventListener("click", () =>
      guarded(async () => {
        const [dev, gid] = btn.dataset.reset.split("|");
        await api("PUT", "/api/subscriptions", { device_id: dev, game_id: gid, mode: "" });
        route();
      })
    )
  );
}

// ---------------- conflicts ----------------

function previewHTML(rev, game) {
  if (rev && rev.thumb_url) return `<div class="preview"><img src="${esc(rev.thumb_url)}" alt="state thumbnail"></div>`;
  if (game && game.cover_url) return `<div class="preview"><img src="${esc(game.cover_url)}" alt="cover art"></div>`;
  return `<div class="preview">${rev && rev.save_type === "state" ? "no thumbnail" : "battery save"}</div>`;
}

function revDetails(rev) {
  if (!rev) return `<p class="muted">No revision.</p>`;
  const meta = rev.metadata || {};
  let extra = "";
  for (const [k, v] of Object.entries(meta)) {
    extra += `<dt>${esc(k)}</dt><dd>${esc(typeof v === "object" ? JSON.stringify(v) : v)}</dd>`;
  }
  return `<dl>
    <dt>Origin</dt><dd>${esc(rev.source_device_id || "hub")}</dd>
    <dt>Saved on device</dt><dd>${fmtTime(rev.source_mtime)}</dd>
    <dt>Received by hub</dt><dd>${fmtTime(rev.ingested_at)}</dd>
    <dt>Size</dt><dd>${fmtSize(rev.byte_size)}</dd>
    <dt>SHA-256</dt><dd class="mono">${shortSha(rev.sha256)}</dd>
    ${extra}
    <dt>File</dt><dd><a href="${esc(rev.file_url)}">download</a></dd></dl>`;
}

const reasonText = {
  syncthing_conflict_file: "Syncthing conflict copy",
  diverged_offline: "Edited offline from an older save",
  failed_validation: "Failed validation",
};

async function viewConflicts(el, params) {
  const status = params.get("status") || "open";
  const list = await api("GET", `/api/conflicts?status=${encodeURIComponent(status)}`);
  let html = `<h2>Conflicts</h2>
    <p><label class="muted">Show <select id="cstatus">
      <option value="open" ${status === "open" ? "selected" : ""}>open</option>
      <option value="all" ${status === "all" ? "selected" : ""}>all</option></select></label>
    <span class="muted">Outbound pushes for a save stay paused while it has an open conflict. Nothing is ever deleted from history.</span></p>`;
  if (!list.length) html += `<div class="panel empty">No ${status === "open" ? "open " : ""}conflicts.</div>`;
  html += `<div class="cards">`;
  for (const c of list) {
    const open = c.status === "open";
    html += `<div class="conflict">
      <header><div><b>${esc(c.game.canonical_stem || c.game_id)}</b>
        <span class="muted">· ${esc(saveLabel(c.save_type, c.core_name, c.slot))} · from <b>${esc(c.device_name)}</b></span></div>
        <div><span class="reason">${esc(reasonText[c.reason] || c.reason)}</span> <span class="muted">#${c.id} · ${fmtTime(c.created_at)} · ${esc(c.status)}</span></div></header>
      <div class="sides">
        <div class="side"><h4>Active in vault</h4>${previewHTML(c.active, c.game)}${revDetails(c.active)}</div>
        <div class="side"><h4>Incoming from ${esc(c.device_name)}</h4>${previewHTML(c.incoming, c.game)}${revDetails(c.incoming)}
          ${c.incoming_path ? `<p class="muted mono">${esc(c.incoming_path)}</p>` : ""}</div>
      </div>
      ${
        open
          ? `<div class="actions">
        <button data-resolve="${c.id}" data-action="keep_active">Keep Active</button>
        <button class="primary" data-resolve="${c.id}" data-action="keep_incoming" ${c.reason === "failed_validation" ? "disabled title='Incoming failed validation'" : ""}>Promote Incoming</button>
        <button data-resolve="${c.id}" data-action="branch">Keep Both (Branch)</button></div>`
          : ""
      }
    </div>`;
  }
  html += `</div>`;
  el.innerHTML = html;
  $("#cstatus").addEventListener("change", (e) => (location.hash = `#conflicts?status=${e.target.value}`));
  el.querySelectorAll("[data-resolve]").forEach((b) =>
    b.addEventListener("click", () =>
      guarded(async () => {
        const res = await api("POST", `/api/conflicts/${b.dataset.resolve}/resolve`, { action: b.dataset.action });
        toast(res.branch_game_id ? `Branched as ${res.branch_game_id}` : "Resolved");
        refreshStatus();
        route();
      })
    )
  );
}

// ---------------- timeline ----------------

async function viewTimeline(el, params, arg) {
  const games = await api("GET", "/api/games");
  const gid = arg || (games[0] && games[0].id);
  let html = `<h2>Timeline</h2><p><select id="tgame">`;
  for (const g of games) html += `<option value="${esc(g.id)}" ${g.id === gid ? "selected" : ""}>${esc(g.system_id)} · ${esc(g.canonical_stem)}</option>`;
  html += `</select></p>`;
  if (!gid) {
    el.innerHTML = html + `<div class="panel empty">No games yet.</div>`;
    return;
  }
  const t = await api("GET", `/api/timeline?game=${encodeURIComponent(gid)}`);
  const activeSet = new Set(t.active.map((a) => `${a.save_type}|${a.core_name}|${a.slot}|${a.active_sha256}`));
  const groups = new Map();
  for (const r of t.revisions) {
    const k = `${r.save_type}|${r.core_name}|${r.slot}`;
    if (!groups.has(k)) groups.set(k, []);
    groups.get(k).push(r);
  }
  if (!groups.size) html += `<div class="panel empty">No revisions for this game yet.</div>`;
  for (const [k, revs] of groups) {
    const [type, core, slot] = k.split("|");
    html += `<h3>${esc(saveLabel(type, core, Number(slot)))}</h3><div class="timeline-list">`;
    for (const r of revs) {
      const isActive = activeSet.has(`${k}|${r.sha256}`);
      const meta = r.metadata || {};
      const thumb = r.thumb_url ? `<img src="${esc(r.thumb_url)}" alt="">` : t.game.cover_url && type === "battery" ? `<img src="${esc(t.game.cover_url)}" alt="">` : type;
      html += `<div class="rev ${isActive ? "active" : ""}">
        <div class="thumb">${thumb}</div>
        <div>
          <div>${isActive ? `<span class="pill ok">active</span>` : ""}<span class="pill">${esc(r.source_device_id || "hub")}</span>
            ${meta.validation_error ? `<span class="pill warn">invalid</span>` : ""}${meta.branched_from ? `<span class="pill">branch</span>` : ""}
            <span class="mono">${shortSha(r.sha256)}</span> · ${fmtSize(r.byte_size)}</div>
          <div class="muted">saved ${fmtTime(r.source_mtime)} · received ${fmtTime(r.ingested_at)}${meta.note ? " · " + esc(meta.note) : ""}</div>
        </div>
        <div class="actions" style="margin:0">
          <a href="${esc(r.file_url)}"><button class="small">Download</button></a>
          ${isActive || meta.validation_error ? "" : `<button class="small" data-rollback='${esc(JSON.stringify({ game_id: r.game_id, save_type: r.save_type, core_name: r.core_name, slot: r.slot, sha256: r.sha256 }))}'>Rollback &amp; Re-push</button>`}
        </div></div>`;
    }
    html += `</div>`;
  }
  el.innerHTML = html;
  $("#tgame").addEventListener("change", (e) => (location.hash = `#timeline/${encodeURIComponent(e.target.value)}`));
  el.querySelectorAll("[data-rollback]").forEach((b) =>
    b.addEventListener("click", () =>
      guarded(async () => {
        if (!confirm("Make this revision active and push it to every subscribed device?\nThe current version stays in history.")) return;
        await api("POST", "/api/rollback", JSON.parse(b.dataset.rollback));
        toast("Rolled back and re-pushed");
        route();
      })
    )
  );
}

// ---------------- setup ----------------

async function viewSetup(el) {
  const [devices, adapters, presets, systems, games, unmatched] = await Promise.all([
    api("GET", "/api/devices"),
    api("GET", "/api/adapters"),
    api("GET", "/api/presets"),
    api("GET", "/api/systems"),
    api("GET", "/api/games"),
    api("GET", "/api/unmatched"),
  ]);
  const sysOpts = systems.map((s) => `<option value="${esc(s.id)}">${esc(s.id)} — ${esc(s.display_name)}</option>`).join("");
  const devOpts = devices.map((d) => `<option value="${esc(d.id)}">${esc(d.id)}</option>`).join("");
  const gameOpts = (sys) =>
    games.filter((g) => !sys || g.system_id === sys).map((g) => `<option value="${esc(g.id)}">${esc(g.canonical_stem)} (${esc(g.id)})</option>`).join("");

  let html = `<h2>Setup</h2>
    <div class="panel"><h3>Detect layouts</h3>
    <p class="muted">Looks at every device folder, recognises RetroArch / OnionOS / muOS core folders, maps them to systems and finds the games.
    Preview first; Apply registers folders, games and aliases (device files are never touched).</p>
    <div class="actions"><button id="disc-preview">Preview</button><button class="primary" id="disc-apply">Apply</button>
    <label class="muted"><input type="checkbox" id="disc-sub"> also subscribe devices to their detected systems</label></div>
    <div id="disc-out"></div></div>`;

  html += `<div class="panel"><h3>Unmatched files (${unmatched.length})</h3>`;
  if (!unmatched.length) html += `<p class="muted">Everything on the devices maps to a known game.</p>`;
  else {
    html += `<div class="scroll"><table><thead><tr><th>Device</th><th>Reason</th><th>Path</th><th>Fix</th></tr></thead><tbody>`;
    for (const u of unmatched) {
      const cands = (u.system_id || "").split(",").filter(Boolean);
      const fix =
        u.reason === "unknown_game" || u.reason === "ambiguous_system"
          ? cands
              .map(
                (sys) => `<button class="small" data-newgame="${esc(sys)}|${esc(u.stem)}">Create “${esc(u.stem)}”${cands.length > 1 ? ` as ${esc(sys)}` : ""}</button>`
              )
              .join(" ") +
            ` <select class="small" data-aliasfor="${esc(cands[0] || "")}|${esc(u.stem)}"><option value="">Alias to…</option>${cands.map((c) => gameOpts(c)).join("")}</select>`
          : u.reason === "no_adapter_match"
          ? `<span class="muted">extend an adapter template</span>`
          : `<span class="muted">—</span>`;
      html += `<tr><td>${esc(u.device_id)}</td><td>${esc(u.reason)}</td><td class="mono">${esc(u.rel_path)}</td><td>${fix}</td></tr>`;
    }
    html += `</tbody></table></div>`;
  }
  html += `</div>`;

  const st = await api("GET", "/api/status");
  const devState = (id) =>
    st.disabled && st.disabled[id]
      ? `<span class="pill warn" title="${esc(st.disabled[id])}">disabled: overlapping folder</span>`
      : st.deferred && st.deferred[id]
      ? `<span class="pill warn">pushes waiting</span> <span class="muted">${esc(st.deferred[id])}</span>`
      : `<span class="pill ok">ok</span>`;
  html += `<div class="panel"><h3>Devices</h3><table><thead><tr><th>ID</th><th>Name</th><th>Syncthing folders</th><th>Root</th><th>Status</th><th></th></tr></thead><tbody>`;
  for (const d of devices)
    html += `<tr><td class="mono">${esc(d.id)}</td><td>${esc(d.display_name)}</td><td class="mono">${(d.folders || []).map((f) => `${esc(f.sub_path || "(whole device)")} → ${esc(f.syncthing_folder_id)}`).join("<br>") || '<span class="muted">none</span>'}</td><td class="mono">${esc(d.root_path)}</td><td>${devState(d.id)}</td>
      <td><button class="small" data-rescan="${esc(d.id)}">Rescan</button></td></tr>`;
  html += `</tbody></table>
    <form class="inline" id="fdev" style="margin-top:12px">
      <label>ID<input name="id" required pattern="[a-z0-9_\\-]+" placeholder="miyoo_mini_plus"></label>
      <label>Display name<input name="display_name" placeholder="Miyoo Mini Plus"></label>
      <label>Syncthing folders<input name="folders" size="38" placeholder="abcd-1234  or  saves=abcd-1234, states=efgh-5678"></label>
      <label>Root path<input name="root_path" placeholder="(defaults to DEVICES_DIR/&lt;id&gt;)"></label>
      <button class="primary">Add / update device</button></form></div>`;

  html += `<div class="panel"><h3>Adapters</h3><div class="scroll"><table><thead><tr><th>Device</th><th>System</th><th>Core</th><th>Battery template</th><th>State template</th><th>Ext</th><th>Companions</th><th>Converter</th><th></th></tr></thead><tbody>`;
  for (const a of adapters)
    html += `<tr><td>${esc(a.device_id)}</td><td>${esc(a.system_id)}</td><td>${esc(a.core_name)}${a.core_version ? " " + esc(a.core_version) : ""}</td>
      <td class="mono">${esc(a.battery_template)}</td><td class="mono">${esc(a.state_template)}</td><td>${esc(a.battery_ext)}</td><td class="mono">${esc(a.companions)}</td><td>${esc(a.converter_id)}</td>
      <td><button class="small danger" data-deladapter="${a.id}">Delete</button></td></tr>`;
  html += `</tbody></table></div>
    <form class="inline" id="fadapter" style="margin-top:12px">
      <label>Device<select name="device_id" required>${devOpts}</select></label>
      <label>System(s) <span class="muted">ctrl-click for a shared core folder</span><select name="system_id" multiple size="4" required>${sysOpts}</select></label>
      <label>Core name<input name="core_name" required placeholder="gpsp"></label>
      <label>Preset<select name="preset"><option value="">custom…</option>${presets.map((p) => `<option value="${esc(p.Name)}" title="${esc(p.Description)}">${esc(p.Name)}</option>`).join("")}</select></label>
      <label>Core dir (preset)<input name="core_dir" placeholder="gpSP"></label>
      <label>Battery ext<input name="battery_ext" value=".srm" size="6"></label>
      <label>Battery template<input name="battery_template" placeholder="saves/{stem}{ext}" size="30"></label>
      <label>State template<input name="state_template" placeholder="states/{stem}.state{slot}" size="30"></label>
      <label>Thumb template<input name="state_thumb_template" placeholder="states/{stem}.state{slot}.png" size="30"></label>
      <label>Companion files<input name="companions" size="40" placeholder="rtc=saves/{coredir}/{stem}.rtc; mcr1=…/{stem}.1.mcr"></label>
      <label>Core version<input name="core_version" size="8"></label>
      <button class="primary">Add / update adapter</button></form>
    <p class="muted">Placeholders: <code>{stem}</code> <code>{ext}</code> <code>{slot}</code> (RetroArch style: "", 1…9, .auto) <code>{slotn}</code> <code>{core}</code>. Paths are relative to the device folder.</p></div>`;

  html += `<div class="panel"><h3>Games (${games.length})</h3><div class="scroll"><table><thead><tr><th>ID</th><th>Canonical stem</th><th>Aliases</th><th>Add alias</th></tr></thead><tbody>`;
  for (const g of games)
    html += `<tr><td class="mono"><a href="#timeline/${encodeURIComponent(g.id)}">${esc(g.id)}</a></td><td>${esc(g.canonical_stem)}</td><td>${(g.aliases || []).map(esc).join("<br>")}</td>
      <td><form class="inline" data-alias="${esc(g.id)}"><input name="alias_stem" placeholder="Filename stem on a device" size="28"><button class="small">Add</button></form></td></tr>`;
  html += `</tbody></table></div>
    <form class="inline" id="fgame" style="margin-top:12px">
      <label>System<select name="system_id">${sysOpts}</select></label>
      <label>Canonical stem<input name="canonical_stem" required placeholder="Pokemon Unbound"></label>
      <label>Cover path (in COVERS_DIR)<input name="cover_path" placeholder="gba/Pokemon Unbound.png"></label>
      <button class="primary">Add game</button></form></div>`;
  el.innerHTML = html;

  const showDiscovery = (r) => {
    let h = "";
    for (const d of r.devices) {
      h += `<h3>${esc(d.device)} <span class="muted">${esc(d.layout)} · ${esc(d.systems.join(", "))}</span></h3><table><tr><th>Folder</th><th>Systems</th><th>Ext</th><th>Files</th></tr>`;
      for (const f of d.folders) h += `<tr><td class="mono">${esc(f.path)}</td><td>${esc(f.systems.join(", "))}</td><td>${esc(f.battery_ext)}</td><td>${f.files}</td></tr>`;
      for (const u of d.unknown_folders || []) h += `<tr><td class="mono">${esc(u)}</td><td class="muted" colspan="3">not recognised</td></tr>`;
      h += `</table>`;
    }
    h += `<h3>Games (${r.games.length})</h3><table><tr><th>System</th><th>Game</th><th>Also named</th></tr>`;
    for (const g of r.games) h += `<tr><td>${esc(g.system)}</td><td>${esc(g.canonical_stem)}${g.existing_game_id ? ' <span class="muted">(existing)</span>' : ""}</td><td>${esc((g.aliases || []).join(" | "))}</td></tr>`;
    h += `</table>`;
    if (r.needs_system.length) {
      h += `<h3>Needs a system (${r.needs_system.length})</h3><p class="muted">These live in a folder shared by several systems. After applying, classify them under Unmatched files.</p><ul>`;
      for (const n of r.needs_system) h += `<li>${esc(n.stem)} <span class="muted">(${esc(n.candidate_systems.join(" or "))})</span></li>`;
      h += `</ul>`;
    }
    $("#disc-out").innerHTML = h;
  };
  $("#disc-preview").addEventListener("click", () => guarded(async () => showDiscovery(await api("POST", "/api/discover", { apply: false }))));
  $("#disc-apply").addEventListener("click", () =>
    guarded(async () => {
      const r = await api("POST", "/api/discover", { apply: true, subscribe: $("#disc-sub").checked });
      showDiscovery(r);
      toast("Layouts registered");
    })
  );

  const formObj = (f) => Object.fromEntries([...new FormData(f).entries()].filter(([, v]) => v !== ""));
  $("#fdev").addEventListener("submit", (e) => {
    e.preventDefault();
    guarded(async () => {
      const body = formObj(e.target);
      if (body.folders !== undefined) {
        body.folders = body.folders
          .split(/[,\n]+/)
          .map((s) => s.trim())
          .filter(Boolean)
          .map((s) => {
            const i = s.indexOf("=");
            return i < 0 ? { syncthing_folder_id: s, sub_path: "" } : { sub_path: s.slice(0, i).trim(), syncthing_folder_id: s.slice(i + 1).trim() };
          });
      }
      await api("POST", "/api/devices", body);
      toast("Device saved");
      route();
    });
  });
  $("#fadapter").addEventListener("submit", (e) => {
    e.preventDefault();
    guarded(async () => {
      const body = formObj(e.target);
      body.system_id = new FormData(e.target).getAll("system_id").join(",");
      await api("POST", "/api/adapters", body);
      toast("Adapter saved");
      route();
    });
  });
  $("#fgame").addEventListener("submit", (e) => {
    e.preventDefault();
    guarded(async () => {
      await api("POST", "/api/games", formObj(e.target));
      toast("Game added");
      route();
    });
  });
  el.querySelectorAll("form[data-alias]").forEach((f) =>
    f.addEventListener("submit", (e) => {
      e.preventDefault();
      guarded(async () => {
        await api("POST", "/api/aliases", { game_id: f.dataset.alias, ...formObj(f) });
        toast("Alias added");
        route();
      });
    })
  );
  el.querySelectorAll("[data-newgame]").forEach((b) =>
    b.addEventListener("click", () =>
      guarded(async () => {
        const [system_id, canonical_stem] = b.dataset.newgame.split("|");
        await api("POST", "/api/games", { system_id, canonical_stem });
        toast("Game created; rescanning");
        setTimeout(route, 500);
      })
    )
  );
  el.querySelectorAll("[data-aliasfor]").forEach((s) =>
    s.addEventListener("change", () =>
      guarded(async () => {
        if (!s.value) return;
        const [, alias_stem] = s.dataset.aliasfor.split("|");
        if (alias_stem.startsWith("crc:")) {
          // A folder named by ROM checksum (e.g. Pokedaisy states): record the CRC on the game.
          await api("POST", "/api/games/crc", { game_id: s.value, rom_crc32: alias_stem });
        } else {
          await api("POST", "/api/aliases", { alias_stem, game_id: s.value }); // system taken from the chosen game
        }
        toast("Alias added; rescanning");
        setTimeout(route, 500);
      })
    )
  );
  el.querySelectorAll("[data-rescan]").forEach((b) =>
    b.addEventListener("click", () =>
      guarded(async () => {
        const r = await api("POST", "/api/rescan", { device_id: b.dataset.rescan, force: true });
        toast(`Queued ${r.queued} file(s)`);
      })
    )
  );
  el.querySelectorAll("[data-deladapter]").forEach((b) =>
    b.addEventListener("click", () =>
      guarded(async () => {
        if (!confirm("Delete this adapter? Files on the device are not touched.")) return;
        await api("DELETE", `/api/adapters/${b.dataset.deladapter}`);
        route();
      })
    )
  );
}

// ---------------- router ----------------

const views = { matrix: viewMatrix, conflicts: viewConflicts, timeline: viewTimeline, setup: viewSetup };

async function route() {
  const hash = location.hash.replace(/^#/, "") || "matrix";
  const [pathPart, query = ""] = hash.split("?");
  const [name, ...rest] = pathPart.split("/");
  const view = views[name] || viewMatrix;
  document.querySelectorAll("nav a").forEach((a) => a.classList.toggle("active", a.dataset.view === (views[name] ? name : "matrix")));
  const el = $("#view");
  try {
    await view(el, new URLSearchParams(query), rest.length ? decodeURIComponent(rest.join("/")) : "");
  } catch (e) {
    el.innerHTML = `<div class="panel empty">Failed to load: ${esc(e.message)}</div>`;
  }
}

window.addEventListener("hashchange", route);
route();
refreshStatus();
setInterval(refreshStatus, 15000);
