/* ---------------- Purge des données des agents IA (refondue en 1.25.4) ----------------
 * Page Agent IA : volumes réels, purge immédiate avec rapport chiffré, purge automatique planifiée.
 * Une nuit manquée (poste éteint) allume une pastille sur « Agent IA » ; la page pose alors la question.
 * Toute la logique est dans le noyau : ici, l'affichage et les réponses de l'utilisateur.
 */
const PURGE_FREQ = [["never", "Jamais"], ["halfhour", "Toutes les 30 min"], ["daily", "Chaque nuit"], ["weekly", "Chaque dimanche"], ["monthly", "Le 1er du mois"]];
const PURGE_TRIGGER = { manual: "purge manuelle", auto: "purge automatique", missed: "purge automatique rattrapée" };
const PURGE_STATUS = { ok: ["ok", "Succès"], partial: ["warn", "Partiel"], failed: ["ko", "Échec"] };
let _purgeRun = null; // purge suivie à l'écran : { bytes, files, done } ; null = aucune

function fmtAgentSize(b) {
  b = b || 0;
  const n = (v, d) => v.toLocaleString("fr-CH", { minimumFractionDigits: d, maximumFractionDigits: d });
  if (b >= 1073741824) return n(b / 1073741824, 1) + " Go";
  if (b >= 1048576) return n(b / 1048576, b >= 10485760 ? 0 : 1) + " Mo";
  if (b >= 1024) return Math.round(b / 1024) + " Ko";
  return b + " o";
}
function fmtCount(n, one, many) { return `${(n || 0).toLocaleString("fr-CH")} ${n > 1 ? many : one}`; }
function fmtFiles(n) { return fmtCount(n, "fichier", "fichiers"); }
function fmtPurgeDate(u, withTime) {
  const d = new Date(u * 1000), p = (n) => String(n).padStart(2, "0");
  return `${p(d.getDate())}.${p(d.getMonth() + 1)}.${d.getFullYear()}` + (withTime ? ` à ${p(d.getHours())}:${p(d.getMinutes())}` : "");
}

/* --- État de la planification : pastille de menu et alerte --- */

async function refreshPurgeStatus() {
  try { state.purge = await App().AgentPurgeStatus(); } catch (_) { return; }
  paintPurgeDot();
  paintPurgeAlert();
}

// purgeStateChanged : le noyau signale une purge automatique faite, ou manquée.
async function purgeStateChanged() {
  await refreshPurgeStatus();
  if (el("agent-purge-list") && !_purgeRun) renderAgentPurge();
}

// purgeMissed : agents dont la nuit de purge a été manquée.
function purgeMissed() { return ((state.purge && state.purge.agents) || []).filter((a) => a.missed_unix); }

function paintPurgeDot() {
  const nav = document.querySelector('.nav-item[data-view="ia"]'); if (!nav) return;
  const on = purgeMissed().length > 0;
  let dot = el("nav-purge-dot");
  if (!on) { if (dot) dot.remove(); return; }
  if (dot) return;
  dot = document.createElement("span");
  dot.id = "nav-purge-dot"; dot.className = "nav-purge-dot"; dot.textContent = "!";
  dot.title = "Purge automatique non réalisée";
  dot.setAttribute("aria-label", "Purge automatique non réalisée");
  nav.insertBefore(dot, el("ia-hello-pastille"));
}

// paintPurgeAlert : la question, en tête de la page Agent IA.
async function paintPurgeAlert() {
  const box = el("ia-purge-alert"); if (!box) return;
  const late = purgeMissed();
  if (!late.length) { box.innerHTML = ""; return; }
  const same = late.every((a) => a.missed_unix === late[0].missed_unix);
  const who = late.map((a) => esc(a.name) + (same ? "" : ` (${esc(fmtPurgeDate(a.missed_unix))})`)).join(", ");
  box.innerHTML = `<div class="callout warn purge-alert" role="alert">
    <span class="purge-alert-ic">${ico("warning", 18)}</span>
    <div class="purge-alert-txt"><b>Purge automatique${same ? ` du ${esc(fmtPurgeDate(late[0].missed_unix))}` : ""} non réalisée : ${who}</b>
      <span>Le poste était éteint ou en veille. Souhaitez-vous la réaliser maintenant ?</span></div>
    <div class="purge-alert-acts"><button type="button" class="btn btn-primary btn-sm" id="purge-yes">Oui, purger</button>
      <button type="button" class="btn btn-ghost btn-sm" id="purge-no">Non, attendre la prochaine</button></div></div>`;
  el("purge-yes").onclick = () => purgeRun("Purge automatique rattrapée", () => App().AnswerMissedPurge(true));
  el("purge-no").onclick = async () => {
    try { await App().AnswerMissedPurge(false); } catch (e) { toast(cleanErr(e), "err"); }
    await refreshPurgeStatus();
    const next = Math.min(...late.map((a) => (state.purge.agents.find((x) => x.key === a.key) || {}).next_unix || Infinity));
    toast(Number.isFinite(next) ? `Prochaine purge : ${fmtPurgeDate(next, true)}` : "Purge abandonnée", "ok");
  };
}

