/* ---------------- Dialogue avec le navigateur (1.26) ----------------
 * Réglages › Navigateur : la règle, les navigateurs appairés, les pages reçues. Adresses web d'un projet.
 * Les noms de profil, de navigateur et de page viennent de l'extérieur : toujours passés par esc().
 */
const NAV_POLICIES = [["toujours", "Toujours"], ["deverrouille", "Uniquement quand SituLab est déverrouillé"], ["jamais", "Jamais"]];

function navPanelHTML() {
  return `<section class="set-sec set-panel" data-panel="nav"><div class="set-sec-h">${ico("globe", 15)} Navigateur</div>
      <div class="set-sec-d">L'extension SituLab relie votre navigateur à vos agents : ils peuvent <b>demander</b> à voir une page, et vous répondez dans le navigateur. Vous pouvez aussi leur envoyer une page vous-même. Ils lisent, ils n'agissent jamais dans une page.</div>
      <div id="nav-panel"><div class="skeleton"></div></div>
    </section>`;
}

function navWhen(iso) {
  const u = Date.parse(iso) / 1000;
  return u > 0 ? fmtPurgeDate(u, true) : "";
}

function navBrowserHTML(b, here) {
  const last = b.connected ? "" : navWhen(b.last_link);
  const meta = [b.browser + (b.browser_version ? " " + b.browser_version : ""), b.extension ? "extension " + b.extension : "",
    "appairé le " + navWhen(b.paired_at), last ? "dernière liaison le " + last : ""].filter(Boolean).join(" · ");
  return `<div class="conn-card"><div class="conn-left"><span class="conn-logo">${ico("globe", 20)}</span>
      <div class="conn-main"><div class="conn-id"><b>${esc(b.name)}</b> ${b.connected ? connStatus("ok", "Relié") : connStatus("warn", "Absent")}</div>
        <div class="conn-meta">${esc(meta)}</div></div></div>
    <div class="conn-acts">${here ? `<button type="button" class="lnk danger" data-navrevoke="${esc(b.id)}">Révoquer</button>` : ""}</div></div>`;
}

function navShareHTML(s, here) {
  const meta = [s.content === "diagnostic" ? "diagnostic" : "vue", s.image ? "avec image" : "sans image", navWhen(s.received_at), s.browser,
    s.read_by && s.read_by.length ? "lu par " + s.read_by.join(", ") : "pas encore lu"].filter(Boolean).join(" · ");
  return `<div class="conn-card"><div class="conn-left"><div class="conn-main"><div class="conn-id"><b>${esc(s.title || s.url)}</b></div>
        <div class="conn-meta">${esc(s.url)}</div><div class="conn-meta">${esc(meta)}</div></div></div>
    <div class="conn-acts">${here ? `<button type="button" class="lnk danger" data-navdrop="${esc(s.id)}">Effacer</button>` : ""}</div></div>`;
}

