// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA
//
// Dépôts WebDAV (v1.22) : publier des fichiers (maquettes HTML autonomes, un dossier avec assets, ou
// l'arbre d'un dépôt git) sur un serveur WebDAV (HTTPS/443), pour les rendre disponibles en ligne —
// sans exiger de dépôt git. Deux surfaces dans la fenêtre :
//   • RÉGLAGES ▸ « Connexions WebDAV » : gérer les connexions (liste + modales), comme git et cloud.
//   • Vue « Dépôt WebDAV » (v1.22.12) : orientée MÉTIER — une CARTE par dossier-projet lab.apcom (relié
//     à git ou libre), avec son état, son dépôt git lié, sa dernière publication et son détenteur ; et
//     une PAGE DÉTAIL par dossier (contenu, import, sync git, suppression explicite).
// Parcourir = lecture ; déposer/supprimer = écriture → PIN (publication / retrait en ligne).

const sftpUI = { conn: "", view: "grid", dir: null, retSlug: "", retStatus: "" };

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

// sftpFmtSync : rend une date de dernière publication en relatif court (« à l'instant », « il y a 3 h »,
// « il y a 2 j »), avec repli sur la date absolue au-delà d'une semaine.
function sftpFmtSync(iso) {
  const t = Date.parse(iso); if (isNaN(t)) return "";
  const s = Math.max(0, (Date.now() - t) / 1000);
  if (s < 90) return "à l'instant";
  if (s < 3600) return `il y a ${Math.round(s / 60)} min`;
  if (s < 86400) return `il y a ${Math.round(s / 3600)} h`;
  if (s < 7 * 86400) return `il y a ${Math.round(s / 86400)} j`;
  return sftpFmtDate(iso);
}

// sftpBaseURL : base HTTPS du serveur (pour « ouvrir lab.apcom »), dérivée de l'URL WebDAV (…/dav/ → racine).
function sftpBaseURL(c) {
  const m = /^(https?:\/\/[^/]+)/i.exec((c && c.host) || "");
  return m ? m[1] : "";
}

/* ===================== Vue « Dépôt WebDAV » : dossiers lab.apcom par carte ===================== */

async function renderSFTP() {
  const view = el("view");
  view.innerHTML = pageHero("sftp", ico("flask", 26), "Lab",
      "Vos dossiers de maquettes lab.apcom, un par carte : désignation, dépôt git lié, dernière publication et détenteur. Publiez, synchronisez depuis git et gérez le contenu. Ce qui sort en ligne passe par votre PIN.",
      `<button class="btn btn-ghost btn-sm" id="sftp-manage">${ico("gear", 14)} Gérer les connexions</button>`) +
    `<div id="sftp-body"><div class="skeleton"></div></div>`;
  el("sftp-manage").onclick = () => { state.settabTarget = "sftp"; navTo("settings"); };
  await sftpRenderBody();
}

async function sftpRenderBody() {
  let conns = [];
  try { conns = (await App().SFTPConns()) || []; } catch (e) {
    if (isLocked(e)) return handleLock();
    el("sftp-body").innerHTML = blankslate("⚠", "Connexions lab indisponibles", cleanErr(e));
    return;
  }
  const body = el("sftp-body");
  if (!conns.length) {
    body.innerHTML = blankslate(ico("flask", 30), "Aucune connexion lab",
      "Ajoutez une connexion dans Réglages ▸ Connexions lab pour publier vos maquettes. Il suffit de l'URL du dépôt lab (https://…/dav/) et de votre identifiant nominatif.") +
      `<div class="cc-center"><button class="btn btn-primary" id="sftp-go-set">${ico("gear", 14)} Ouvrir les connexions lab</button></div>`;
    el("sftp-go-set").onclick = () => { state.settabTarget = "sftp"; navTo("settings"); };
    return;
  }
  // Focus croisé (badge « en ligne » d'un dépôt git) : on atterrit toujours sur la grille, pas sur une
  // vue détail restée d'une visite précédente — la carte ciblée doit être visible.
  if (sftpUI.focusDir != null) sftpUI.view = "grid";
  // Onglet actif : la connexion mémorisée si elle existe encore, sinon le défaut (ou la première).
  if (!conns.some((c) => c.name === sftpUI.conn)) { sftpUI.conn = (conns.find((c) => c.default) || conns[0]).name; sftpUI.view = "grid"; sftpUI.dir = null; }
  const c = conns.find((x) => x.name === sftpUI.conn);
  const tabs = conns.length > 1
    ? `<div class="seg sftp-tabs" role="group" aria-label="Connexions lab">${conns.map((x) =>
        `<button data-conn="${esc(x.name)}" class="${x.name === sftpUI.conn ? "on" : ""}">${esc(x.name)}${x.default ? " ★" : ""}</button>`).join("")}</div>`
    : "";
  body.innerHTML = tabs + `<div id="sftp-main"><div class="skeleton"></div></div>`;
  body.querySelectorAll("[data-conn]").forEach((b) => b.onclick = () => { sftpUI.conn = b.dataset.conn; sftpUI.view = "grid"; sftpUI.dir = null; sftpRenderBody(); });
  if (sftpUI.view === "retours") sftpRenderRetours(c);
  else if (sftpUI.view === "diffusion") sftpRenderDiffusion(c);
  else if (sftpUI.view === "detail" && sftpUI.dir != null) sftpRenderDetail(c, sftpUI.dir);
  else sftpRenderGrid(c);
}

// sftpRenderGrid : la grille de CARTES — une par dossier-projet lab.apcom (relié à git OU libre). La liste
// des dossiers vient du mapping serveur (source de vérité, lab.apcom) ; les dates des dossiers libres de
// l'écoute de la racine. Repli (serveur sans mapping) : les dossiers de la racine, en cartes sobres.
async function sftpRenderGrid(c) {
  const host = el("sftp-main"); if (!host) return;
  let m = null, rootList = [], digest = null;
  try {
    [m, rootList, digest] = await Promise.all([
      App().SFTPGitMapping(c.name).catch(() => null),
      App().SFTPList(c.name, "").catch(() => []),
      App().RetoursDigest(c.name).catch(() => null),
    ]);
  } catch (e) {
    if (isLocked(e)) return handleLock();
  }
  // Retours (1.22.16) : compteurs par slug, pour la pastille de chaque carte et la bannière de charge.
  const retBySlug = {};
  if (digest && digest.supported && Array.isArray(digest.projects)) {
    digest.projects.forEach((p) => { retBySlug[p.slug] = p.counts || {}; });
  }
  const rootDirs = (rootList || []).filter((e) => e.is_dir);
  const modOf = (dir) => {
    const base = (dir || "").split("/").filter(Boolean)[0] || dir;
    const hit = rootDirs.find((e) => e.name === base);
    return hit ? hit.mod_time : "";
  };
  let folders;
  if (m && m.supported && m.projects && m.projects.length) {
    folders = m.projects.map((p) => ({ ...p, _mod: modOf(p.dir) }));
  } else {
    folders = rootDirs.map((e) => ({ slug: e.name, dir: e.name, name: e.name, git_url: "", _mod: e.mod_time }));
  }
  const account = (m && m.account) || c.user || "";
  const base = sftpBaseURL(c);
  const header = `<div class="sftp-conn-head">
    <div class="conn-left" style="gap:10px">${connLogo("sftp")}
      <div class="conn-main"><div class="conn-id"><b>${esc(c.name)}</b></div>
        <div class="conn-meta">${esc(c.host)} · détenteur <b>${esc(account)}</b>${m && m.supported ? ` · ${esc(m.scope === "project" ? "ce projet" : "tout l'espace")}` : ""}</div></div></div>
    ${base ? `<button class="btn btn-ghost btn-sm" data-openurl="${esc(base)}">${ico("globe", 14)} Ouvrir lab.apcom ↗</button>` : ""}
  </div>`;

  if (!folders.length) {
    host.innerHTML = header + blankslate(ico("folder", 28), "Aucun dossier",
      (m && m.note) ? esc(m.note) : "Cet accès ne voit aucun dossier. Déposez une maquette, ou créez un projet côté lab.apcom.");
    return;
  }
  const linked = folders.filter((f) => f.git_url);
  const count = `<div class="sfgrid-count">${ico("folder", 13)} ${folders.length} dossier${folders.length > 1 ? "s" : ""}${linked.length ? ` · ${linked.length} relié${linked.length > 1 ? "s" : ""} à git` : ""}</div>`;
  // Bannière « charge maquette » (1.22.16) : total des retours nouveaux/ouverts de cet espace, avec accès direct.
  let totNouveau = 0, totOuverts = 0, firstSlug = "";
  Object.keys(retBySlug).forEach((slug) => {
    const k = retBySlug[slug] || {};
    totNouveau += k.nouveau || 0; totOuverts += k.ouverts || 0;
    if (!firstSlug && (k.nouveau || 0) > 0) firstSlug = slug;
  });
  const charge = totNouveau > 0
    ? `<div class="sf-charge" role="status"><span class="sf-charge-pulse" aria-hidden="true"></span>
         <div class="sf-charge-txt"><b>${totNouveau} retour${totNouveau > 1 ? "s" : ""} nouveau${totNouveau > 1 ? "x" : ""}</b>
           <span class="muted">${totOuverts} ouvert${totOuverts > 1 ? "s" : ""} · charge maquette en cours</span></div>
         <button class="btn btn-primary btn-sm" data-ret-open="${esc(firstSlug)}">${ico("chat", 13)} Voir les retours</button></div>`
    : "";
  host.innerHTML = header + charge + count + `<div class="sfgrid">${folders.map((f) => sftpFolderCard(f, retBySlug)).join("")}</div>`;
  const chargeBtn = host.querySelector("[data-ret-open]");
  if (chargeBtn) chargeBtn.onclick = () => sftpOpenRetours(c, chargeBtn.dataset.retOpen);
  host.querySelector(".sfgrid").addEventListener("click", (ev) => {
    const cardEl = ev.target.closest("[data-folder]"); if (!cardEl) return;
    const f = folders.find((x) => (x.dir || "") === cardEl.dataset.folder); if (!f) return;
    const btn = ev.target.closest("[data-act]");
    sftpCardAction(c, f, btn ? btn.dataset.act : "consult");
  });
  // Focus croisé (venu d'un badge « en ligne » de la page Dépôts git) : surligne + défile vers la carte.
  if (sftpUI.focusDir != null) {
    const want = sftpUI.focusDir; sftpUI.focusDir = null;
    const t = host.querySelector(`[data-folder="${(window.CSS && CSS.escape) ? CSS.escape(want) : want}"]`);
    if (t) {
      t.classList.add("smap-flash");
      try { t.scrollIntoView({ block: "center", behavior: "smooth" }); } catch (e) {}
      setTimeout(() => t.classList.remove("smap-flash"), 2200);
    }
  }
}