/* --- Liste des agents et réglage --- */

async function renderAgentPurge() {
  const box = el("agent-purge-list"); if (!box) return;
  let agents = [];
  try {
    await refreshPurgeStatus();
    agents = (await App().Agents()) || [];
  } catch (e) { box.innerHTML = `<div class="callout warn">${esc(cleanErr(e))}</div>`; return; }
  const st = state.purge || { agents: [] };
  const here = agents.filter((a) => a.present), absent = agents.filter((a) => !a.present);
  if (!here.length) { box.innerHTML = `<p class="sub">Aucun agent IA géré n'est présent sur ce poste.</p>`; return; }
  const total = here.reduce((s, a) => s + a.purge_bytes, 0);
  const plan = (key) => (state.purge.agents || []).find((x) => x.key === key) || {};
  const row = (a) => {
    const kept = [`${fmtAgentSize(a.kept_bytes)} gardés (login, réglages, contenus non reconnus)`];
    if (a.sessions) kept.push(`${fmtCount(a.sessions, "session ouverte épargnée", "sessions ouvertes épargnées")} (${fmtAgentSize(a.session_bytes)})`);
    else if (a.session_bytes) kept.push(`${fmtAgentSize(a.session_bytes)} récents épargnés`);
    return `<div class="agp-row">
      <div class="agp-main"><div class="agp-name">${ico("robot", 14)} ${esc(a.name)}</div>
        <div class="agp-meta"><span class="agp-size">${a.purge_files ? fmtAgentSize(a.purge_bytes) + " à libérer" : "rien à libérer"}</span>${a.purge_files ? " · " + fmtFiles(a.purge_files) : ""} · ${kept.join(" · ")}</div>
        <div class="agp-meta">${a.last_purge_unix ? "dernière purge : " + esc(fmtPurgeDate(a.last_purge_unix, true)) : "jamais purgé"}</div>
        <div class="agp-dir" title="${esc((a.dirs || []).join("\n"))}">${esc((a.dirs || []).join(" · "))}</div></div>
      <div class="agp-acts">
        <div class="agp-auto"><label for="agf-${esc(a.key)}">Purge automatique</label>
          <select class="inp" id="agf-${esc(a.key)}" data-agfreq="${esc(a.key)}">${purgeFreqOptions(plan(a.key).override, st)}</select>
          <span class="agp-next" data-agnext="${esc(a.key)}">${purgeNextText(plan(a.key))}</span></div>
        <button class="btn btn-ghost btn-sm btn-danger" data-agpurge="${esc(a.key)}"${a.purge_files ? "" : " disabled"}>Purger…</button></div></div>`;
  };
  const rep = st.report;
  box.innerHTML = `<div class="purge-sched">
      <span class="purge-sched-ic">${ico("clock", 16)}</span>
      <label class="purge-sched-l" for="purge-freq">Réglage global</label>
      <select id="purge-freq" class="inp" data-agfreq="">${purgeFreqOptions(st.freq, null)}</select>
      <span class="purge-sched-next">Nuit, dimanche, 1er du mois : à ${st.hour} h.</span></div>
    ${here.map(row).join("")}
    <div class="purge-foot">
      <span class="purge-last">${rep ? `Dernier rapport : ${esc(fmtPurgeDate(rep.when_unix, true))}, <b>${fmtAgentSize(rep.freed)}</b> et ${fmtFiles(rep.files)} supprimés. <button type="button" class="lnk" id="purge-report">Voir</button>` : ""}<button type="button" class="lnk" id="purge-journal">Historique</button></span>
      ${here.length > 1 ? `<button type="button" class="btn btn-sm btn-danger" id="purge-all"${here.some((a) => a.purge_files) ? "" : " disabled"}>Tout purger (${fmtAgentSize(total)})…</button>` : ""}</div>
    ${absent.length ? `<p class="purge-absent">Non détectés sur ce poste : ${esc(absent.map((a) => a.name).join(", "))}.</p>` : ""}`;
  box.querySelectorAll("[data-agpurge]").forEach((b) => { b.onclick = () => purgeConfirm(here.filter((a) => a.key === b.dataset.agpurge)); });
  if (el("purge-all")) el("purge-all").onclick = () => purgeConfirm(here.filter((a) => a.purge_files));
  el("purge-journal").onclick = () => { state.settabTarget = "journal"; navTo("settings"); };
  if (el("purge-report")) el("purge-report").onclick = () => purgeReportModal(rep);
  box.querySelectorAll("[data-agfreq]").forEach((sel) => {
    sel.onchange = async () => {
      try { await App().SetAgentPurgeSchedule(sel.dataset.agfreq, sel.value); }
      catch (e) { toast(cleanErr(e), "err"); renderAgentPurge(); return; }
      await refreshPurgeStatus();
      // Le global change aussi ce que « comme le réglage global » veut dire : tout est repeint sur place.
      box.querySelectorAll("[data-agfreq]").forEach((x) => {
        const p = plan(x.dataset.agfreq);
        if (x.dataset.agfreq) x.innerHTML = purgeFreqOptions(p.override, state.purge);
      });
      box.querySelectorAll("[data-agnext]").forEach((n) => { n.textContent = purgeNextText(plan(n.dataset.agnext)); });
      toast("Purge automatique enregistrée", "ok");
    };
  });
}

