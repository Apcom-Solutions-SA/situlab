// Utilitaire RÉSIDENT (1.22.13) — barre de titre maison + mini-vue popover.
// La fenêtre est sans cadre OS : cette barre porte le déplacement et les boutons de fenêtre. La MÊME
// fenêtre morphe entre « plein » (l'app complète) et « mini » (popover collé au picto : déverrouillage
// PIN puis mini tableau de bord). Les bascules natives (taille/position/always-on-top, picto) vivent
// côté Go ; ici, l'habillage et le contenu. N'appelle que le pont (window.go / window.runtime).

// miniShownAt : instant de la dernière ouverture du popover. Sert à ignorer le bref « blur » transitoire
// que Windows émet à l'apparition d'une fenêtre always-on-top (sinon le popover se replie aussitôt, bug
// visible surtout en mode déverrouillé où aucun champ ne capte le focus).
let miniShownAt = 0;

// applyWindowMode : reçoit le mode courant depuis Go (événement "window:mode" ou App().WindowMode()).
function applyWindowMode(mode) {
  const wasMini = document.body.classList.contains("mini");
  document.body.classList.toggle("mini", mode === "mini");
  if (mode === "mini") {
    miniShownAt = Date.now();
    renderMini();
    if (!wasMini) { try { App().FocusWindow(); } catch (_) {} try { window.focus(); } catch (_) {} }
  }
}

// updateLockPill : reflète l'état de session dans la barre de titre (pastille).
// updateLockPill : contrôle UNIQUE verrouiller/déverrouiller dans la barre de titre — il fusionne l'état
// (pastille) et l'action (cadenas). Déverrouillé : cadenas ouvert, vert, cliquable pour verrouiller.
// Verrouillé : cadenas fermé, non cliquable (la saisie du PIN est dans la vue elle-même).
async function updateLockPill(unlocked) {
  const pill = el("tb-lock");
  if (!pill) return;
  if (unlocked === undefined) {
    try { unlocked = await App().Unlocked(); } catch (_) { unlocked = false; }
  }
  unlocked = !!unlocked;
  pill.classList.toggle("on", unlocked);
  // Libellé = l'ACTION quand c'est cliquable (bouton), l'ÉTAT quand c'est inerte — pour ne pas se lire
  // comme un badge de statut de connexion.
  pill.innerHTML = `${ico(unlocked ? "unlock" : "lock", 13)}<span>${unlocked ? "Verrouiller" : "Verrouillé"}</span>`;
  pill.title = unlocked ? "Verrouiller la session" : "Session verrouillée";
  pill.disabled = !unlocked;
  pill.onclick = unlocked ? async () => {
    try { await App().Lock(); } catch (_) {}
    updateLockPill(false);
    try { renderMini(); } catch (_) {}
  } : null;
}

// enterFullAt : agrandit la fenêtre complète, puis (optionnel) y navigue / ouvre un dépôt.
async function enterFullAt(fn) {
  try { await App().EnterFull(); } catch (_) {}
  try { if (fn) fn(); } catch (_) {}
}