// sftpFolderCard : une carte de dossier. Reliée à git → point actif, dépôt + branche + dernière
// publication + ouvrir le dépôt + sync git ; libre → point sobre, « non relié », date de modification.
function sftpFolderCard(f, retBySlug) {
  const dir = f.dir || "";
  const linked = !!f.git_url;
  // Pastille de retours (1.22.16) : nouveau (ambre, prioritaire) sinon ouverts (sobre).
  const rc = (retBySlug || {})[f.slug] || null;
  const retChip = rc && (rc.nouveau || rc.ouverts)
    ? (rc.nouveau > 0
        ? `<button class="sfcard-ret new" data-act="retours" title="${rc.nouveau} retour(s) nouveau(x)">${ico("chat", 11)} ${rc.nouveau} nouveau</button>`
        : `<button class="sfcard-ret" data-act="retours" title="${rc.ouverts} retour(s) ouvert(s)">${ico("chat", 11)} ${rc.ouverts} ouvert${rc.ouverts > 1 ? "s" : ""}</button>`)
    : (rc ? `<button class="sfcard-ret done" data-act="retours" title="Aucun retour ouvert">${ico("check", 11)} à jour</button>` : "");
  const vis = f.visibility === "public"
    ? `<span class="sfcard-vis pub" title="Visible publiquement">${ico("globe", 11)} publique</span>`
    : f.visibility === "private" ? `<span class="sfcard-vis" title="Accès privé">${ico("lock", 11)} privée</span>` : "";
  const inst = f.known_instance
    ? `<span class="smap-chip" title="Dépôt d'une instance SituLab connue : clone privé possible via son jeton">${ico("link", 11)} ${esc(f.known_instance)}</span>` : "";
  const gitLine = linked
    ? `<div class="sfcard-git">${ico("branch", 13)} <code>${esc(ownerRepoOf(f.git_url))}</code> <span class="muted">@${esc(f.git_ref || "main")}</span> ${inst}</div>`
    : `<div class="sfcard-git free">${ico("link", 13)} <span class="muted">Dossier libre, non relié à git</span></div>`;
  const pub = linked
    ? (f.last_git_sync ? `${ico("clock", 11)} publié ${esc(sftpFmtSync(f.last_git_sync))}` : `<span class="never">${ico("clock", 11)} jamais publié</span>`)
    : (f._mod ? `${ico("clock", 11)} modifié ${esc(sftpFmtDate(f._mod))}` : `${ico("clock", 11)} —`);
  const title = esc(f.name || f.slug || dir || "(racine)");
  // Niveau B (boutons) : les gestes « faire ». Niveau C (liens) : navigation / info, poids moindre.
  const syncBtn = linked ? `<button class="btn btn-ghost btn-sm" data-act="sync">${ico("upload", 12)} Sync git</button>` : "";
  const verBtn = linked ? `<button class="btn btn-ghost btn-sm" data-act="version" title="Publier une version de maquette (tag/commit) dans .versions/ et l'enregistrer auprès de lab">${ico("tag", 12)} Publier version</button>` : "";
  const openLink = linked ? `<button class="sflink" data-act="open">${ico("branch", 12)} Ouvrir le dépôt</button>` : "";
  return `<article class="sfcard ${linked ? "is-linked" : "is-free"}" data-folder="${esc(dir)}" title="Consulter ${title}">
    <header class="sfcard-h"><span class="sfcard-dot" aria-hidden="true"></span>
      <div class="sfcard-ttl"><button class="sfcard-name" data-act="consult">${title}</button><code class="sfcard-dir">${esc(dir || "(racine)")}</code></div>
      ${vis}<span class="sfcard-chev" aria-hidden="true">${ico("chevronRight", 16)}</span></header>
    ${f.description ? `<p class="sfcard-desc">${esc(f.description)}</p>` : ""}
    ${gitLine}
    <div class="sfcard-meta"><span class="sfcard-pub">${pub}</span>${retChip}</div>
    <footer class="sfcard-acts">
      <span class="sfcard-acts-do">
        <button class="btn btn-ghost btn-sm sfcard-do" data-act="deposit">${ico("upload", 12)} Déposer</button>
        ${syncBtn}${verBtn}
      </span>
      <span class="sfcard-acts-nav">${openLink}<button class="sflink" data-act="liaison">${ico("link", 12)} Liaison git</button><button class="sflink sflink-diff" data-act="diffusion" title="Diffuser cette maquette vers son domaine (publication SFTP pilotée par lab)">${ico("globe", 12)} Diffusion</button></span>
    </footer>
  </article>`;
}

// sftpCardAction : dispatch des actions d'une carte.
function sftpCardAction(c, f, act) {
  switch (act) {
    case "deposit": return sftpDepositModal(c, f.dir || "", () => sftpRenderBody());
    case "sync": return f.git_url ? sftpUpdateFolderModal(c, f, () => sftpRenderBody()) : null;
    case "version": return f.git_url ? sftpPublishVersionModal(c, f, () => sftpRenderBody()) : null;
    case "open": return f.git_url ? openGitRepoFromWebDAV(f.git_url, f.known_instance) : null;
    case "liaison": return sftpLiaisonModal(c, f);
    case "retours": return sftpOpenRetours(c, f.slug || f.dir || "");
    case "diffusion": return sftpOpenDiffusion(c, f.slug || f.dir || "", f.name || f.slug || f.dir || "");
    default: return sftpOpenDetail(c, f.dir || "");
  }
}

function sftpOpenDetail(c, dir) { sftpUI.view = "detail"; sftpUI.dir = dir; sftpRenderBody(); }

// --- Diffusion vers un domaine externe (1.22.21, contrat lab 1.2.3) ---
// lab EXÉCUTE l'envoi SFTP (miroir du docroot) ; SituLab pilote et montre : état de la cible, bilan de
// la dernière publication, journal, et déclenchement « Publier » (PIN selon la politique du dépôt).
const DIFF_STATUS = {
  a_jour:     { label: "À jour",        tone: "ok",   ico: "check" },
  en_attente: { label: "En attente",    tone: "wait", ico: "clock" },
  jamais:     { label: "Jamais publié", tone: "idle", ico: "globe" },
};
function diffStatusOf(s) { return DIFF_STATUS[s] || { label: s || "—", tone: "idle", ico: "globe" }; }