// purgeFreqOptions : choix d'un rythme. Avec global, propose d'abord de suivre le réglage global.
function purgeFreqOptions(value, global) {
  const label = (k) => (PURGE_FREQ.find((f) => f[0] === k) || ["", "Jamais"])[1];
  const follow = global ? `<option value=""${value ? "" : " selected"}>Global : ${label(global.freq).toLowerCase()}</option>` : "";
  return follow + PURGE_FREQ.map(([k, l]) => `<option value="${k}"${k === value ? " selected" : ""}>${l}</option>`).join("");
}

function purgeNextText(p) { return p.next_unix ? `prochaine : ${fmtPurgeDate(p.next_unix, true)}` : "pas de purge automatique"; }

/* --- Purge : confirmation, suivi, rapport --- */

function purgeConfirm(list) {
  if (!list.length) return;
  const bytes = list.reduce((s, a) => s + a.purge_bytes, 0), files = list.reduce((s, a) => s + a.purge_files, 0);
  const sessions = list.reduce((s, a) => s + a.sessions, 0);
  openModal(list.length === 1 ? `Purger « ${list[0].name} » ?` : `Purger ${list.length} agents ?`, `<div class="field">
    <div class="callout warn"><b>${fmtAgentSize(bytes)}, ${fmtFiles(files)} : suppression définitive.</b> ${list.length === 1 ? esc(list[0].note) : "Gardés : logins, réglages, contenus que vous avez écrits et tout ce que SituLab ne reconnaît pas."}
      ${sessions ? `<br>${fmtCount(sessions, "session ouverte est épargnée", "sessions ouvertes sont épargnées")}.` : ""}</div>
    ${list.map((a) => `<div class="agp-tree-h">${esc(a.name)}</div><div class="agp-tree" data-tree="${esc(a.key)}"><div class="skeleton"></div></div>`).join("")}</div>`,
  async () => {
    await purgeRun(list.length === 1 ? `Purge de « ${list[0].name} »` : "Purge des agents IA", () => App().PurgeAgents(list.map((a) => a.key)));
  });
  el("modal-ok").textContent = "Purger maintenant"; el("modal-ok").classList.add("danger-btn");
  list.forEach(async (a) => {
    let ents = [];
    try { ents = (await App().AgentPurgePreview(a.key)) || []; } catch (_) {}
    const box = document.querySelector(`[data-tree="${a.key}"]`); if (!box) return;
    const node = (e, cls, size, tag) => `<div class="agp-tnode ${cls}"><span class="agp-tic">${ico(e.is_dir ? "folder" : "file", 14)}</span>
      <span class="agp-tname" title="${esc(e.zone + "/" + e.name)}">${esc(e.zone)}/${esc(e.name)}</span>
      <span class="agp-tsize">${size}</span><span class="agp-ttag">${tag}</span></div>`;
    const wipe = ents.filter((e) => e.wipe_files), kept = ents.filter((e) => e.kept_bytes), live = ents.filter((e) => e.session_bytes);
    const group = (cls, title, rows) => (rows.length ? `<div class="agp-tgroup ${cls}">${title}</div>${rows.join("")}` : "");
    box.innerHTML = group("wipe", "Sera effacé", wipe.map((e) => node(e, "wipe", `${fmtAgentSize(e.wipe_bytes)} · ${fmtFiles(e.wipe_files)}`, "effacé")))
      + group("keep", "Épargné : en cours ou récent", live.map((e) => node(e, "keep", fmtAgentSize(e.session_bytes), "en cours")))
      + group("keep", "Gardé : login, réglages et contenus non reconnus", kept.map((e) => node(e, "keep", fmtAgentSize(e.kept_bytes), "gardé")))
      || `<p class="sub">Rien à effacer.</p>`;
  });
}