async function renderNavPanel() {
  if (!el("nav-panel")) return;
  let v, err;
  try { v = await App().NavState(); } catch (e) { err = e; }
  const box = el("nav-panel"); if (!box) return; // l'écran a changé pendant la lecture
  if (err) { box.innerHTML = surfaceError("État du navigateur indisponible", cleanErr(err), renderNavPanel); return; }
  const browsers = v.browsers || [], shared = v.shared || [];
  box.innerHTML = `
    ${v.here ? "" : `<div class="callout">Une autre fenêtre SituLab tient la liaison avec le navigateur. Les réglages se font dans celle-là.</div>`}
    ${v.notice ? `<div class="callout warn">${esc(v.notice)}</div>` : ""}
    <div class="set-row nav-rule"><div class="set-row-l">Autoriser les agents à dialoguer avec le navigateur <small>${v.open ? "dialogue ouvert" : v.policy === "jamais" ? "dialogue fermé" : "dialogue fermé tant que SituLab est verrouillé"}</small></div>
      <div class="set-row-c"><select id="nav-policy" class="select" aria-label="Autoriser les agents à dialoguer avec le navigateur" ${v.here ? "" : "disabled"}>
        ${NAV_POLICIES.map(([k, l]) => `<option value="${k}"${k === v.policy ? " selected" : ""}>${l}</option>`).join("")}</select></div></div>
    <div class="navb-h">Navigateurs appairés</div>
    ${browsers.length ? browsers.map((b) => navBrowserHTML(b, v.here)).join("") : `<div class="set-note">Aucun navigateur appairé.</div>`}
    <div class="navb-h">Partages reçus${v.here && shared.length > 1 ? ` <button type="button" class="lnk danger" data-navdrop="">Tout effacer</button>` : ""}</div>
    ${shared.length ? shared.map((s) => navShareHTML(s, v.here)).join("")
      : `<div class="set-note">${v.shares ? `${fmtCount(v.shares, "page gardée, lisible", "pages gardées, lisibles")} une fois le dialogue ouvert${v.here ? "" : ", dans l'autre fenêtre"}.` : "Aucune page reçue."}</div>`}
    <div class="set-note">Les pages reçues restent en mémoire 24 heures au plus, et disparaissent à la fermeture de SituLab.</div>
    <div class="navb-h">Ajouter un navigateur</div>
    <ol class="nav-steps">
      <li>Dans Grand-Désert ou Chromium, ouvrez la page <code>chrome://extensions</code> et activez le <b>mode développeur</b>.</li>
      <li>« Charger l'extension non empaquetée », puis choisissez le dossier de l'extension SituLab.</li>
      <li>Ouvrez le panneau de l'extension et cliquez <b>« Appairer ce navigateur »</b>.</li>
      <li>SituLab affiche un code : comparez-le à celui de l'extension, puis entrez votre PIN.</li>
    </ol>
    <div class="set-note">Vos choix par page et par domaine se trouvent dans l'extension.</div>`;
  el("nav-policy").onchange = (e) => navSetPolicy(e.target.value, v.policy);
  box.onclick = (ev) => {
    const rv = ev.target.closest("[data-navrevoke]"), dr = ev.target.closest("[data-navdrop]");
    if (rv) navRevoke(browsers.find((b) => b.id === rv.dataset.navrevoke));
    if (dr) navDrop(dr.dataset.navdrop);
  };
}

async function navSetPolicy(policy, before) {
  if (policy !== "toujours") {
    try { await App().SetNavPolicy(policy, ""); toast("Réglage enregistré", "ok"); }
    catch (e) { toast(cleanErr(e), "err"); }
    return renderNavPanel();
  }
  let ci;
  openModal("Dialogue toujours ouvert", `<div class="field">
    <div class="callout warn"><b>Même session verrouillée</b>, vos agents pourront demander des pages et lire celles que vous leur avez envoyées. Les domaines déjà autorisés dans l'extension répondront sans vous interroger, y compris en votre absence.</div>
    <label>Votre PIN SituLab</label><div id="nav-pin"></div>
    <div id="nav-pin-err" class="inline-error hidden"></div></div>`, async () => {
    const er = el("nav-pin-err");
    try { await App().SetNavPolicy(policy, ci.read()); closeModal(); toast("Réglage enregistré", "ok"); }
    catch (e) { er.textContent = cleanErr(e); er.classList.remove("hidden"); ci.clear(); return; }
    renderNavPanel();
  });
  ci = codeInput(el("nav-pin"), true, () => modalOk(), true);
  modalCancel = () => { const s = el("nav-policy"); if (s) s.value = before; closeModal(); };
}

function navRevoke(b) {
  if (!b) return;
  confirmDelete({
    title: "Révoquer ce navigateur", lead: `<b>${esc(b.name)}</b> ne pourra plus dialoguer avec SituLab, dès maintenant.`,
    items: ["son appairage"], safe: ["les pages déjà reçues", "les choix enregistrés dans l'extension"],
    onConfirm: async () => { await App().RevokeBrowser(b.id); toast("Navigateur révoqué", "ok"); renderNavPanel(); },
  });
  el("modal-ok").textContent = "Révoquer";
}