function sftpOpenDiffusion(c, slug, name) {
  sftpUI.view = "diffusion"; sftpUI.diffSlug = slug || ""; sftpUI.diffName = name || slug || ""; sftpUI.conn = c.name;
  sftpRenderBody();
}

async function sftpRenderDiffusion(c) {
  const host = el("sftp-main"); if (!host) return;
  const name = sftpUI.diffName || sftpUI.diffSlug;
  host.innerHTML = `<div class="sfd"><div class="sfd-top"><button class="btn btn-ghost btn-sm" id="diff-back">${ico("chevronLeft", 14)} Tous les dossiers</button></div><div id="diff-body"><div class="skeleton"></div></div></div>`;
  el("diff-back").onclick = () => { sftpUI.view = "grid"; sftpRenderBody(); };
  const body = el("diff-body");
  let d = null;
  try { d = await App().SFTPDiffusionProject(c.name, sftpUI.diffSlug); }
  catch (e) {
    if (isLocked(e)) return handleLock();
    body.innerHTML = blankslate(ico("globe", 28), "Pas de diffusion",
      `${esc(cleanErr(e))}<br><span class="muted">Configurez-la dans lab.apcom (onglet Diffusion) ou via <code>situlab sftp diffusion set ${esc(sftpUI.diffSlug)}</code>.</span>`);
    return;
  }
  sftpDiffusionPaint(c, d, name);
}

function sftpDiffusionPaint(c, d, name) {
  const body = el("diff-body"); if (!body) return;
  const st = diffStatusOf(d.status);
  const sftp = d.sftp || {};
  const ready = !!d.secret_set && !!d.domain;
  const configured = !!d.domain || !!sftp.host;
  const pubs = d.publications || [];

  const hero = `<div class="diff-hero tone-${st.tone}">
      <div class="diff-hero-main">
        <span class="diff-hero-eyebrow">${ico("globe", 12)} Domaine propre</span>
        <div class="diff-hero-domain">${d.domain ? esc(d.domain) : `<span class="muted">non configuré</span>`}</div>
        <div class="diff-hero-sub">${esc(name)} <span class="muted">· ${esc(d.slug)}</span></div>
      </div>
      <div class="diff-hero-side">
        <span class="diff-pill ${st.tone}">${ico(st.ico, 12)} ${st.label}</span>
        ${d.current_ref ? `<span class="diff-ref">${ico("tag", 11)} ${esc(d.current_ref)}</span>` : ""}
      </div>
    </div>`;

  const specs = `<div class="diff-specs">
      ${diffSpec("Hôte SFTP", sftp.host ? `${esc(sftp.user || "")}@${esc(sftp.host)}${sftp.port ? ":" + sftp.port : ""}` : "—")}
      ${diffSpec("Auth", sftp.auth === "key" ? "clé privée" : sftp.auth === "password" ? "mot de passe" : "—")}
      ${diffSpec("Docroot", d.remote_path ? `<code>${esc(d.remote_path)}</code>` : "—")}
      ${diffSpec("Secret", d.secret_set ? `<span class="diff-ok">${ico("lock", 11)} scellé</span>` : `<span class="diff-ko">absent</span>`)}
    </div>`;

  const action = configured
    ? `<div class="diff-cta">
        <button class="btn btn-primary diff-publish" id="diff-pub"${ready ? "" : " disabled"}>${ico("upload", 14)} Publier maintenant</button>
        <span class="diff-cta-note">${ready
          ? "Miroir du docroot : dépose la version courante et élague les fichiers absents."
          : "Secret absent — enregistrez-le (lab, ou <code>sftp diffusion set</code>) avant de publier."}</span>
      </div>`
    : "";

  const journal = pubs.length
    ? `<div class="diff-journal"><div class="diff-journal-h">${ico("clock", 13)} Journal des publications</div>${pubs.map(sftpDiffPubRow).join("")}</div>`
    : `<div class="diff-journal empty">${ico("clock", 16)} Aucune publication pour l'instant.</div>`;

  body.innerHTML = `<div class="diff-wrap">
      <div class="diff-head"><div class="diff-ttl">${ico("globe", 18)} <b>Diffusion</b></div>
        ${d.domain ? `<button class="btn btn-ghost btn-sm" data-openurl="https://${esc(d.domain)}">${ico("globe", 13)} Ouvrir le site ↗</button>` : ""}</div>
      ${hero}${specs}${action}${journal}</div>`;

  const ou = body.querySelector("[data-openurl]"); if (ou) ou.onclick = () => safeOpenURL(ou.dataset.openurl);
  const pb = el("diff-pub"); if (pb && ready) pb.onclick = () => sftpPublishDiffusionFlow(c, d, name);
}

function diffSpec(label, val) {
  return `<div class="diff-spec"><span class="diff-spec-l">${esc(label)}</span><span class="diff-spec-v">${val}</span></div>`;
}

function sftpDiffPubRow(p) {
  const ok = (p.status || "ok") === "ok";
  return `<div class="diff-pub-row ${ok ? "ok" : "err"}">
      <span class="diff-pub-dot" aria-hidden="true"></span>
      <span class="diff-pub-when">${esc(sftpFmtSync(p.at) || p.at || "—")}</span>
      <span class="diff-pub-ref">${p.tag ? esc(p.tag) : esc(p.ref || "—")}</span>
      <span class="diff-pub-counts">${ico("upload", 10)} ${p.uploaded || 0} env. · ${p.pruned || 0} élag.</span>
      <span class="diff-pub-by muted">${esc(p.by || "")}</span>
      ${(!ok && p.message) ? `<span class="diff-pub-msg">${esc(p.message)}</span>` : ""}
    </div>`;
}

// sftpPublishDiffusionFlow : confirme la réf (défaut = version courante) puis déclenche la publication
// sous PIN. lab exécute l'envoi SFTP synchrone ; au retour, on recharge le détail (journal frais).
function sftpPublishDiffusionFlow(c, d, name) {
  const defRef = d.current_ref || "";
  openModal("Publier vers " + (d.domain || name), `<div class="field">
    <div class="callout">${ico("globe", 13)} <b>${esc(d.domain || "domaine")}</b> <span class="muted">· miroir de <code>${esc(d.remote_path || "docroot")}</code></span></div>
    <label>Version à publier</label>
    <input id="dpb-ref" class="inp" value="${esc(defRef)}" placeholder="version courante (défaut)" autocomplete="off" />
    <p class="muted" style="margin-top:8px">${ico("info", 12)} lab envoie le snapshot figé par SFTP : dépose les fichiers et <b>élague</b> ceux absents du snapshot.</p>
  </div>`, async () => {
    const ref = (el("dpb-ref").value || "").trim();
    pinConfirm(`Publier la maquette « ${d.slug} » vers ${d.domain || "son domaine"}`, async (pin) => {
      const res = await App().SFTPPublishDiffusion(c.name, d.slug, ref, "", pin || "");
      const p = (res && res.publication) || {};
      toast(`Publié : ${p.uploaded || 0} envoyé(s), ${p.pruned || 0} élagué(s)`, "ok");
      sftpRenderDiffusion(c);
    });
  });
}