// miniHealth : tableau de bord des STATUTS de connexion (git / cloud / WebDAV), réutilise exactement la
// logique des pastilles de l'app (healthTone/healthLabel + caches). Un clic agrandit sur le bon réglage.
async function miniHealth() {
  const box = el("mini-conn");
  if (!box) return;
  let insts = state.instances;
  if (!insts || !insts.length) { try { insts = await App().GetInstances(); } catch (_) { insts = []; } }
  const disc = state.disconnected || [];
  const gitTotal = (insts || []).length, gitBad = (insts || []).filter((i) => disc.includes(i.name)).length;
  const gitTone = healthTone(gitBad, gitTotal);

  let cloudTone = "none", cloudBad = 0, cloudTotal = 0;
  try { const h = await cloudHealthCached(); cloudTotal = (h || []).length; cloudBad = (h || []).filter((c) => !c.ok).length; cloudTone = healthTone(cloudBad, cloudTotal); }
  catch (e) { cloudTone = "idle"; }

  let sfTone = "none", sfBad = 0, sfTotal = 0;
  try { const h = await sftpHealthCached(); sfTotal = (h || []).length; sfBad = (h || []).filter((c) => !c.ok).length; sfTone = healthTone(sfBad, sfTotal); }
  catch (e) { sfTone = "idle"; }

  let web = null;
  try { web = navHealth(await App().NavState()); } catch (e) {}

  const pill = (id, tone, label, title) => tone === "none" ? "" :
    `<button class="hpill ${tone}" data-h="${id}"${title ? ` title="${esc(title)}"` : ""}><span class="hp-dot"></span>${esc(label)}</button>`;
  box.innerHTML =
      pill("git", gitTone, healthLabel("git", gitTone, gitBad, gitTotal))
    + pill("cloud", cloudTone, cloudTone === "idle" ? "Cloud ⏳" : healthLabel("cloud", cloudTone, cloudBad, cloudTotal))
    + pill("sftp", sfTone, sfTone === "idle" ? "Lab ⏳" : healthLabel("sftp", sfTone, sfBad, sfTotal))
    + (web ? pill("nav", web.tone, web.label, web.title) : "");
  box.querySelectorAll("[data-h]").forEach((b) => {
    b.onclick = () => enterFullAt(() => { try { healthReconnect(b.dataset.h, "green"); } catch (_) {} });
  });
}