async function navDrop(id) {
  try { await App().DropShare(id); toast(id ? "Partage effacé" : "Partages effacés", "ok"); }
  catch (e) { toast(cleanErr(e), "err"); }
  renderNavPanel();
}

// navPairHTML : ce que l'utilisateur vérifie avant d'appairer un navigateur (fenêtre PIN).
function navPairHTML(d) {
  const code = String(d.code || "");
  return `<div class="navpair-code" aria-label="Code ${esc(code.split("").join(" "))}">${esc(code.slice(0, 3))} ${esc(code.slice(3))}</div>
    <p class="sub">Comparez ce code à celui de l'extension. <b>S'ils diffèrent, refusez.</b></p>
    <dl class="navpair-id"><dt>Profil</dt><dd>${esc(d.profile)}</dd><dt>Navigateur</dt><dd>${esc(d.browser)}</dd><dt>Extension</dt><dd>${esc(d.extension)}</dd></dl>
    ${d.replaces ? `<div class="callout warn">Ce profil est déjà appairé avec une autre clé. L'accepter remplace l'ancien appairage.</div>` : ""}`;
}

/* --- Pastille « Web », à côté de Git, Cloud et Lab --- */

// navShown : le module « Navigateur » est affiché (Réglages, Modules). Il ne décide que de l'affichage.
const navShown = () => (state.modules || {}).nav !== false;

// navHealth décrit la pastille ; null : rien à montrer. Rouge seulement pour une panne constatée : un
// navigateur fermé et une extension arrêtée ne se distinguent pas, et fermer son navigateur n'est pas une panne.
function navHealth(v) {
  if (!navShown() || !v || v.policy === "jamais") return null;
  const list = v.browsers || [];
  const on = list.filter((b) => b.connected), off = list.filter((b) => !b.connected);
  const names = (l) => l.map((b) => b.name).join(", ");
  if (v.notice) return { tone: "red", label: "Web ✗", title: v.notice };
  if (list.length && !v.open) return { tone: "idle", label: "Web ⏳", title: "Déverrouillez pour rouvrir le dialogue avec le navigateur" };
  if (on.length) return { tone: "green", label: "Web ✓", title: "Navigateur relié : " + names(on) + (off.length ? ". Absent : " + names(off) : "") };
  if (v.waiting) return { tone: "orange", label: "Web : à appairer", title: "L'extension SituLab attend d'être appairée : cliquez « Appairer ce navigateur » dans l'extension" };
  if (list.length) return { tone: "idle", label: "Web : absent", title: "Navigateur fermé ou extension arrêtée : " + names(off) };
  return null;
}

// navPromptLine : la ligne « navigateur » des messages « Dire bonjour ». Elle nomme et donne la route ; le mode
// d'emploi est dans la fiche et dans l'aide. Vide si rien n'est appairé, si le dialogue est fermé ou le module masqué.
function navPromptLine(kind, v) {
  const list = (v && v.browsers) || [];
  if (!navShown() || !list.length || v.policy === "jamais") return "";
  const s = list.length > 1 ? "s" : "";
  return `Navigateur${s} appairé${s} : ${list.map((b) => `${b.name} (${b.browser})`).join(", ")}. Tu peux me demander une page : ` +
    (kind === "mcp" ? "outils nav_status, puis nav_page." : "« situlab nav status », puis « situlab nav --help ».");
}

// navDiag décrit la ligne « Navigateur » du diagnostic.
function navDiag(v) {
  const list = v.browsers || [], on = list.filter((b) => b.connected);
  const names = (l) => l.map((b) => b.name).join(", ");
  if (v.notice) return { state: "warn", text: v.notice };
  if (v.policy === "jamais") return { state: "info", text: "Dialogue désactivé." };
  if (list.length && !v.open) return { state: "info", text: "Dialogue fermé tant que SituLab est verrouillé." };
  if (on.length) return { state: "ok", text: "Relié : " + names(on) + (list.length > on.length ? `. ${fmtCount(list.length - on.length, "autre appairé, absent", "autres appairés, absents")}.` : ".") };
  if (v.waiting) return { state: "warn", text: "L'extension SituLab attend d'être appairée : cliquez « Appairer ce navigateur » dans l'extension." };
  if (list.length) return { state: "info", text: "Appairé, mais absent (navigateur fermé ou extension arrêtée) : " + names(list) + "." };
  return { state: "info", text: "Aucun navigateur appairé." };
}