// sftpPublishVersionModal : publier une VERSION de maquette d'un projet git-lié (1.22.14). Choix de la
// réf (tag/commit), simulation, puis dépôt .versions/<ref>/ + enregistrement lab. Le PIN suit la
// POLITIQUE du dépôt (sans PIN = autonome ; PIN = fenêtre ; interdiction = bouton désactivé).
function sftpPublishVersionModal(c, f, onDone) {
  const slug = f.slug || f.dir || "";
  const defRef = f.git_ref || "";
  const wlvl = sftpOpLevel(c, "write", "pin");
  openModal("Publier une version : " + (f.name || slug || "projet"), `<div class="field">
    <div class="callout">${ico("branch", 13)} <code>${esc(ownerRepoOf(f.git_url))}</code> <span class="muted">slug ${esc(slug)}</span></div>
    <label>Version à publier (tag, branche ou commit)</label>
    <input id="pv-ref" class="inp" value="${esc(defRef)}" placeholder="${esc(defRef || "réf liée au projet (défaut)")}" autocomplete="off" />
    <div style="display:flex;gap:8px;margin-top:8px"><button class="btn btn-ghost btn-sm" type="button" id="pv-sim">${ico("eye", 13)} Simuler</button></div>
    <div id="pv-plan" class="callout hidden" style="margin-top:8px"></div>
    <p class="sub">Déposée dans <code>.versions/&lt;ref&gt;/</code> puis enregistrée auprès de lab. La version courante (HEAD) reste à la racine du projet.${wlvl === "none" ? " Publication autonome (sans PIN) pour ce dépôt." : wlvl === "forbid" ? " Publication interdite par la politique de ce dépôt." : ""}</p>
    <div class="callout warn hidden" id="pv-err"></div>
  </div>`, async () => {
    const ref = el("pv-ref").value.trim();
    const run = async (pin) => {
      try {
        const res = await App().SFTPPublishVersion(c.name, slug, ref, pin || "");
        closeModal();
        toast("Version « " + res.ref + " » publiée" + (res.registered ? " et enregistrée" : ""), "ok");
        (onDone || (() => sftpRenderBody()))();
      } catch (e) {
        if (isLocked(e)) return handleLock();
        const box = el("pv-err"); if (box) { box.textContent = cleanErr(e); box.classList.remove("hidden"); }
        if (el("modal-ok")) el("modal-ok").disabled = false;
      }
    };
    if (wlvl === "none") return run("");
    closeModal();
    return pinConfirm(`Publier la version « ${ref || defRef || "liée"} » du projet « ${slug} » sur « ${c.name} »`, (pin) => run(pin));
  });
  if (el("modal-ok")) { el("modal-ok").textContent = wlvl === "forbid" ? "Interdit" : "Publier"; if (wlvl === "forbid") el("modal-ok").disabled = true; }
  const sim = el("pv-sim");
  if (sim) sim.onclick = async () => {
    const ref = el("pv-ref").value.trim();
    const box = el("pv-plan"); box.classList.remove("hidden"); box.innerHTML = `<span class="muted">Simulation…</span>`;
    try {
      const res = await App().SFTPPlanVersion(c.name, slug, ref);
      box.innerHTML = `Dossier <code>${esc(res.remote_dir)}</code> · <b>${res.deposited}</b> fichier(s)${res.is_current ? " · version courante (HEAD)" : ""} · commit <code>${esc((res.sha || "").slice(0, 12))}</code>`;
    } catch (e) {
      if (isLocked(e)) return handleLock();
      box.innerHTML = `<span style="color:var(--danger,#c0392b)">${esc(cleanErr(e))}</span>`;
    }
  };
}

// sftpRenderDetail : page d'un dossier — en-tête (dépôt git lié, actions), puis l'explorateur unique
// rooté sur CE dossier, avec suppression par ligne (PIN) et import/sync depuis l'en-tête.
async function sftpRenderDetail(c, dir) {
  const host = el("sftp-main"); if (!host) return;
  let p = { dir: dir, name: dir || "(racine)" };
  try {
    const m = await App().SFTPGitMapping(c.name);
    if (m && m.projects) { const hit = m.projects.find((x) => (x.dir || "") === dir); if (hit) p = hit; }
  } catch (e) { if (isLocked(e)) return handleLock(); }
  const linked = !!p.git_url;
  const vis = p.visibility === "public"
    ? `<span class="sfcard-vis pub">${ico("globe", 11)} publique</span>`
    : p.visibility === "private" ? `<span class="sfcard-vis">${ico("lock", 11)} privée</span>` : "";
  const gitLine = linked
    ? `<div class="sfd-git">${ico("branch", 13)} <code>${esc(ownerRepoOf(p.git_url))}</code> <span class="muted">@${esc(p.git_ref || "main")}</span>${p.known_instance ? ` <span class="smap-chip">${ico("link", 11)} ${esc(p.known_instance)}</span>` : ""}${p.last_git_sync ? ` <span class="smap-sync">${ico("clock", 11)} publié ${esc(sftpFmtSync(p.last_git_sync))}</span>` : ""}</div>`
    : `<div class="sfd-git free">${ico("link", 13)} <span class="muted">Dossier libre, non relié à un dépôt git</span></div>`;
  host.innerHTML = `<div class="sfd">
    <div class="sfd-top"><button class="btn btn-ghost btn-sm" id="sfd-back">${ico("chevronLeft", 14)} Tous les dossiers</button></div>
    <div class="sfd-head">
      <div class="sfd-ttl"><b>${esc(p.name || dir || "(racine)")}</b> <code>${esc(dir || "(racine)")}</code> ${vis}</div>
      <div class="sfd-acts">
        <button class="btn btn-primary btn-sm" id="sfd-deposit">${ico("upload", 13)} Déposer</button>
        ${linked ? `<button class="btn btn-ghost btn-sm" id="sfd-sync">${ico("upload", 13)} Sync git</button>` : ""}
        <span class="sfd-acts-nav">${linked ? `<button class="sflink" id="sfd-open">${ico("branch", 13)} Ouvrir le dépôt</button>` : ""}<button class="sflink" id="sfd-liaison">${ico("link", 13)} Liaison git</button></span>
      </div>
    </div>
    ${gitLine}
    <div class="callout sfd-note">${ico("info", 13)} Supprimer un élément le retire <b>du serveur en ligne</b> (geste explicite, sous PIN). Le dépôt, lui, n'efface jamais : il n'ajoute et ne met à jour que ce que vous publiez.</div>
    <div id="sfd-xp" class="sftp-xp"></div>
  </div>`;
  el("sfd-back").onclick = () => { sftpUI.view = "grid"; sftpUI.dir = null; sftpRenderBody(); };
  el("sfd-liaison").onclick = () => sftpLiaisonModal(c, p);

  const joinRel = (a, b) => [a, b].map((x) => (x || "").replace(/^\/+|\/+$/g, "")).filter(Boolean).join("/");
  const rootBase = joinRel(c.root_dir === "/" ? "" : (c.root_dir || ""), dir); // dossier, relatif à la racine du serveur
  const rootPrefix = "/" + rootBase; // chemin serveur de ce dossier (pour relativiser l'affichage)
  const toRel = (abs) => {
    let r = abs || "";
    if (rootPrefix !== "/" && r.indexOf(rootPrefix) === 0) r = r.slice(rootPrefix.length);
    return r.replace(/^\/+/, "");
  };
  const xp = mountExplorer(el("sfd-xp"), {
    root: p.name || dir || "racine",
    startPath: "",
    emptyText: "Dossier vide côté serveur.",
    load: async (sub) => {
      const es = (await App().SFTPList(c.name, joinRel(dir, sub))) || [];
      return es.map((e) => {
        const dd = new Date(e.mod_time);
        const date = (e.mod_time && !isNaN(dd.getTime()) && dd.getUTCFullYear() > 1) ? e.mod_time : "";
        return { name: e.name, path: toRel(e.path), type: e.is_dir ? "dir" : "file", size: e.is_dir ? 0 : e.size, date };
      });
    },
    rowActions: (e) => `<button class="icon-del" data-action="del" title="Supprimer « ${esc(e.name)} » du serveur" aria-label="Supprimer « ${esc(e.name)} » du serveur">${ICO_TRASH}</button>`,
    onAction: (e, act) => { if (act === "del") sftpDeleteFlow(c, joinRel(dir, e.path), e.type === "dir", () => xp.refresh()); },
  });
  el("sfd-deposit").onclick = () => sftpDepositModal(c, dir, () => xp.refresh());
  if (linked) {
    el("sfd-sync").onclick = () => sftpUpdateFolderModal(c, p, () => xp.refresh());
    el("sfd-open").onclick = () => openGitRepoFromWebDAV(p.git_url, p.known_instance);
  }
}

// sftpDeleteFlow : suppression EXPLICITE d'un fichier/dossier EN LIGNE (PIN). La fenêtre PIN affiche la
// cible en toutes lettres : c'est l'acte de confirmation ET l'autorisation (le dépôt, lui, reste additif).
function sftpDeleteFlow(c, relPath, isDir, onDone) {
  pinConfirm(`Supprimer en ligne ${isDir ? "le dossier" : "le fichier"} « ${relPath} » sur ${c.name}`, async (pin) => {
    try {
      await App().SFTPDelete(c.name, relPath, pin);
      toast(`${isDir ? "Dossier" : "Fichier"} supprimé du serveur`, "ok");
      if (onDone) onDone();
    } catch (e) {
      if (isLocked(e)) return handleLock();
      toast(cleanErr(e), "err");
    }
  });
}