// renderMini : peint le popover selon l'état de session (configuration / verrouillé / déverrouillé).
async function renderMini() {
  const mini = el("mini");
  if (!mini) return;
  let unlocked = false, pinSet = true;
  try { unlocked = await App().Unlocked(); } catch (_) {}
  try { pinSet = await App().PinSet(); } catch (_) {}

  // Pas de PIN encore : renvoyer vers la configuration en grand.
  if (!pinSet) {
    mini.innerHTML = `<div class="mini-card">
      <div class="mini-pinttl">Bienvenue</div>
      <p class="mini-sub">Ouvrez SituLab en grand pour choisir votre PIN et connecter votre serveur git.</p>
      <button class="btn btn-primary" id="mini-setup">Ouvrir SituLab</button>
    </div>`;
    const b = el("mini-setup"); if (b) b.onclick = () => { try { App().EnterFull(); } catch (_) {} };
    return;
  }

  // Verrouillé : saisie du PIN (le PIN ne quitte jamais la fenêtre locale — invariant inchangé).
  if (!unlocked) {
    mini.innerHTML = `<div class="mini-card">
      <div class="mini-pinttl">Déverrouiller</div>
      <p class="mini-sub">Entrez votre PIN pour ouvrir votre session.</p>
      <div class="mini-pin" id="mini-pin"></div>
      <div id="mini-pin-err" class="inline-error hidden mini-err" role="alert"></div>
    </div>`;
    let busy = false;
    const ci = codeInput(el("mini-pin"), true, async (code) => {
      if (busy) return; busy = true;
      const err = el("mini-pin-err"); err.classList.add("hidden");
      try { await App().Unlock(code); }
      catch (e) { err.textContent = cleanErr(e); err.classList.remove("hidden"); busy = false; ci.clear(); return; }
      location.reload(); // (re)monte l'app complète derrière ; le mode fenêtre est re-lu depuis Go
    }, true);
    return;
  }

  // Déverrouillé. (Pas d'en-tête : la barre de titre porte déjà identité, le contrôle verrouiller et
  // « Agrandir ».) Le contrôle de verrouillage est rafraîchi dans tous les cas.
  updateLockPill(true);

  let ver = "";
  try { ver = await App().AppVersion(); } catch (_) {}
  // Pied de la mini : la version est CLIQUABLE → ouvre le centre de mise à jour en GRANDE fenêtre.
  // Si une MAJ est connue (state.updateInfo, partagé avec l'app), un marqueur « MAJ x » l'annonce (1.24.3).
  const verUpd = !!(state.updateInfo && !state.updateInfo.error && state.updateInfo.update_available);
  const verTag = verUpd ? ` <span class="ver-upd-tag">MAJ ${esc(state.updateInfo.latest)}</span>` : "";
  const verTip = verUpd ? "Mise à jour disponible — ouvrir le centre de mise à jour en grand" : "Ouvrir le centre de mise à jour en grand";
  const foot = (statusHTML) => `<div class="mini-foot2"><button type="button" class="mini-ver${verUpd ? " version-upd" : ""}" id="mini-ver" title="${verTip}">SituLab ${esc(ver)}${verTag}</button>${statusHTML || ""}</div>`;
  // wireMiniVer : clic → grande fenêtre sur le centre de mise à jour ; + sonde fraîche en fond qui allume
  // le marqueur « MAJ » sans re-rendre tout le popover. Appelé dans CHAQUE branche qui peint un pied.
  const wireMiniVer = () => {
    const mv = el("mini-ver");
    if (mv) mv.onclick = () => enterFullAt(() => { try { openUpdateCenter(); } catch (_) {} });
    probeUpdate(false).then(() => {
      const m2 = el("mini-ver");
      if (m2 && state.updateInfo && !state.updateInfo.error && state.updateInfo.update_available && !m2.querySelector(".ver-upd-tag")) {
        m2.classList.add("version-upd");
        m2.innerHTML = `SituLab ${esc(ver)} <span class="ver-upd-tag">MAJ ${esc(state.updateInfo.latest)}</span>`;
        m2.title = "Mise à jour disponible — ouvrir le centre de mise à jour en grand";
      }
    }).catch(() => {});
  };

  // Actions requises/bloquantes ? La mini INVITE à les résoudre (elle ne les fait jamais ici) et ouvre la
  // vue « Mise en route » dans la GRANDE fenêtre. (Tant que les requis ne sont pas faits, les domaines sont
  // bridés côté app : inutile de proposer les tuiles de navigation ici.)
  const su = await miniSetupState();
  if (su.blocked) {
    const n = su.todoReq;
    mini.innerHTML =
        `<div class="mini-conn" id="mini-conn"><span class="mini-conn-load">Vérification des connexions…</span></div>`
      + `<div class="mini-alert">
           <div class="mini-alert-ey">${ico("warning", 12)} Mise en route</div>
           <div class="mini-alert-t">${n} action${n > 1 ? "s" : ""} requise${n > 1 ? "s" : ""} à finaliser</div>
           <p class="mini-alert-d">Votre SituLab n'est pas tout à fait prêt. Terminez la mise en route dans la fenêtre complète.</p>
           <button class="mini-resolve" id="mini-resolve">Résoudre dans SituLab ${ico("external", 13)}</button>
         </div>`
      + foot("");
    const r = el("mini-resolve");
    if (r) r.onclick = () => enterFullAt(() => { try { navTo("setup"); } catch (_) {} });
    wireMiniVer();
    miniHealth();
    return;
  }

  // Tableau de bord normal.
  let tabs = [];
  try { tabs = (typeof loadTabs === "function" ? loadTabs() : []) || []; } catch (_) {}
  const tabsSec = tabs.length ? `<div class="mini-sec">
      <div class="mini-sec-h">Dépôts ouverts</div>
      <div class="mini-tabs">${tabs.map((n) => `<button class="mini-tab" data-tab="${esc(n)}" title="Ouvrir « ${esc(n)} » en grand">${ico("repo", 13)}<span>${esc(n)}</span></button>`).join("")}</div>
    </div>` : "";

  const card2 = (view, hue, icoName, label) =>
    `<button class="mini-card2" data-view="${esc(view)}" style="--hue:var(--${hue})"><span class="mc-ico">${ico(icoName, 16)}</span><span class="mc-l">${esc(label)}</span></button>`;
  const miniIco = (view, hue, icoName, label) =>
    `<button class="mini-ico" data-view="${esc(view)}" style="--hue:var(--${hue})" title="${esc(label)}"><span class="mi-ic">${ico(icoName, 17)}</span><span class="mi-l">${esc(label)}</span></button>`;

  mini.innerHTML =
    `<div class="mini-conn" id="mini-conn"><span class="mini-conn-load">Vérification des connexions…</span></div>`
    + tabsSec
    + `<div class="mini-nav">${card2("projects", "accent", "branch", "Dépôt git")}${card2("sftp", "accent", "flask", "Lab")}${card2("backup", "accent", "shield", "Backup")}</div>`
    + `<div class="mini-icons">
        ${miniIco("kernel", "kernel", "repo", "KERNEL")}
        ${miniIco("spokes", "accent", "activity", "Spokes")}
        ${miniIco("corpus", "accent", "cloud", "CORPUS")}
        ${miniIco("settings", "accent", "gear", "Réglages")}
      </div>`
    + `<button class="mini-agent" id="mini-agent">${ico("chat", 15)} Dire bonjour à mon agent</button>`
    + foot(`<span class="mini-status ok">${ico("check", 12)} Actions à jour</span>`);

  // Onglets ouverts → agrandir sur le dépôt.
  mini.querySelectorAll(".mini-tab").forEach((b) => {
    b.onclick = () => enterFullAt(() => {
      const n = b.dataset.tab;
      try { if (typeof saveActiveTab === "function") saveActiveTab(n); } catch (_) {}
      if (typeof openProject === "function") openProject(n);
      else navTo("projects");
    });
  });
  // Cartes + mini-pictos → agrandir sur la vue.
  mini.querySelectorAll(".mini-card2, .mini-ico").forEach((b) => {
    b.onclick = () => enterFullAt(() => { try { navTo(b.dataset.view); } catch (_) {} });
  });
  // Agent IA : modale « dire bonjour » DANS l'utilitaire (choix + copie). On AGRANDIT le popover le temps
  // de la modale (jamais de scroll vertical), puis on le rend à sa taille nominale à la fermeture.
  const ia = el("mini-agent"); if (ia) ia.onclick = () => openHello();

  wireMiniVer();
  miniHealth();
  miniRetours();
}