// purgeRun : ouvre le suivi, lance la purge, puis remplace le suivi par le rapport et remet les volumes à jour.
async function purgeRun(title, launch) {
  if (_purgeRun) { toast("Une purge est déjà en cours.", "warn"); return; }
  const run = { bytes: 0, files: 0, last: null };
  _purgeRun = run;
  openModal(title, `<div class="agr" id="purge-live"><div class="agr-head"><span class="agr-scan" aria-hidden="true"></span>
      <div class="agr-head-txt"><div class="agr-title" id="agr-who">Inventaire en cours…</div><div class="agr-sub" id="agr-entry">Vous pouvez replier SituLab, la purge continue.</div></div></div>
    <div class="agr-overall"><div class="agr-bar"><div class="agr-bar-fill" id="agr-ofill"></div></div>
      <div class="agr-meta"><span id="agr-count">0 fichier</span><span id="agr-freed">0 o libérés</span></div></div></div>`, null);
  el("modal-ok").classList.add("hidden"); el("modal-cancel").classList.add("hidden");
  let rep = null, err = null;
  try { rep = await launch(); } catch (e) { err = e; }
  _purgeRun = null;
  const watching = !!el("purge-live") && !el("modal").classList.contains("hidden");
  if (err) { if (watching) closeModal(); toast(cleanErr(err), "err"); }
  else if (watching) purgeReportModal(rep);
  else toast(`Purge terminée : ${fmtAgentSize(rep.freed)}, ${fmtFiles(rep.files)} supprimés`, "ok");
  if (el("agent-purge-list")) await renderAgentPurge(); else await refreshPurgeStatus();
}

function purgeOnProgress(ev) {
  const run = _purgeRun; if (!run || !el("purge-live")) return;
  const files = run.files + ev.files, bytes = run.bytes + ev.freed;
  el("agr-who").textContent = ev.phase === "scan" ? `${ev.name} : inventaire…` : ev.name;
  if (ev.entry) el("agr-entry").textContent = ev.entry;
  if (ev.total_files) el("agr-ofill").style.width = Math.min(100, Math.round((100 * ev.files) / ev.total_files)) + "%";
  el("agr-count").textContent = fmtFiles(files);
  el("agr-freed").textContent = `${fmtAgentSize(bytes)} libérés`;
  if (ev.phase === "done") { run.files = files; run.bytes = bytes; }
}

function purgeStatusHTML(rep) {
  const st = PURGE_STATUS[rep.status];
  return st ? `<b class="agr-rep ${st[0]}">${st[1]}</b> · ` : "";
}

function purgeReportModal(rep) {
  const agents = rep.agents || [];
  const secs = Math.max(1, Math.round((rep.duration_ms || 0) / 1000));
  const block = (r) => {
    const lines = [`<span class="agr-rep ok">${ico("check", 13)} ${fmtFiles(r.files)} · ${fmtAgentSize(r.freed)} libérés</span>`];
    if (r.sessions) lines.push(`<span class="agr-rep">${fmtCount(r.sessions, "session ouverte épargnée", "sessions ouvertes épargnées")} : ${fmtFiles(r.session_files)}, ${fmtAgentSize(r.session_bytes)}</span>`);
    else if (r.session_files) lines.push(`<span class="agr-rep">Données récentes épargnées : ${fmtFiles(r.session_files)}, ${fmtAgentSize(r.session_bytes)}</span>`);
    if (r.kept_bytes) lines.push(`<span class="agr-rep">Login, réglages et contenus non reconnus gardés : ${fmtAgentSize(r.kept_bytes)}</span>`);
    if (r.locked_files) lines.push(`<span class="agr-rep warn" title="${esc((r.locked || []).join("\n"))}">${ico("warning", 13)} ${fmtFiles(r.locked_files)} (${fmtAgentSize(r.locked_bytes)}) encore ouverts par un programme : fermez l'agent, puis relancez.</span>`);
    return `<div class="purge-rep"><div class="agr-ahead">${ico("robot", 13)} ${esc(r.name)}</div>${lines.join("")}</div>`;
  };
  openModal("Rapport de purge", `<div class="agr">
    <div class="purge-sum"><div><b>${fmtAgentSize(rep.freed)}</b><span>libérés</span></div><div><b>${(rep.files || 0).toLocaleString("fr-CH")}</b><span>${rep.files > 1 ? "fichiers supprimés" : "fichier supprimé"}</span></div></div>
    <div class="agr-sub">${purgeStatusHTML(rep)}${esc(fmtPurgeDate(rep.when_unix, true))} · ${PURGE_TRIGGER[rep.trigger] || "purge"} · ${secs} s</div>
    ${rep.stopped ? `<div class="callout warn">Interrompue par la fermeture de SituLab : le reste partira à la prochaine purge.</div>` : ""}
    ${agents.map(block).join("") || `<p class="sub">Aucun agent présent.</p>`}</div>`, null);
  el("modal-ok").classList.add("hidden"); el("modal-cancel").textContent = "Fermer";
}