// sftpLiaisonModal : la liaison dossier ↔ dépôt git vit côté lab.apcom (source de vérité du mapping).
// SituLab la LIT et propose « Sync git » ; pour la poser/changer, on ouvre le projet sur lab.apcom.
function sftpLiaisonModal(c, p) {
  const base = sftpBaseURL(c);
  const linked = !!p.git_url;
  const body = `<div class="field">
    ${linked
      ? `<p>Ce dossier est relié au dépôt git :</p>
         <div class="callout">${ico("branch", 14)} <code>${esc(p.git_url)}</code> <span class="muted">@${esc(p.git_ref || "main")}</span></div>
         <p class="sub">La liaison dossier ↔ dépôt git est gérée côté <b>lab.apcom</b> (source de vérité). Pour la modifier ou la retirer, ouvrez le projet sur lab.apcom ; SituLab relira le mapping au prochain affichage.</p>`
      : `<p>Ce dossier n'est <b>pas</b> relié à un dépôt git.</p>
         <p class="sub">La liaison se pose côté <b>lab.apcom</b> (source de vérité du mapping) : ouvrez le projet et renseignez son dépôt git source. SituLab la lira ensuite et proposera « Sync git ».</p>`}
  </div>`;
  openModal("Liaison git du dossier", body, () => { if (base) safeOpenURL(base); closeModal(); });
  const ok = el("modal-ok"); if (ok) ok.textContent = base ? "Ouvrir lab.apcom ↗" : "Fermer";
}

/* ======================= Déposer (modale : source → prévisualisation → PIN) ======================= */

// sftpDepositModal : fenêtre de dépôt pour une connexion. remoteRel = dossier de destination (relatif à
// la racine, prérempli depuis le dossier courant). onDone : rafraîchit l'affichage après dépôt.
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

/* ======================= Réglages ▸ « Connexions WebDAV » (liste + modales) ======================= */

// renderSettingsSFTP : liste et administre les connexions WebDAV dans les Réglages (v1.22), sur le modèle
// exact des connexions git et cloud (cartes + modales). L'exploration vit dans la vue « Dépôt WebDAV ».
async function renderSettingsSFTP() {
  const box = el("sc-sftp-list"); if (!box) return;
  let conns = [];
  try { conns = (await App().SFTPConns()) || []; } catch (e) { box.innerHTML = `<div class="callout warn">${esc(cleanErr(e))}</div>`; return; }
  state._settingsSFTP = conns;
  if (!conns.length) {
    box.innerHTML = `<div class="muted">Aucune connexion lab. Branchez-en une (URL + identifiant lab.apcom) pour publier vos maquettes HTML en ligne.</div>`;
    return;
  }
  box.innerHTML = conns.map((c) => {
    const web = sftpIsWeb(c);
    const kind = web ? connStatus("idle", "lab") : connStatus("idle", c.auth === "key" ? "clé SSH" : "mot de passe");
    const pill = c.default ? connStatus("ok", "défaut") : kind;
    const meta = web
      ? `${esc(c.user)} · ${esc(c.host)}`
      : `${esc(c.user)}@${esc(c.host)}:${c.port || 22} · racine ${esc(c.root_dir || "/")}`;
    return `<div class="conn-card">
      <div class="conn-left">${connLogo("sftp")}
        <div class="conn-main"><div class="conn-id"><b>${esc(c.name)}</b> ${pill}</div>
          <div class="conn-meta">${meta}</div></div></div>
      <div class="conn-acts"><button class="lnk" data-browse="${esc(c.name)}">Parcourir</button>${c.default ? "" : `<button class="lnk" data-default="${esc(c.name)}">Défaut</button>`}${web ? `<button class="lnk" data-pin="${esc(c.name)}" title="Choisir ce qui exige votre PIN pour ce dépôt (lecture, publication, réorganisation, suppression)">PIN</button>` : ""}<button class="lnk" data-edit="${esc(c.name)}">Modifier</button><button class="icon-del" data-del="${esc(c.name)}" title="Supprimer « ${esc(c.name)} »" aria-label="Supprimer « ${esc(c.name)} »">${ICO_TRASH}</button></div></div>`;
  }).join("");
  box.onclick = (ev) => {
    const br = ev.target.closest("[data-browse]"), df = ev.target.closest("[data-default]"), pn = ev.target.closest("[data-pin]"), ed = ev.target.closest("[data-edit]"), dl = ev.target.closest("[data-del]");
    const c = conns.find((x) => x.name === (br ? br.dataset.browse : df ? df.dataset.default : pn ? pn.dataset.pin : ed ? ed.dataset.edit : dl ? dl.dataset.del : ""));
    if (!c) return;
    if (br) { sftpUI.conn = c.name; sftpUI.view = "grid"; sftpUI.dir = null; return navTo("sftp"); }
    if (df) return App().SetDefaultSFTP(c.name).then(() => { toast("Défaut mis à jour", "ok"); renderSettingsSFTP(); }).catch((e) => toast(cleanErr(e), "err"));
    if (pn) return sftpPINModal(c, renderSettingsSFTP);
    if (ed) return editSFTPModal(c, renderSettings);
    if (dl) return removeSFTPFlow(c, renderSettings);
  };
}

// sftpOpLevel : niveau courant d'une action WebDAV (dépôt/suppression) pour une connexion, défaut sinon.
function sftpOpLevel(c, op, defv) {
  const lv = (c.pin_policy || {})[op + "_level"];
  return lv || defv;
}

// sftpPINModal : FENÊTRE uniquement — l'humain choisit ce qui exige son PIN pour un dépôt WebDAV. Même
// langage que les droits cloud : par CLASSE d'action, sans PIN | PIN requis | interdiction. Quatre classes
// (1.24.3) : Lecture (sans PIN par défaut — inspecter/manifeste en autonomie), Publication, Réorganisation
// et Suppression (PIN par défaut : ces gestes touchent le contenu en ligne). « Interdiction » mure la
// classe côté agent ; vous, en fenêtre, restez l'autorité.
function sftpPINModal(c, onDone) {
  const seg = (id, cur) => `<div class="seg sm seg3" id="${id}">` +
    [["none", "Sans PIN"], ["pin", "PIN requis"], ["forbid", "Interdiction"]]
      .map(([v, lbl]) => `<button data-v="${v}"${cur === v ? ' class="on"' : ""}>${lbl}</button>`).join("") + `</div>`;
  const r = sftpOpLevel(c, "read", "none"), w = sftpOpLevel(c, "write", "pin"),
    m = sftpOpLevel(c, "move", "pin"), d = sftpOpLevel(c, "delete", "pin");
  openModal("PIN de la connexion lab : " + c.name, `<div class="field">
    <label>Lecture (inspecter un fichier servi, manifeste d'un dossier)</label>${seg("sp-r", r)}
    <label>Publication (dépôt de fichiers, mise à jour git, version de maquette, écriture d'un fichier)</label>${seg("sp-w", w)}
    <label>Réorganisation (déplacer / renommer un fichier ou dossier)</label>${seg("sp-m", m)}
    <label>Suppression distante</label>${seg("sp-d", d)}
    <p class="sub">« Sans PIN » rend la classe autonome pour votre agent (dans une session déverrouillée). « Interdiction » la mure côté agent. Par défaut, la LECTURE est sans PIN (inspecter la dérive en autonomie, sans rien changer) ; publier, réorganiser et supprimer exigent le PIN (ces gestes touchent le contenu en ligne).</p>
    <div class="callout warn hidden" id="sp-warn">Avec « Sans PIN » en publication, réorganisation ou suppression, votre agent pourra modifier des maquettes EN LIGNE sans votre PIN.</div>
  </div>`, async () => {
    const pick = (id, def) => el(id).querySelector(".on")?.dataset.v || def;
    try {
      await App().SetSFTPPINPolicy(c.name, pick("sp-r", "none"), pick("sp-w", "pin"), pick("sp-m", "pin"), pick("sp-d", "pin"));
      closeModal();
      toast("Politique PIN enregistrée", "ok");
      (typeof onDone === "function" ? onDone : renderSettingsSFTP)();
    } catch (e) {
      toast(cleanErr(e), "err");
    }
  });
  el("modal-ok").textContent = "Enregistrer";
  const warn = () => {
    const on = ["sp-w", "sp-m", "sp-d"].some((id) => el(id).querySelector(".on")?.dataset.v === "none");
    el("sp-warn").classList.toggle("hidden", !on);
  };
  ["sp-r", "sp-w", "sp-m", "sp-d"].forEach((id) => {
    const s = el(id);
    s.querySelectorAll("button").forEach((b) => (b.onclick = () => { s.querySelectorAll("button").forEach((x) => x.classList.toggle("on", x === b)); warn(); }));
  });
  warn();
}