// miniRetours : décore la carte « Dépôt WebDAV » du popover d'une pastille de retours « nouveau » (charge
// maquette). Lit le dernier badge connu (poussé par l'événement « retours:badge »), puis en demande un
// frais en arrière-plan. Un clic agrandit sur la vue Dépôt WebDAV.
function decorateMiniRetours() {
  const b = state.retoursBadge;
  const card = el("mini") ? el("mini").querySelector('.mini-card2[data-view="sftp"]') : null;
  if (!card) return;
  let dot = card.querySelector(".mini-ret-dot");
  const n = (b && b.nouveau) || 0;
  if (n <= 0) { if (dot) dot.remove(); return; }
  if (!dot) { dot = document.createElement("span"); dot.className = "mini-ret-dot"; card.appendChild(dot); }
  dot.textContent = n > 9 ? "9+" : String(n);
  dot.title = n + " retour" + (n > 1 ? "s" : "") + " nouveau" + (n > 1 ? "x" : "");
}
async function miniRetours() {
  decorateMiniRetours();
  try { const b = await App().RetoursBadge(); state.retoursBadge = b; decorateMiniRetours(); } catch (_) {}
}

// miniSetupState : état de la mise en route pour la mini-vue. Réutilise le calcul de l'app (state.setup via
// refreshSetup) ; renvoie s'il reste des actions REQUISES bloquantes et combien.
async function miniSetupState() {
  try {
    if (!state.setup || state.setup.done === undefined) {
      if (typeof refreshSetup === "function") await refreshSetup();
    }
  } catch (_) {}
  const s = state.setup || {};
  const todoReq = [s.s1, s.s2, s.s3].filter((x) => x === false).length;
  return { blocked: s.done === false, todoReq };
}