function navPillHTML(h) {
  return h ? `<button class="hpill ${h.tone}" id="hp-nav" title="${esc(h.title)}"><span class="hp-dot"></span>${esc(h.label)}</button>` : "";
}

let navPillSeq = 0;
// paintNavPill remet la pastille à jour, seule : aucun test réseau, les autres ne clignotent pas.
async function paintNavPill() {
  const seq = ++navPillSeq;
  let h = null;
  try { h = navHealth(await App().NavState()); } catch (e) {}
  const box = el("health");
  if (!box || seq !== navPillSeq) return;
  state._navPill = navPillHTML(h);
  const old = el("hp-nav");
  if (old) old.remove();
  if (!h) return;
  const next = el("hp-pair"); // l'alerte « à appairer » des dépôts reste en dernier
  if (next) next.insertAdjacentHTML("beforebegin", state._navPill);
  else box.insertAdjacentHTML("beforeend", state._navPill);
  el("hp-nav").onclick = () => healthReconnect("nav", h.tone);
}

// navChanged : le dialogue avec le navigateur a changé (évènement « nav:changed »).
function navChanged() {
  renderNavPanel();
  paintNavPill();
  if (el("diag-nav") && state.refreshNavDiag) state.refreshNavDiag();
  if (el("mini-conn")) miniHealth();
}

// resumeAfterPairing : l'appairage n'ouvre pas la session. S'il a pris la main au démarrage, l'écran reste à faire.
function resumeAfterPairing() {
  if (el("app").classList.contains("hidden") && el("onboarding").classList.contains("hidden")) location.reload();
}

/* --- Adresses web d'un projet --- */

// renderWebOriginsBar : ligne « Adresses web » de la fiche projet.
async function renderWebOriginsBar(name) {
  if (!navShown()) return;
  let cur;
  try { cur = (((await App().ProjectsLight()) || []).find((p) => p.name === name) || {}).web_origins || []; } catch (_) { return; }
  const host = el("proj-weborigins"); if (!host) return;
  host.innerHTML = `<div class="weborig"><span class="weborig-t">${ico("globe", 15)} Adresses web</span>
    <span class="weborig-l">${cur.length ? cur.map((o) => `<code>${esc(o)}</code>`).join(" ") : `<span class="muted">aucune : l'extension ne reconnaît pas encore les pages de ce projet</span>`}</span>
    <button type="button" class="lnk" id="weborig-edit">${cur.length ? "Modifier" : "Ajouter"}</button></div>`;
  el("weborig-edit").onclick = () => webOriginsModal(name, cur, () => renderWebOriginsBar(name));
}

function webOriginsModal(name, cur, onDone) {
  openModal(`Adresses web de « ${name} »`, `<div class="field">
    <p class="sub">Une adresse par ligne, par exemple <code>https://exemple.ch</code>. Quand vous partagez une page de ce site, l'extension montre son dépôt et son spoke.</p>
    <textarea id="web-origins" rows="4" spellcheck="false" placeholder="https://exemple.ch">${esc((cur || []).join("\n"))}</textarea>
    <div id="web-origins-err" class="inline-error hidden"></div></div>`, async () => {
    const er = el("web-origins-err");
    try {
      await App().SetProjectOrigins(name, el("web-origins").value.split(/\s+/).filter(Boolean));
      closeModal(); toast("Adresses web enregistrées", "ok"); if (onDone) onDone();
    } catch (e) {
      if (isLocked(e)) return handleLock();
      er.textContent = cleanErr(e); er.classList.remove("hidden");
    }
  });
}