function removeSFTPFlow(c, onDone) {
  confirmDelete({
    title: `Supprimer la connexion lab « ${esc(c.name)} » ?`,
    lead: `La connexion <b>${esc(c.name)}</b> et son secret chiffré seront retirés de ce poste.`,
    items: ["La connexion et son mot de passe chiffré au trousseau", "Les dates de dernière publication git mémorisées pour ce dépôt"],
    safe: ["Les fichiers déjà déposés sur le serveur ne sont pas touchés", "Le serveur distant n'est pas modifié"],
    confirmLabel: "Supprimer la connexion",
    onConfirm: async () => { await App().RemoveSFTP(c.name); if (typeof invalidateSFTPHealth === "function") invalidateSFTPHealth(); if (typeof updateHealth === "function") updateHealth(); toast("Connexion lab supprimée", "ok"); (onDone || renderSettings)(); },
  });
}

// sftpConnFormBody : corps commun des modales d'ajout et de modification (un seul formulaire soigné).
// c : connexion existante (modification) ou null (ajout).
function sftpIsWeb(c) { return !!(c && (c.proto === "webdav" || /^https?:\/\//i.test(c.host || ""))); }

function sftpConnFormBody(c) {
  const legacySftp = c && !sftpIsWeb(c); // ancienne connexion SFTP (compat lecture) — WebDAV seul désormais
  return `<div class="field cc-connform">
    <label>Nom de la connexion</label>
    <input id="sf-name" class="inp" value="${c ? esc(c.name) : ""}" placeholder="ex. lab, vitrine HTML" autocomplete="off" ${c ? "disabled" : ""} />
    <label>URL du dépôt lab</label>
    <input id="sf-host" class="inp" value="${c ? esc(c.host) : ""}" placeholder="https://lab.apcom.app/dav/" autocomplete="off" />
    <label>Identifiant de dépôt</label>
    <input id="sf-user" class="inp" value="${c ? esc(c.user) : ""}" placeholder="identifiant nominatif (lab.apcom)" autocomplete="off" />
    <label>Mot de passe${c ? ` <span class="muted">(laisser vide pour garder l'actuel)</span>` : ""}</label>
    <input id="sf-pass" class="inp" type="password" placeholder="${c ? "••••••••" : ""}" autocomplete="off" />
    <p class="sub">${legacySftp ? "⚠ Connexion SFTP héritée : SituLab ne gère plus que les connexions lab (WebDAV sur HTTPS). Collez une URL de dépôt lab pour la migrer. " : ""}Transport WebDAV sur HTTPS : passe les VPN/pare-feu restrictifs (ProtonVPN), aucun port à ouvrir. Collez l'URL de dépôt fournie par lab.apcom (identifiant nominatif + votre mot de passe). Le secret est chiffré par votre PIN.</p>
    <div class="inline-error hidden" id="sf-err"></div>
  </div>`;
}

// addSFTPModal : connecter un nouveau dépôt WebDAV (teste la connexion HTTPS avant d'enregistrer).
function addSFTPModal(onDone) {
  const existing = (state._settingsSFTP || []).map((c) => (c.name || "").toLowerCase());
  openModal("Ajouter une connexion lab", sftpConnFormBody(null), async () => {
    const er = el("sf-err"); er.classList.add("hidden");
    const name = el("sf-name").value.trim(), host = el("sf-host").value.trim(), user = el("sf-user").value.trim();
    if (!name || !host || !user) { er.textContent = "Nom, URL du dépôt lab et identifiant sont requis."; er.classList.remove("hidden"); return; }
    if (!/^https?:\/\//i.test(host)) { er.textContent = "L'URL du dépôt lab doit commencer par https:// (ex. https://lab.apcom.app/dav/)."; er.classList.remove("hidden"); return; }
    if (existing.includes(name.toLowerCase())) { er.textContent = "Ce nom est déjà pris, choisissez-en un autre."; er.classList.remove("hidden"); return; }
    const secret = el("sf-pass").value;
    if (!secret) { er.textContent = "Saisissez le mot de passe de l'accès de dépôt."; er.classList.remove("hidden"); return; }
    const ok = el("modal-ok"); ok.disabled = true; ok.textContent = "Connexion…";
    try {
      await App().AddSFTP(name, host, 0, user, "password", "/", secret, "");
      if (typeof invalidateSFTPHealth === "function") invalidateSFTPHealth();
      if (typeof updateHealth === "function") updateHealth();
      closeModal(); toast("Connexion lab ajoutée", "ok"); (onDone || renderSettings)();
    } catch (e) {
      if (isLocked(e)) return handleLock();
      er.textContent = cleanErr(e); er.classList.remove("hidden");
      ok.disabled = false; ok.textContent = "Connecter";
    }
  });
  el("modal-ok").textContent = "Connecter";
}

// editSFTPModal : modifier une connexion WebDAV existante (nom stable). Secret/phrase vides = conservés.
function editSFTPModal(c, onDone) {
  openModal(`Modifier « ${esc(c.name)} »`, sftpConnFormBody(c), async () => {
    const er = el("sf-err"); er.classList.add("hidden");
    const host = el("sf-host").value.trim(), user = el("sf-user").value.trim();
    if (!host || !user) { er.textContent = "URL du dépôt lab et identifiant sont requis."; er.classList.remove("hidden"); return; }
    if (!/^https?:\/\//i.test(host)) { er.textContent = "L'URL du dépôt lab doit commencer par https://."; er.classList.remove("hidden"); return; }
    const secret = el("sf-pass").value; // vide = mot de passe actuel conservé
    const ok = el("modal-ok"); ok.disabled = true; ok.textContent = "Vérification…";
    try {
      await App().EditSFTP(c.name, host, 0, user, "password", "/", secret, "");
      if (typeof invalidateSFTPHealth === "function") invalidateSFTPHealth();
      if (typeof updateHealth === "function") updateHealth();
      closeModal(); toast("Connexion lab mise à jour", "ok"); (onDone || renderSettings)();
    } catch (e) {
      if (isLocked(e)) return handleLock();
      er.textContent = cleanErr(e); er.classList.remove("hidden");
      ok.disabled = false; ok.textContent = "Enregistrer";
    }
  });
  el("modal-ok").textContent = "Enregistrer";
}

/* ======================= Suivi VISUEL d'une publication (v1.22.9) =======================
 * Panneau flottant piloté par l'événement Wails "sftp:progress" (câblé dans installBackupProgress).
 * Montre CHAQUE étape d'un dépôt (clone/extraction git → connexion → fichier par fichier) et, à la fin,
 * le bilan — succès (créés/écrasés/ignorés) OU l'échec AVEC SA RAISON. Fini le « tourne sans rien dire ».
 */
function sftpProgEl() {
  let p = el("sftp-prog");
  if (p) return p;
  p = document.createElement("div");
  p.id = "sftp-prog";
  p.className = "sftp-prog hidden";
  p.innerHTML = `<div class="sp-head"><span class="sp-ico"></span><b class="sp-title"></b><button type="button" class="sp-x" aria-label="Fermer">×</button></div>
    <div class="sp-step"></div>
    <div class="sp-bar"><i></i></div>
    <div class="sp-file muted"></div>
    <div class="sp-counts muted"></div>`;
  document.body.appendChild(p);
  p.querySelector(".sp-x").onclick = () => p.classList.add("hidden");
  return p;
}

const SFTP_PHASE_LABEL = {
  clone: "Clonage du dépôt git…",
  export: "Extraction de l'arbre git…",
  connect: "Connexion au dépôt lab…",
  scan: "Analyse des fichiers…",
  upload: "Envoi des fichiers…",
};

let _sftpProgHide = null;

function sftpOnProgress(ev) {
  const p = sftpProgEl();
  if (_sftpProgHide) { clearTimeout(_sftpProgHide); _sftpProgHide = null; }
  p.classList.remove("hidden", "sp-ok", "sp-ko", "sp-run");
  const sim = ev.dry_run ? "Simulation — " : "";
  const bar = p.querySelector(".sp-bar"), barI = p.querySelector("i"), fileL = p.querySelector(".sp-file"), cnt = p.querySelector(".sp-counts");

  if (ev.phase === "done") {
    const counts = `${ev.created || 0} créé(s) · ${ev.overwritten || 0} écrasé(s) · ${ev.skipped || 0} ignoré(s)`;
    if (ev.ok) {
      p.classList.add("sp-ok");
      p.querySelector(".sp-title").textContent = sim ? "Simulation terminée" : "Publication réussie";
      p.querySelector(".sp-step").textContent = counts;
      fileL.textContent = ""; cnt.textContent = "";
      bar.style.display = "none";
      _sftpProgHide = setTimeout(() => p.classList.add("hidden"), 4200); // auto-escamotage sur succès
    } else {
      p.classList.add("sp-ko");
      p.querySelector(".sp-title").textContent = "Échec de la publication";
      // LA RAISON, enfin visible (ex. « git archive main a échoué : fatal: … »).
      p.querySelector(".sp-step").textContent = ev.err || "raison inconnue";
      fileL.textContent = ev.file ? "Dernier fichier : " + ev.file : "";
      cnt.textContent = counts;
      bar.style.display = "none";
    }
    return;
  }

  p.classList.add("sp-run");
  bar.style.display = "";
  p.querySelector(".sp-title").textContent = sim ? "Simulation d'une publication" : "Publication en cours";
  p.querySelector(".sp-step").textContent = sim + (ev.detail || SFTP_PHASE_LABEL[ev.phase] || "…");
  if (ev.phase === "upload" && ev.total > 0) {
    barI.style.width = Math.round((ev.index / ev.total) * 100) + "%";
    bar.classList.remove("sp-indet");
    fileL.textContent = `${ev.index}/${ev.total} · ${ev.file || ""}`;
    cnt.textContent = `${ev.created || 0} créé(s) · ${ev.overwritten || 0} écrasé(s) · ${ev.skipped || 0} ignoré(s)`;
  } else {
    bar.classList.add("sp-indet"); // étape sans décompte : jauge indéterminée
    barI.style.width = "100%";
    fileL.textContent = ""; cnt.textContent = "";
  }
}

/* ======================= Retours clients de maquette (1.22.16) =======================
 * Consulter/filtrer les retours d'un projet (par statut), répondre (commentaire dev) et changer leur
 * statut. L'écriture suit la POLITIQUE PIN du dépôt WebDAV (sans PIN autonome / PIN / interdiction),
 * comme le dépôt et la publication de version. La boucle « retour → correction → réponse + statut ».
 */

const RET_STATUS = [
  { k: "", label: "Tous", tone: "all" },
  { k: "nouveau", label: "Nouveau", tone: "new" },
  { k: "en_cours", label: "En cours", tone: "prog" },
  { k: "en_attente", label: "En attente", tone: "wait" },
  { k: "resolu", label: "Résolu", tone: "done" },
  { k: "abandonne", label: "Abandonné", tone: "drop" },
];

function retToneOf(status) {
  const s = (RET_STATUS.find((x) => x.k === status) || {}).tone;
  return s || "new";
}
function retLabelOf(status) {
  return (RET_STATUS.find((x) => x.k === status) || {}).label || status || "—";
}

// sftpOpenRetours : bascule la vue sur le suivi des retours d'un projet (slug).
function sftpOpenRetours(c, slug) {
  sftpUI.view = "retours"; sftpUI.retSlug = slug || ""; sftpUI.retStatus = ""; sftpUI.conn = c.name;
  sftpRenderBody();
}

// sftpRenderRetours : vue de suivi — sélecteur de projet (digest) + barre de compteurs + filtres de statut
// + liste des fils. Un clic sur un fil ouvre son détail (messages, captures, réponse, statut).
async function sftpRenderRetours(c) {
  const host = el("sftp-main"); if (!host) return;
  host.innerHTML = `<div class="sfd"><div class="sfd-top"><button class="btn btn-ghost btn-sm" id="ret-back">${ico("chevronLeft", 14)} Tous les dossiers</button></div><div id="ret-body"><div class="skeleton"></div></div></div>`;
  el("ret-back").onclick = () => { sftpUI.view = "grid"; sftpRenderBody(); };
  const body = el("ret-body");
  let digest = null;
  try { digest = await App().RetoursDigest(c.name); }
  catch (e) { if (isLocked(e)) return handleLock(); body.innerHTML = `<div class="callout warn">${esc(cleanErr(e))}</div>`; return; }
  if (!digest || !digest.supported) {
    body.innerHTML = blankslate(ico("chat", 28), "Pas de retours", (digest && digest.note) ? esc(digest.note) : "Ce serveur n'expose pas de module de retours.");
    return;
  }
  const projects = digest.projects || [];
  if (!projects.length) {
    body.innerHTML = blankslate(ico("chat", 28), "Aucun retour", "Aucun projet ne porte de retour pour l'instant.");
    return;
  }
  if (!projects.some((p) => p.slug === sftpUI.retSlug)) sftpUI.retSlug = projects[0].slug;
  const proj = projects.find((p) => p.slug === sftpUI.retSlug) || projects[0];

  // Sélecteur de projet (si plusieurs), chaque puce portant son nombre de nouveaux.
  const picker = projects.length > 1
    ? `<div class="ret-projbar">${projects.map((p) => {
        const n = (p.counts || {}).nouveau || 0;
        return `<button class="ret-proj${p.slug === proj.slug ? " on" : ""}" data-proj="${esc(p.slug)}">${esc(p.name || p.slug)}${n ? `<span class="ret-proj-n">${n}</span>` : ""}</button>`;
      }).join("")}</div>`
    : "";
  const k = proj.counts || {};
  const metrics = `<div class="ret-metrics">
      <div class="ret-metric big"><span class="ret-m-n">${k.ouverts || 0}</span><span class="ret-m-l">ouvert${(k.ouverts || 0) > 1 ? "s" : ""}</span></div>
      <div class="ret-metric new"><span class="ret-m-n">${k.nouveau || 0}</span><span class="ret-m-l">nouveau</span></div>
      <div class="ret-metric prog"><span class="ret-m-n">${k.en_cours || 0}</span><span class="ret-m-l">en cours</span></div>
      <div class="ret-metric wait"><span class="ret-m-n">${k.en_attente || 0}</span><span class="ret-m-l">en attente</span></div>
      <div class="ret-metric done"><span class="ret-m-n">${k.resolu || 0}</span><span class="ret-m-l">résolu</span></div>
      <div class="ret-metric drop"><span class="ret-m-n">${k.abandonne || 0}</span><span class="ret-m-l">abandonné</span></div>
    </div>`;
  const filters = `<div class="seg ret-filters" role="group" aria-label="Filtrer par statut">${RET_STATUS.map((s) => {
      const n = s.k === "" ? (k.total || 0) : (k[s.k] || 0);
      return `<button data-rs="${s.k}" class="rs-${s.tone}${s.k === sftpUI.retStatus ? " on" : ""}">${s.label}${n ? ` <span class="rs-n">${n}</span>` : ""}</button>`;
    }).join("")}</div>`;
  body.innerHTML = `<div class="ret-head"><div class="ret-ttl">${ico("chat", 18)} <b>Retours</b> <span class="muted">${esc(proj.name || proj.slug)}</span></div>
      ${proj.retours_url ? `<button class="btn btn-ghost btn-sm" data-openurl="${esc(proj.retours_url)}">${ico("globe", 13)} Ouvrir en ligne ↗</button>` : ""}</div>
    ${picker}${metrics}${filters}<div id="ret-list"><div class="skeleton"></div></div>`;
  body.querySelectorAll("[data-proj]").forEach((b) => b.onclick = () => { sftpUI.retSlug = b.dataset.proj; sftpUI.retStatus = ""; sftpRenderRetours(c); });
  body.querySelectorAll("[data-rs]").forEach((b) => b.onclick = () => { sftpUI.retStatus = b.dataset.rs; sftpRetoursList(c, proj.slug); });
  const ou = body.querySelector("[data-openurl]"); if (ou) ou.onclick = () => safeOpenURL(ou.dataset.openurl);
  sftpRetoursList(c, proj.slug);
}

// sftpRetoursList : charge et peint la liste des fils du projet selon le filtre de statut courant.
async function sftpRetoursList(c, slug) {
  const list = el("ret-list"); if (!list) return;
  list.innerHTML = `<div class="skeleton"></div>`;
  let res = null;
  try { res = await App().RetoursThreads(c.name, slug, sftpUI.retStatus, ""); }
  catch (e) { if (isLocked(e)) return handleLock(); list.innerHTML = `<div class="callout warn">${esc(cleanErr(e))}</div>`; return; }
  const threads = (res && res.threads) || [];
  if (!threads.length) {
    list.innerHTML = `<div class="ret-empty">${ico("check", 20)} Aucun retour${sftpUI.retStatus ? ` « ${retLabelOf(sftpUI.retStatus)} »` : ""} pour ce projet.</div>`;
    return;
  }
  list.innerHTML = threads.map(sftpRetourCard).join("");
  list.querySelectorAll("[data-thread]").forEach((el2) => el2.onclick = () => sftpRenderRetourThread(c, slug, el2.dataset.thread));
}

// sftpRetourCard : carte résumé d'un fil (sujet, ancrage page/version, auteur, nb msg, statut).
function sftpRetourCard(t) {
  const ver = t.version_tag || t.version_ref || "";
  const last = t.updated_at || t.created_at || "";
  return `<article class="ret-card tone-${retToneOf(t.status)}" data-thread="${esc(String(t.id))}" tabindex="0">
    <header class="ret-card-h"><span class="ret-card-sub">${esc(t.subject || "(sans sujet)")}</span>
      <span class="ret-badge ${retToneOf(t.status)}">${esc(t.status_label || retLabelOf(t.status))}</span></header>
    <div class="ret-card-meta">
      ${t.page_path ? `<code class="ret-page">${esc(t.page_path)}</code>` : ""}
      ${ver ? `<code class="ret-ver">${esc(ver)}${t.version_current ? " ●" : ""}</code>` : ""}
    </div>
    <div class="ret-card-foot muted">${esc(t.author_name || "—")} · ${t.messages_count || (t.messages ? t.messages.length : 0)} msg${last ? ` · ${esc(sftpFmtSync(last))}` : ""}</div>
  </article>`;
}

// sftpRenderRetourThread : détail d'un fil — messages (+ captures), réponse (commentaire dev) et actions
// de statut. L'écriture suit la politique PIN du dépôt. Capture chargée à la demande (data URL, via le cœur).
async function sftpRenderRetourThread(c, slug, id) {
  const list = el("ret-list"); if (!list) return;
  list.innerHTML = `<div class="skeleton"></div>`;
  let t = null;
  try { t = await App().RetourThread(c.name, id); }
  catch (e) { if (isLocked(e)) return handleLock(); list.innerHTML = `<div class="callout warn">${esc(cleanErr(e))}</div>`; return; }
  const ver = t.version_tag || t.version_ref || "";
  const msgs = (t.messages || []).map((m, i) => `<div class="ret-msg ${m.author_kind === "agent" ? "me" : ""}">
      <div class="ret-msg-h"><b>${esc(m.author_name || "—")}</b> <span class="ret-kind">${esc(m.author_kind || "")}</span> <span class="muted">${esc(sftpFmtSync(m.created_at))}</span></div>
      <div class="ret-msg-body">${esc(m.body || "").replace(/\n/g, "<br>")}</div>
      ${m.image ? `<button class="ret-shot" data-shot="${esc(String(m.id))}" data-i="${i}">${ico("eye", 12)} Voir la capture</button><div class="ret-shot-wrap hidden" id="ret-shot-${i}"></div>` : ""}
    </div>`).join("");
  const wlvl = sftpOpLevel(c, "write", "pin");
  const canWrite = wlvl !== "forbid";
  const composer = canWrite
    ? `<div class="ret-reply">
        <textarea id="ret-reply-body" class="inp ret-ta" rows="3" placeholder="Réponse dev… (Entrée pour une nouvelle ligne)"></textarea>
        <div class="ret-reply-acts">
          <button class="btn btn-primary btn-sm" id="ret-send">${ico("upload", 12)} Répondre</button>
          <button class="btn btn-ghost btn-sm" id="ret-send-resolve">${ico("check", 12)} Répondre et résoudre</button>
        </div></div>`
    : `<div class="callout">${ico("lock", 13)} La réponse aux retours est interdite par la politique de ce dépôt.</div>`;
  const statusActs = canWrite
    ? `<div class="ret-statusacts"><span class="muted">Statut :</span>
        ${["en_cours", "en_attente", "resolu", "abandonne"].map((s) => `<button class="btn btn-ghost btn-sm" data-setstatus="${s}"${t.status === s ? " disabled" : ""}>${retLabelOf(s)}</button>`).join("")}</div>`
    : "";
  list.innerHTML = `<div class="ret-thread">
    <div class="ret-thread-top"><button class="btn btn-ghost btn-sm" id="ret-tback">${ico("chevronLeft", 13)} Retour à la liste</button>
      <span class="ret-badge ${retToneOf(t.status)}">${esc(t.status_label || retLabelOf(t.status))}</span></div>
    <h3 class="ret-thread-ttl">${esc(t.subject || "(sans sujet)")}</h3>
    <div class="ret-thread-anchor">${t.page_path ? `<code>${esc(t.page_path)}</code>` : ""}${ver ? ` <code>${esc(ver)}${t.version_current ? " ● courante" : ""}</code>` : ""}${t.author_name ? ` <span class="muted">· ouvert par ${esc(t.author_name)}</span>` : ""}</div>
    <div class="ret-msgs">${msgs || `<div class="muted">Aucun message.</div>`}</div>
    ${statusActs}${composer}
    <div class="inline-error hidden" id="ret-err"></div>
  </div>`;
  el("ret-tback").onclick = () => sftpRetoursList(c, slug);
  list.querySelectorAll("[data-shot]").forEach((b) => b.onclick = async () => {
    const wrap = el("ret-shot-" + b.dataset.i); if (!wrap) return;
    if (!wrap.classList.contains("hidden")) { wrap.classList.add("hidden"); return; }
    wrap.classList.remove("hidden"); wrap.innerHTML = `<span class="muted">Chargement…</span>`;
    try { const url = await App().RetourImageDataURL(c.name, b.dataset.shot); wrap.innerHTML = `<img class="ret-img" src="${url}" alt="capture du retour">`; }
    catch (e) { wrap.innerHTML = `<span class="inline-error">${esc(cleanErr(e))}</span>`; }
  });
  const fail = (e) => { if (isLocked(e)) return handleLock(); const box = el("ret-err"); if (box) { box.textContent = cleanErr(e); box.classList.remove("hidden"); } };
  // Changer le statut.
  list.querySelectorAll("[data-setstatus]").forEach((b) => b.onclick = () => sftpRetourWrite(c, wlvl,
    `Passer le retour « ${t.subject || id} » à « ${retLabelOf(b.dataset.setstatus)} »`,
    (pin) => App().RetourSetStatus(c.name, id, b.dataset.setstatus, "", pin),
    () => { toast("Statut mis à jour", "ok"); sftpRenderRetourThread(c, slug, id); }, fail));
  // Répondre (+ éventuellement résoudre).
  const send = (resolve) => {
    const bodyEl = el("ret-reply-body"); const txt = bodyEl ? bodyEl.value.trim() : "";
    if (!txt) { fail(new Error("Le commentaire ne peut pas être vide.")); return; }
    sftpRetourWrite(c, wlvl, `Répondre au retour « ${t.subject || id} »${resolve ? " et le résoudre" : ""}`,
      (pin) => App().RetourReply(c.name, id, txt, resolve ? "resolu" : "", "", "", pin),
      () => { toast(resolve ? "Réponse publiée, retour résolu" : "Réponse publiée", "ok"); sftpRenderRetourThread(c, slug, id); }, fail);
  };
  if (el("ret-send")) el("ret-send").onclick = () => send(false);
  if (el("ret-send-resolve")) el("ret-send-resolve").onclick = () => send(true);
}

// sftpRetourWrite : exécute une écriture de retour selon la politique PIN du dépôt — « sans PIN » autonome,
// « PIN » via la fenêtre de confirmation, « interdiction » bloquée en amont (boutons absents).
function sftpRetourWrite(c, wlvl, reason, run, onOk, onErr) {
  const go = async (pin) => { try { await run(pin || ""); onOk(); } catch (e) { onErr(e); } };
  if (wlvl === "forbid") { onErr(new Error("Action interdite par la politique de ce dépôt.")); return; }
  if (wlvl === "none") return go("");
  pinConfirm(reason, (pin) => go(pin));
}
