// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA
//
// Dépôts SFTP (v1.22) : publier des fichiers (maquettes HTML autonomes, un dossier avec assets, ou
// l'arbre d'un dépôt git) sur un serveur SFTP, pour les rendre disponibles en ligne — sans exiger de
// dépôt git. Deux surfaces dans la fenêtre :
//   • RÉGLAGES ▸ « Connexions SFTP » : gérer les connexions (liste + modales), comme git et cloud.
//   • Vue « Dépôt SFTP » : une connexion par onglet, l'arborescence distante parcourue dans
//     l'explorateur unique (mountExplorer, comme les fichiers git/CORPUS), et le dépôt sous PIN.
// Parcourir = lecture ; déposer = écriture → PIN (publication en ligne).

const sftpUI = { conn: "" };

// sftpFmtDate : « 2026-12-02 08:26 » depuis un time.Time JSON (RFC3339), ou vide si zéro/absent.
function sftpFmtDate(t) {
  if (!t) return "";
  const d = new Date(t);
  if (isNaN(d.getTime()) || d.getUTCFullYear() < 2) return "";
  const p = (n) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}`;
}

function sftpFmtSize(n) {
  if (n == null) return "";
  if (n < 1024) return n + " o";
  if (n < 1024 * 1024) return (n / 1024).toFixed(1) + " Ko";
  return (n / (1024 * 1024)).toFixed(1) + " Mo";
}

/* ======================= Vue « Dépôt SFTP » : parcourir + déposer ======================= */

async function renderSFTP() {
  const view = el("view");
  view.innerHTML = pageHero("sftp", ico("upload", 26), "Dépôt SFTP",
      "Publiez des fichiers sur un serveur (une maquette HTML autonome, un dossier avec assets, ou l'arbre d'un dépôt git) et rendez-les disponibles en ligne. SFTP seul — jamais de FTP en clair. Les dates affichées sont celles du serveur ; le dépôt se valide par votre PIN.",
      `<button class="btn btn-ghost btn-sm" id="sftp-manage">${ico("gear", 14)} Gérer les connexions</button>`) +
    `<div id="sftp-body"><div class="skeleton"></div></div>`;
  el("sftp-manage").onclick = () => { state.settabTarget = "sftp"; navTo("settings"); };
  await sftpRenderBody();
}

async function sftpRenderBody() {
  let conns = [];
  try { conns = (await App().SFTPConns()) || []; } catch (e) {
    if (isLocked(e)) return handleLock();
    el("sftp-body").innerHTML = blankslate("⚠", "Dépôts SFTP indisponibles", cleanErr(e));
    return;
  }
  const body = el("sftp-body");
  if (!conns.length) {
    body.innerHTML = blankslate(ico("server", 30), "Aucun dépôt SFTP",
      "Ajoutez une connexion dans Réglages ▸ Connexions SFTP pour publier vos maquettes. SituLab mémorise l'empreinte de la clé d'hôte à la première connexion.") +
      `<div class="cc-center"><button class="btn btn-primary" id="sftp-go-set">${ico("gear", 14)} Ouvrir les connexions SFTP</button></div>`;
    el("sftp-go-set").onclick = () => { state.settabTarget = "sftp"; navTo("settings"); };
    return;
  }
  // Onglet actif : la connexion mémorisée si elle existe encore, sinon le défaut (ou la première).
  if (!conns.some((c) => c.name === sftpUI.conn)) sftpUI.conn = (conns.find((c) => c.default) || conns[0]).name;
  const c = conns.find((x) => x.name === sftpUI.conn);
  const tabs = conns.map((x) =>
    `<button data-conn="${esc(x.name)}" class="${x.name === sftpUI.conn ? "on" : ""}">${esc(x.name)}${x.default ? " ★" : ""}</button>`).join("");
  body.innerHTML = `
    <div class="seg sftp-tabs" role="group" aria-label="Connexions SFTP">${tabs}</div>
    <div class="card">
      <div class="sftp-browse-head">
        <div class="conn-left" style="gap:10px">${connLogo("sftp")}
          <div class="conn-main"><div class="conn-id"><b>${esc(c.name)}</b></div>
            <div class="conn-meta">${esc(c.user)}@${esc(c.host)}:${c.port || 22} · racine <code>${esc(c.root_dir || "/")}</code></div></div></div>
        <div style="display:flex;gap:8px;align-items:center">
          <button class="btn btn-primary btn-sm" id="sftp-dep">${ico("upload", 14)} Déposer ici</button>
        </div>
      </div>
      <div id="sftp-map" class="sftp-map"></div>
      <div id="sftp-xp" class="sftp-xp"></div>
    </div>`;
  body.querySelectorAll("[data-conn]").forEach((b) => b.onclick = () => { sftpUI.conn = b.dataset.conn; sftpRenderBody(); });
  sftpMountBrowser(c);
}

// sftpMountBrowser : branche l'explorateur unique sur l'arborescence distante d'une connexion. Les
// chemins de l'explorateur sont RELATIFS à la racine de la connexion (le cœur ré-emprisonne dessous) :
// on convertit donc chaque chemin ABSOLU renvoyé par le serveur en chemin relatif avant l'explorateur.
function sftpMountBrowser(c) {
  const host = el("sftp-xp"); if (!host) return;
  const root = c.root_dir || "/";
  const toRel = (abs) => {
    let r = abs || "";
    if (root !== "/" && r.indexOf(root) === 0) r = r.slice(root.length);
    return r.replace(/^\/+/, "");
  };
  let cur = "";
  const xp = mountExplorer(host, {
    root: root,
    startPath: "",
    emptyText: "Dossier vide côté serveur.",
    onNav: (p) => { cur = p || ""; },
    load: async (p) => {
      const es = (await App().SFTPList(c.name, p || "")) || [];
      return es.map((e) => {
        const dd = new Date(e.mod_time);
        const date = (e.mod_time && !isNaN(dd.getTime()) && dd.getUTCFullYear() > 1) ? e.mod_time : "";
        return { name: e.name, path: toRel(e.path), type: e.is_dir ? "dir" : "file", size: e.is_dir ? 0 : e.size, date };
      });
    },
  });
  const dep = el("sftp-dep");
  if (dep) dep.onclick = () => sftpDepositModal(c, cur, () => xp.refresh());
  // Mapping « dossiers ↔ dépôts git » (lu depuis le serveur) : affiché par dossier, mise à jour par dossier.
  sftpRenderMapPanel(c, () => xp.refresh());
}

/* ======================= Déposer (modale : source → prévisualisation → PIN) ======================= */

// sftpDepositModal : fenêtre de dépôt pour une connexion. remoteRel = dossier de destination (relatif à
// la racine, prérempli depuis l'endroit parcouru). onDone : rafraîchit l'arborescence après dépôt.
function sftpDepositModal(c, remoteRel, onDone) {
  const root = c.root_dir || "/";
  let kind = "files", folder = "";
  openModal(`Déposer vers « ${esc(c.name)} »`, `<div class="field cc-connform">
    <label>Dossier distant de destination</label>
    <input id="sd-remote" class="inp" value="${esc(remoteRel || "")}" placeholder="(racine)" autocomplete="off" />
    <p class="sub">Sous la racine <code>${esc(root)}</code>. Laissez vide pour déposer à la racine.</p>
    <label>Source à publier</label>
    <div class="seg sm" id="sd-src" role="group" aria-label="Source">
      <button type="button" data-v="files" class="on">Fichiers (dossier local)</button>
      <button type="button" data-v="git">Dépôt git</button>
    </div>
    <div id="sd-files-wrap" style="margin-top:8px">
      <div style="display:flex;gap:8px;align-items:center"><button type="button" class="btn btn-ghost btn-sm" id="sd-pick">${ico("folder", 13)} Choisir un dossier…</button><span class="muted" id="sd-folder">(aucun dossier)</span></div>
    </div>
    <div id="sd-git-wrap" style="display:none;margin-top:8px">
      <label>Dépôt git (chemin local déjà cloné, ou URL publique)</label>
      <input id="sd-gitpath" class="inp" placeholder="C:\\tmp\\ma-maquette   ou   https://github.com/…" autocomplete="off" />
      <label style="margin-top:8px">Référence (branche / tag / commit)</label>
      <input id="sd-ref" class="inp" placeholder="HEAD" autocomplete="off" />
      <p class="sub">Un dépôt privé déjà connecté à SituLab : pointez son clone LOCAL (aucun jeton exposé). Seuls les fichiers suivis sont déposés, jamais <code>.git</code>.</p>
    </div>
    <label style="margin-top:8px">Si le fichier existe déjà sur le serveur</label>
    <select id="sd-onexist" class="select">
      <option value="newer">Déposer si la source est plus récente (recommandé)</option>
      <option value="overwrite">Écraser systématiquement</option>
      <option value="skip">Ne jamais écraser</option>
    </select>
    <div style="margin-top:10px"><button type="button" class="btn btn-ghost btn-sm" id="sd-plan">${ico("eye", 14)} Prévisualiser (sans rien écrire)</button></div>
    <div id="sd-report" class="sftp-report"></div>
    <div class="inline-error hidden" id="sd-err"></div>
  </div>`, async () => {
    const g = gather(), er = el("sd-err");
    if (!g.path) { er.textContent = "Choisissez une source (un dossier local, ou un dépôt git)."; er.classList.remove("hidden"); return; }
    closeModal();
    pinConfirm(`Déposer vers ${c.name} : ${g.remote || "(racine)"}`, async (pin) => {
      const rep = await App().SFTPDeposit(c.name, g.remote, g.kind, g.path, g.ref, g.onExist, pin);
      toast(`Dépôt terminé : ${rep.created} créé(s), ${rep.overwritten} écrasé(s), ${rep.skipped} ignoré(s)`, "ok");
      if (onDone) onDone();
    });
  });
  el("modal-ok").textContent = "Déposer (PIN)";

  function gather() {
    const path = kind === "git" ? el("sd-gitpath").value.trim() : folder;
    const ref = kind === "git" ? el("sd-ref").value.trim() : "";
    return { remote: el("sd-remote").value.trim(), kind, path, ref, onExist: el("sd-onexist").value };
  }
  const seg = el("sd-src");
  seg.onclick = (ev) => {
    const b = ev.target.closest("[data-v]"); if (!b) return;
    kind = b.dataset.v;
    seg.querySelectorAll("button").forEach((x) => x.classList.toggle("on", x.dataset.v === kind));
    el("sd-files-wrap").style.display = kind === "git" ? "none" : "";
    el("sd-git-wrap").style.display = kind === "git" ? "" : "none";
  };
  el("sd-pick").onclick = async () => {
    try { const p = await App().SFTPPickFolder(); if (p) { folder = p; el("sd-folder").textContent = p; } } catch (e) { toast(cleanErr(e), "err"); }
  };
  el("sd-plan").onclick = async () => {
    const g = gather(), er = el("sd-err");
    if (!g.path) { er.textContent = "Choisissez une source d'abord."; er.classList.remove("hidden"); return; }
    er.classList.add("hidden");
    el("sd-report").innerHTML = `<div class="skeleton"></div>`;
    try {
      const rep = await App().SFTPPlan(c.name, g.remote, g.kind, g.path, g.ref, g.onExist);
      el("sd-report").innerHTML = sftpRenderReport(rep);
    } catch (e) { if (isLocked(e)) return handleLock(); el("sd-report").innerHTML = `<div class="inline-error">${esc(cleanErr(e))}</div>`; }
  };
}

function sftpRenderReport(rep) {
  if (!rep) return "";
  const head = `<div class="muted" style="margin-top:4px">${rep.dry_run ? "Simulation (rien n'est écrit)" : "Dépôt effectué"} — ${esc(rep.source || "")}</div>
    <div style="margin:6px 0"><b>${rep.total}</b> fichier(s) : <b>${rep.created}</b> créé(s), <b>${rep.overwritten}</b> écrasé(s), <b>${rep.skipped}</b> ignoré(s)</div>`;
  const rows = (rep.ops || []).map((o) => {
    const when = o.remote_mod ? ` <span class="muted">(distant : ${sftpFmtDate(o.remote_mod)})</span>` : "";
    const tag = o.action === "skip" ? `<span class="muted">ignoré</span>` : o.action === "overwrite" ? "écrasé" : "créé";
    return `<tr class="${o.action === "skip" ? "muted" : ""}"><td style="white-space:nowrap">${tag}</td><td>${esc(o.rel)}${when}</td></tr>`;
  }).join("");
  return head + `<table class="tbl" style="width:100%"><tbody>${rows}</tbody></table>`;
}

/* ======================= Mettre à jour depuis le dépôt git lié (v1.22.2) ======================= */

// sftpRenderMapPanel : panneau « dépôts git liés » d'une connexion. Le mapping (dossier ↔ dépôt git)
// est lu depuis le SERVEUR (source de vérité, ex. lab.apcom) et affiché PAR DOSSIER ; chaque dossier
// lié porte son bouton « Mettre à jour (git) ». Croise avec les instances git connues (clone privé).
async function sftpRenderMapPanel(c, onFolderUpdated) {
  const host = el("sftp-map"); if (!host) return;
  let m;
  try { m = await App().SFTPGitMapping(c.name); } catch (e) { host.innerHTML = ""; return; }
  if (!m || !m.supported || !(m.projects && m.projects.length)) { host.innerHTML = ""; return; }
  const rows = m.projects.map((p) => {
    const dir = p.dir || "(racine)";
    const git = p.git_url
      ? `<code>${esc(p.git_url)}</code> <span class="muted">@${esc(p.git_ref || "main")}</span>${p.known_instance ? ` <span class="sftp-map-chip" title="Dépôt d'une instance SituLab : clone privé possible via son jeton">${ico("link", 11)} ${esc(p.known_instance)}</span>` : ""}`
      : `<span class="muted">— aucun dépôt git lié (à relier sur lab.apcom)</span>`;
    const btn = p.git_url ? `<button class="btn btn-ghost btn-sm" data-mapupd="${esc(p.dir)}">↻ Mettre à jour (git)</button>` : "";
    return `<div class="sftp-map-row">
      <div class="sftp-map-id"><b>${esc(p.name || p.slug)}</b> <code class="muted">${esc(dir)}</code></div>
      <div class="sftp-map-git">${git}</div>
      <div class="sftp-map-act">${btn}</div></div>`;
  }).join("");
  host.innerHTML = `<div class="sftp-map-head">${ico("link", 13)} Dépôts git liés <span class="muted">· ${esc(m.account)} · portée ${esc(m.scope === "project" ? "ce projet" : "tout l'espace")}</span></div>${rows}`;
  host.querySelectorAll("[data-mapupd]").forEach((b) => b.onclick = () => {
    const p = m.projects.find((x) => x.dir === b.dataset.mapupd);
    if (p) sftpUpdateFolderModal(c, p, onFolderUpdated);
  });
}

// sftpUpdateFolderModal : publie l'arbre du dépôt git lié à UN DOSSIER (sa branche) vers ce dossier.
// Prévisualisation possible, puis dépôt sous PIN. Dépôts privés OK via le jeton de l'instance.
function sftpUpdateFolderModal(c, p, onDone) {
  const ref = p.git_ref || "main";
  const dirLabel = p.dir || "(racine)";
  openModal(`Mettre à jour « ${esc(p.name || dirLabel)} » depuis git`, `<div class="field cc-connform">
    <div class="callout" style="margin-bottom:10px">${ico("link", 14)} <code>${esc(p.git_url || "")}</code> <span class="muted">· branche ${esc(ref)} → dossier <code>${esc(dirLabel)}</code></span></div>
    <p class="sub">Publie les fichiers suivis de cette branche vers le dossier <code>${esc(dirLabel)}</code>. Un dépôt privé d'une instance connue de SituLab est lisible via son jeton. Aucune suppression distante.</p>
    <label style="margin-top:4px">Si le fichier existe déjà sur le serveur</label>
    <select id="su-onexist" class="select">
      <option value="newer">Déposer si la source est plus récente (recommandé)</option>
      <option value="overwrite">Écraser systématiquement</option>
      <option value="skip">Ne jamais écraser</option>
    </select>
    <div style="margin-top:10px"><button type="button" class="btn btn-ghost btn-sm" id="su-plan">${ico("eye", 14)} Prévisualiser (sans rien écrire)</button></div>
    <div id="su-report" class="sftp-report"></div>
    <div class="inline-error hidden" id="su-err"></div>
  </div>`, async () => {
    const onExist = el("su-onexist").value;
    closeModal();
    pinConfirm(`Mettre à jour ${c.name}:${dirLabel} depuis git (${ref})`, async (pin) => {
      const rep = await App().SFTPDeposit(c.name, p.dir || "", "git", p.git_url, ref, onExist, pin);
      toast(`Publié depuis git : ${rep.created} créé(s), ${rep.overwritten} écrasé(s), ${rep.skipped} ignoré(s)`, "ok");
      if (onDone) onDone();
    });
  });
  el("modal-ok").textContent = "Mettre à jour (PIN)";
  el("su-plan").onclick = async () => {
    el("su-err").classList.add("hidden");
    el("su-report").innerHTML = `<div class="skeleton"></div>`;
    try {
      const rep = await App().SFTPPlan(c.name, p.dir || "", "git", p.git_url, ref, el("su-onexist").value);
      el("su-report").innerHTML = sftpRenderReport(rep);
    } catch (e) {
      if (isLocked(e)) return handleLock();
      el("su-report").innerHTML = `<div class="inline-error">${esc(cleanErr(e))}</div>`;
    }
  };
}

/* ======================= Réglages ▸ « Connexions SFTP » (liste + modales) ======================= */

// renderSettingsSFTP : liste et administre les connexions SFTP dans les Réglages (v1.22), sur le modèle
// exact des connexions git et cloud (cartes + modales). L'exploration vit dans la vue « Dépôt SFTP ».
async function renderSettingsSFTP() {
  const box = el("sc-sftp-list"); if (!box) return;
  let conns = [];
  try { conns = (await App().SFTPConns()) || []; } catch (e) { box.innerHTML = `<div class="callout warn">${esc(cleanErr(e))}</div>`; return; }
  state._settingsSFTP = conns;
  if (!conns.length) {
    box.innerHTML = `<div class="muted">Aucun serveur SFTP connecté. Branchez-en un pour publier vos maquettes HTML en ligne, sans dépôt git.</div>`;
    return;
  }
  box.innerHTML = conns.map((c) => {
    const web = sftpIsWeb(c);
    const kind = web ? connStatus("idle", "WebDAV") : connStatus("idle", c.auth === "key" ? "clé SSH" : "mot de passe");
    const pill = c.default ? connStatus("ok", "défaut") : kind;
    const meta = web
      ? `${esc(c.user)} · ${esc(c.host)}`
      : `${esc(c.user)}@${esc(c.host)}:${c.port || 22} · racine ${esc(c.root_dir || "/")}`;
    return `<div class="conn-card">
      <div class="conn-left">${connLogo("sftp")}
        <div class="conn-main"><div class="conn-id"><b>${esc(c.name)}</b> ${pill}</div>
          <div class="conn-meta">${meta}</div></div></div>
      <div class="conn-acts"><button class="lnk" data-browse="${esc(c.name)}">Parcourir</button>${c.default ? "" : `<button class="lnk" data-default="${esc(c.name)}">Défaut</button>`}<button class="lnk" data-edit="${esc(c.name)}">Modifier</button><button class="icon-del" data-del="${esc(c.name)}" title="Supprimer « ${esc(c.name)} »" aria-label="Supprimer « ${esc(c.name)} »">${ICO_TRASH}</button></div></div>`;
  }).join("");
  box.onclick = (ev) => {
    const br = ev.target.closest("[data-browse]"), df = ev.target.closest("[data-default]"), ed = ev.target.closest("[data-edit]"), dl = ev.target.closest("[data-del]");
    const c = conns.find((x) => x.name === (br ? br.dataset.browse : df ? df.dataset.default : ed ? ed.dataset.edit : dl ? dl.dataset.del : ""));
    if (!c) return;
    if (br) { sftpUI.conn = c.name; return navTo("sftp"); }
    if (df) return App().SetDefaultSFTP(c.name).then(() => { toast("Défaut mis à jour", "ok"); renderSettingsSFTP(); }).catch((e) => toast(cleanErr(e), "err"));
    if (ed) return editSFTPModal(c, renderSettings);
    if (dl) return removeSFTPFlow(c, renderSettings);
  };
}

function removeSFTPFlow(c, onDone) {
  confirmDelete({
    title: `Supprimer le dépôt SFTP « ${esc(c.name)} » ?`,
    lead: `La connexion SFTP <b>${esc(c.name)}</b> et son secret chiffré seront retirés de ce poste.`,
    items: ["La connexion et son secret (mot de passe ou clé privée) chiffré au trousseau", "L'empreinte de clé d'hôte mémorisée pour ce serveur"],
    safe: ["Les fichiers déjà déposés sur le serveur ne sont pas touchés", "Le serveur SFTP distant n'est pas modifié"],
    confirmLabel: "Supprimer la connexion",
    onConfirm: async () => { await App().RemoveSFTP(c.name); if (typeof invalidateSFTPHealth === "function") invalidateSFTPHealth(); if (typeof updateHealth === "function") updateHealth(); toast("Dépôt SFTP supprimé", "ok"); (onDone || renderSettings)(); },
  });
}

// sftpConnFormBody : corps commun des modales d'ajout et de modification (un seul formulaire soigné).
// c : connexion existante (modification) ou null (ajout).
function sftpIsWeb(c) { return !!(c && (c.proto === "webdav" || /^https?:\/\//i.test(c.host || ""))); }

function sftpConnFormBody(c) {
  const isKey = c && c.auth === "key";
  const isWeb = sftpIsWeb(c);
  return `<div class="field cc-connform">
    <label>Nom de la connexion</label>
    <input id="sf-name" class="inp" value="${c ? esc(c.name) : ""}" placeholder="ex. lab, vitrine HTML" autocomplete="off" ${c ? "disabled" : ""} />
    <label>Type de dépôt</label>
    <div class="seg sm" id="sf-type" role="group" aria-label="Type de dépôt">
      <button type="button" data-v="sftp" class="${isWeb ? "" : "on"}">SFTP</button>
      <button type="button" data-v="webdav" class="${isWeb ? "on" : ""}">WebDAV (HTTPS)</button>
    </div>
    <div style="display:flex;gap:10px;margin-top:8px">
      <div style="flex:1"><label id="sf-host-label">${isWeb ? "URL WebDAV" : "Hôte"}</label><input id="sf-host" class="inp" value="${c ? esc(c.host) : ""}" placeholder="${isWeb ? "https://lab.apcom.app/dav/" : "exemple.ch"}" autocomplete="off" /></div>
      <div style="width:110px" id="sf-port-wrap"><label>Port</label><input id="sf-port" class="inp" type="number" value="${c ? (c.port || 22) : 22}" /></div>
    </div>
    <label>Identifiant</label>
    <input id="sf-user" class="inp" value="${c ? esc(c.user) : ""}" placeholder="${isWeb ? "identifiant de dépôt" : "utilisateur SSH"}" autocomplete="off" />
    <div id="sf-root-wrap"><label>Dossier racine distant</label>
      <input id="sf-root" class="inp" value="${c ? esc(c.root_dir || "/") : "/"}" placeholder="/var/www/lab.exemple.ch" autocomplete="off" /></div>
    <div id="sf-auth-wrap">
      <label>Authentification</label>
      <div class="seg sm" id="sf-auth" role="group" aria-label="Authentification">
        <button type="button" data-v="password" class="${isKey ? "" : "on"}">Mot de passe</button>
        <button type="button" data-v="key" class="${isKey ? "on" : ""}">Clé privée SSH</button>
      </div>
    </div>
    <div id="sf-pass-wrap" style="margin-top:8px;${isKey ? "display:none" : ""}">
      <label>Mot de passe${c ? ` <span class="muted">(laisser vide pour garder l'actuel)</span>` : ""}</label>
      <input id="sf-pass" class="inp" type="password" placeholder="${c ? "••••••••" : ""}" autocomplete="off" />
    </div>
    <div id="sf-key-wrap" style="margin-top:8px;${isKey ? "" : "display:none"}">
      <div style="display:flex;gap:8px;align-items:center"><button type="button" class="btn btn-ghost btn-sm" id="sf-keypick">${ico("key", 13)} Choisir la clé privée…</button><span class="muted" id="sf-keypath">${c ? "(clé actuelle conservée)" : "(aucun fichier)"}</span></div>
      <label style="margin-top:8px">Phrase de la clé (si protégée)${c ? ` <span class="muted">(laisser vide pour garder l'actuelle)</span>` : ""}</label>
      <input id="sf-phrase" class="inp" type="password" autocomplete="off" />
    </div>
    <p class="sub" id="sf-help">${isWeb
      ? "WebDAV sur HTTPS : passe les VPN/pare-feu restrictifs (ProtonVPN). Collez l'URL de dépôt fournie par lab.apcom. Le secret est chiffré par votre PIN."
      : "SFTP seul (jamais de FTP en clair). SituLab mémorise l'empreinte de la clé d'hôte à la première connexion (anti-MITM). Le secret est chiffré par votre PIN."}</p>
    <div class="inline-error hidden" id="sf-err"></div>
  </div>`;
}

// sftpWireConnForm : câble les interactions (type SFTP/WebDAV, bascule d'auth, choix de la clé).
// Renvoie l'état { type, auth, keyPath }.
function sftpWireConnForm(initialAuth, initialType) {
  const st = { type: initialType || "sftp", auth: initialAuth || "password", keyPath: "" };
  const applyType = () => {
    const web = st.type === "webdav";
    document.querySelectorAll("#sf-type button").forEach((x) => x.classList.toggle("on", x.dataset.v === st.type));
    el("sf-host-label").textContent = web ? "URL WebDAV" : "Hôte";
    el("sf-host").placeholder = web ? "https://lab.apcom.app/dav/" : "exemple.ch";
    el("sf-port-wrap").style.display = web ? "none" : "";
    el("sf-root-wrap").style.display = web ? "none" : "";
    el("sf-auth-wrap").style.display = web ? "none" : "";
    if (web) { st.auth = "password"; el("sf-pass-wrap").style.display = ""; el("sf-key-wrap").style.display = "none"; }
    else { applyAuth(); }
    el("sf-help").textContent = web
      ? "WebDAV sur HTTPS : passe les VPN/pare-feu restrictifs (ProtonVPN). Collez l'URL de dépôt fournie par lab.apcom. Le secret est chiffré par votre PIN."
      : "SFTP seul (jamais de FTP en clair). SituLab mémorise l'empreinte de la clé d'hôte à la première connexion (anti-MITM). Le secret est chiffré par votre PIN.";
  };
  const applyAuth = () => {
    document.querySelectorAll("#sf-auth button").forEach((x) => x.classList.toggle("on", x.dataset.v === st.auth));
    el("sf-pass-wrap").style.display = st.auth === "key" ? "none" : "";
    el("sf-key-wrap").style.display = st.auth === "key" ? "" : "none";
  };
  el("sf-type").onclick = (ev) => { const b = ev.target.closest("[data-v]"); if (!b) return; st.type = b.dataset.v; applyType(); };
  el("sf-auth").onclick = (ev) => { const b = ev.target.closest("[data-v]"); if (!b) return; st.auth = b.dataset.v; applyAuth(); };
  el("sf-keypick").onclick = async () => {
    try { const p = await App().SFTPPickKeyFile(); if (p) { st.keyPath = p; el("sf-keypath").textContent = p; } } catch (e) { toast(cleanErr(e), "err"); }
  };
  applyType();
  return st;
}

// addSFTPModal : connecter un nouveau serveur SFTP (teste la connexion, mémorise la clé d'hôte).
function addSFTPModal(onDone) {
  const existing = (state._settingsSFTP || []).map((c) => (c.name || "").toLowerCase());
  openModal("Connecter un dépôt (SFTP / WebDAV)", sftpConnFormBody(null), async () => {
    const er = el("sf-err"); er.classList.add("hidden");
    const name = el("sf-name").value.trim(), host = el("sf-host").value.trim(), user = el("sf-user").value.trim();
    if (!name || !host || !user) { er.textContent = "Nom, hôte et identifiant sont requis."; er.classList.remove("hidden"); return; }
    if (existing.includes(name.toLowerCase())) { er.textContent = "Ce nom est déjà pris, choisissez-en un autre."; er.classList.remove("hidden"); return; }
    let secret = "";
    if (st.auth === "key") {
      if (!st.keyPath) { er.textContent = "Choisissez un fichier de clé privée SSH."; er.classList.remove("hidden"); return; }
      try { secret = await App().SFTPReadKeyFile(st.keyPath); } catch (e) { er.textContent = cleanErr(e); er.classList.remove("hidden"); return; }
    } else {
      secret = el("sf-pass").value;
    }
    if (!secret) { er.textContent = st.auth === "key" ? "Clé privée illisible." : "Saisissez le mot de passe du compte."; er.classList.remove("hidden"); return; }
    const ok = el("modal-ok"); ok.disabled = true; ok.textContent = "Connexion…";
    try {
      await App().AddSFTP(name, host, parseInt(el("sf-port").value, 10) || 22, user, st.auth, el("sf-root").value.trim() || "/", secret, el("sf-phrase") ? el("sf-phrase").value : "");
      if (typeof invalidateSFTPHealth === "function") invalidateSFTPHealth();
      if (typeof updateHealth === "function") updateHealth();
      closeModal(); toast("Dépôt SFTP connecté", "ok"); (onDone || renderSettings)();
    } catch (e) {
      if (isLocked(e)) return handleLock();
      er.textContent = cleanErr(e); er.classList.remove("hidden");
      ok.disabled = false; ok.textContent = "Connecter";
    }
  });
  el("modal-ok").textContent = "Connecter";
  const st = sftpWireConnForm("password", "sftp");
}

// editSFTPModal : modifier une connexion SFTP existante (nom stable). Secret/phrase vides = conservés.
function editSFTPModal(c, onDone) {
  openModal(`Modifier « ${esc(c.name)} »`, sftpConnFormBody(c), async () => {
    const er = el("sf-err"); er.classList.add("hidden");
    const host = el("sf-host").value.trim(), user = el("sf-user").value.trim();
    if (!host || !user) { er.textContent = "Hôte et identifiant sont requis."; er.classList.remove("hidden"); return; }
    let secret = "";
    if (st.auth === "key") {
      if (st.keyPath) { try { secret = await App().SFTPReadKeyFile(st.keyPath); } catch (e) { er.textContent = cleanErr(e); er.classList.remove("hidden"); return; } }
      // sinon : clé actuelle conservée (secret vide).
    } else {
      secret = el("sf-pass").value; // vide = mot de passe actuel conservé
    }
    const ok = el("modal-ok"); ok.disabled = true; ok.textContent = "Vérification…";
    try {
      await App().EditSFTP(c.name, host, parseInt(el("sf-port").value, 10) || 22, user, st.auth, el("sf-root").value.trim() || "/", secret, el("sf-phrase") ? el("sf-phrase").value : "");
      if (typeof invalidateSFTPHealth === "function") invalidateSFTPHealth();
      if (typeof updateHealth === "function") updateHealth();
      closeModal(); toast("Connexion SFTP mise à jour", "ok"); (onDone || renderSettings)();
    } catch (e) {
      if (isLocked(e)) return handleLock();
      er.textContent = cleanErr(e); er.classList.remove("hidden");
      ok.disabled = false; ok.textContent = "Enregistrer";
    }
  });
  el("modal-ok").textContent = "Enregistrer";
  const st = sftpWireConnForm(c.auth === "key" ? "key" : "password", sftpIsWeb(c) ? "webdav" : "sftp");
}