// fitMiniToModal : en mode mini (popover replié), fait GRANDIR le popover pour épouser EXACTEMENT la
// hauteur de la modale ouverte — aucun plafond, donc aucun scroll (ni externe ni emboîté). Un
// ResizeObserver suit les changements de hauteur et réajuste ; la taille nominale revient à la fermeture.
// NO-OP hors mode mini (en grand, la modale centrée s'affiche telle quelle, proprement). Partagé par le
// lanceur « dire bonjour » et la demande de PIN (1.22.18 : repli propre, sans scroll vertical).
// onClose : rappel optionnel joué à la fermeture de la modale (ex. retirer une classe de corps).
function fitMiniToModal(width, onClose) {
  const done = () => { if (onClose) { try { onClose(); } catch (_) {} } };
  if (!document.body.classList.contains("mini")) { return; }
  const m = el("modal");
  if (!m) { done(); return; }
  const card = m.querySelector(".modal-card");
  let raf = 0;
  const fit = () => {
    raf = 0;
    if (!card || m.classList.contains("hidden")) return;
    const h = Math.ceil(card.getBoundingClientRect().height) + 40;
    try { App().MiniResize(width, Math.max(280, h)); } catch (_) {}
  };
  const schedule = () => { if (!raf) raf = requestAnimationFrame(fit); };
  let ro = null;
  if (card && "ResizeObserver" in window) { ro = new ResizeObserver(schedule); ro.observe(card); }
  schedule(); // premier ajustement (le contenu se remplit de façon asynchrone, l'observer suivra)
  const obs = new MutationObserver(() => {
    if (m.classList.contains("hidden")) {
      obs.disconnect(); if (ro) ro.disconnect();
      try { App().MiniResize(0, 0); } catch (_) {} // retour à la taille nominale
      done();
    }
  });
  obs.observe(m, { attributes: true, attributeFilter: ["class"] });
}

// openHello : ouvre la modale « dire bonjour » et, en mini, fait épouser au popover la hauteur de la
// modale (aucun scroll). La taille nominale revient à la fermeture.
const HELLO_W = 460;
function openHello() {
  const mini = document.body.classList.contains("mini");
  if (mini) document.body.classList.add("mini-hello");
  try { aiHelloModal("cli"); } catch (_) {}
  if (mini) fitMiniToModal(HELLO_W, () => document.body.classList.remove("mini-hello"));
}

// quitModal (1.25.4) : le bouton d'arrêt de la barre de titre. Trois issues : replier, relancer, fermer.
// La petite scène du haut réagit au choix survolé. Utilisable session verrouillée.
const BYE = {
  stay: { ico: "tuck", t: "Laisser tourner", d: "Je me replie près de l'horloge. Sauvegardes et purges continuent.", say: "Je reste dans le coin." },
  again: { ico: "relaunch", t: "Fermer et relancer", d: "Un redémarrage à neuf. Votre PIN sera redemandé.", say: "Un petit tour et je reviens." },
  off: { ico: "power", t: "Fermer", d: "Tout s'arrête : ni sauvegarde ni purge automatique jusqu'au prochain lancement.", say: "Bonne nuit…" },
};
const BYE_W = 440;
async function quitModal() {
  let busy = "";
  try { if (await App().BackupBusy()) busy = "Une sauvegarde est en cours : fermer l'interrompt."; } catch (_) {}
  if (!busy && _purgeRun) busy = "Une purge est en cours : fermer l'interrompt.";
  openModal("On s'arrête là ?", `<div class="bye" id="bye" data-mood="stay">
    <div class="bye-scene" aria-hidden="true"><span class="bye-halo"></span><img class="bye-logo" src="logo.svg" alt="" />
      <span class="bye-z">z</span><span class="bye-z">z</span><span class="bye-z">z</span></div>
    <div class="bye-say" id="bye-say">${BYE.stay.say}</div>
    ${busy ? `<div class="callout warn">${esc(busy)}</div>` : ""}
    ${Object.entries(BYE).map(([k, c]) => `<button type="button" class="bye-card" data-bye="${k}"><span class="bye-ic">${ico(c.ico, 18)}</span>
      <span class="bye-txt"><b>${c.t}</b><span>${c.d}</span></span></button>`).join("")}</div>`, null);
  el("modal-ok").classList.add("hidden");
  const box = el("bye");
  const mood = (k) => { if (box.classList.contains("gone")) return; box.dataset.mood = k; el("bye-say").textContent = BYE[k].say; };
  box.querySelectorAll("[data-bye]").forEach((b) => {
    const k = b.dataset.bye;
    b.onmouseenter = b.onfocus = () => mood(k);
    b.onclick = () => byeGo(k);
  });
  try { fitMiniToModal(BYE_W); } catch (_) {}
  box.querySelector("[data-bye]").focus();
}

// byeGo : joue le choix. Une sauvegarde due peut encore poser sa question avant la fermeture.
async function byeGo(k) {
  const box = el("bye"); if (!box || box.classList.contains("gone")) return;
  if (k === "stay") { closeModal(); try { await App().DockToTray(); } catch (_) {} return; }
  box.dataset.mood = k; el("bye-say").textContent = BYE[k].say;
  box.classList.add("gone");
  el("modal-cancel").classList.add("hidden");
  await sleep(700); // le temps d'un au revoir
  try { await (k === "again" ? App().RelaunchApp() : App().QuitApp()); }
  catch (e) { closeModal(); toast(cleanErr(e), "err"); }
}

// trayBoot : branche la barre de titre, les événements de mode/verrou, le repli à la perte de focus,
// et applique l'état initial. Attend le pont Wails (comme boot()).
async function trayBoot() {
  for (let i = 0; i < 120 && !(window.go && window.go.main && window.go.main.App); i++) await sleep(50);
  const bind = (id, fn) => { const e = el(id); if (e) e.onclick = fn; };
  bind("tb-dock", () => { try { App().DockToTray(); } catch (_) {} });
  bind("tb-quit", quitModal);
  bind("tb-expand", () => { try { App().EnterFull(); } catch (_) {} });
  try { window.runtime.EventsOn("window:mode", applyWindowMode); } catch (_) {}
  try {
    window.runtime.EventsOn("session:lock-changed", (u) => {
      updateLockPill(!!u);
      if (document.body.classList.contains("mini")) renderMini();
    });
  } catch (_) {}
  // Pastille de retours (1.22.16) : le cœur pousse le total « nouveau » ; on rafraîchit la décoration.
  try {
    window.runtime.EventsOn("retours:badge", (b) => {
      state.retoursBadge = b;
      if (document.body.classList.contains("mini")) decorateMiniRetours();
    });
  } catch (_) {}
  // Comportement popover : se replier en tiroir quand la fenêtre perd VRAIMENT le focus, en mode mini.
  // Deux garde-fous contre le faux repli : (1) délai de grâce après l'ouverture ; (2) on revérifie, après
  // un court instant, que le focus n'est pas revenu (les transitions always-on-top provoquent des flaps).
  window.addEventListener("blur", () => {
    if (!document.body.classList.contains("mini")) return;
    if (Date.now() - miniShownAt < 700) return;
    setTimeout(() => {
      if (document.body.classList.contains("mini") && !document.hasFocus()) {
        try { App().MiniBlur(); } catch (_) {}
      }
    }, 140);
  });
  updateLockPill();
  try { applyWindowMode(await App().WindowMode()); } catch (_) {}
}
document.addEventListener("DOMContentLoaded", trayBoot);
