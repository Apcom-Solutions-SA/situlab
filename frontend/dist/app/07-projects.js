/* ---------------- Vue Projets = Tableau de bord 3 colonnes (v1.8) ---------------- */
// isPinNeeded : l'erreur indique que la politique de la connexion exige le PIN pour cette action.
function isPinNeeded(e) { return /PIN requis|PIN demand/i.test(cleanErr(e)); }

// Icônes des paliers. LOCAL = ce poste (écran) ; ATELIER/VITRINE = logo du serveur (GitHub / Forgejo).
const ZICON = {
  desktop: `<svg class="pg2-ico" viewBox="0 0 24 24" aria-hidden="true"><rect x="2.5" y="4" width="19" height="12.5" rx="1.5"/><path d="M8.5 20.5h7M12 16.5v4"/></svg>`,
  github: `<svg class="pg2-ico" viewBox="0 0 24 24" aria-hidden="true"><path d="M12 2.2a9.8 9.8 0 0 0-3.1 19.1c.5.1.68-.21.68-.47v-1.6c-2.77.6-3.35-1.34-3.35-1.34-.45-1.15-1.1-1.46-1.1-1.46-.9-.62.07-.6.07-.6 1 .07 1.53 1.03 1.53 1.03.9 1.53 2.34 1.09 2.91.83.09-.65.35-1.1.63-1.34-2.21-.25-4.53-1.1-4.53-4.92 0-1.09.39-1.98 1.03-2.68-.1-.26-.45-1.27.1-2.64 0 0 .84-.27 2.75 1.02a9.5 9.5 0 0 1 5 0c1.91-1.29 2.75-1.02 2.75-1.02.55 1.37.2 2.38.1 2.64.64.7 1.03 1.59 1.03 2.68 0 3.83-2.33 4.67-4.55 4.91.36.31.68.92.68 1.86v2.75c0 .27.18.58.69.47A9.8 9.8 0 0 0 12 2.2Z"/></svg>`,
  forgejo: `<svg class="pg2-ico" viewBox="0 0 24 24" aria-hidden="true"><circle cx="7" cy="5.5" r="2.2"/><circle cx="7" cy="18.5" r="2.2"/><circle cx="17" cy="9.5" r="2.2"/><path d="M7 7.7v8.6M7 12h5a3 3 0 0 0 3-3V11.7"/></svg>`,
};
// providerMark : logo du fournisseur d'une connexion (GitHub explicite ; sinon Forgejo/Gitea).
function providerMark(instance) {
  const i = (state.instances || []).find((x) => x.name === instance) || {};
  const prov = (i.provider || "").toLowerCase();
  const url = (i.url || "").toLowerCase();
  if (prov === "github" || url.includes("github.")) return ZICON.github;
  return ZICON.forgejo; // Forgejo et Gitea partagent l'API ; même pictogramme « forge »
}
// Coordonnées d'un dépôt (1.22.14) : chemin local sur ce poste et URL distantes (atelier, vitrine),
// AFFICHÉS et COPIABLES. L'humain comme l'agent manquaient de ces repères dans la vue git. Les URL sont
// construites best-effort depuis la base de l'instance (même logique que « Ouvrir en ligne »).
function instWebBase(instance) {
  const i = (state.instances || []).find((x) => x.name === instance) || {};
  let base = (i.url || "").replace(/\/+$/, "");
  if ((i.provider || "").toLowerCase() === "github" || /github\./i.test(base)) base = "https://github.com";
  return base;
}
function repoWebURLFor(instance, owner, repo) {
  const base = instWebBase(instance);
  if (!base || !owner || !repo) return "";
  return base + "/" + encodeURIComponent(owner) + "/" + encodeURIComponent(repo);
}
function repoCloneURLFor(instance, owner, repo) {
  const w = repoWebURLFor(instance, owner, repo);
  return w ? w + ".git" : "";
}
// gpCoordRow : une ligne « étiquette · valeur monospace · bouton copier ». Rien si la valeur manque.
function gpCoordRow(label, value) {
  if (!value) return "";
  return `<div class="gp-coord">
    <span class="gp-coord-lbl">${esc(label)}</span>
    <code class="gp-coord-val" title="${esc(value)}">${esc(value)}</code>
    <button type="button" class="gp-copy" data-gpcopy="${esc(value)}" title="Copier" aria-label="Copier ${esc(label)}">${ico("copy", 13)}</button>
  </div>`;
}

// Icône d'un projet : pastille de couleur avec initiales (choix par défaut) ou image MAISON recadrée en
// carré, stockée en data URL dans le champ `icon`. La grille d'emojis a été retirée en 1.18.2.

// isCustomIcon : une icône maison est une image (PNG/JPEG/WEBP/GIF) encodée en data URL base64 — et RIEN
// d'autre. On valide le FORMAT COMPLET (type + alphabet base64 strict), pas seulement le préfixe : une
// valeur « data:image/… » bricolée (guillemet, fragment HTML, charge active) ne doit jamais atterrir
// telle quelle dans un attribut src. Le cadreur produit toujours du data:image/png;base64, conforme ;
// une valeur non conforme (config falsifiée, import douteux) retombe en « pas d'icône maison ».
const CUSTOM_ICON_RE = /^data:image\/(?:png|jpeg|jpg|webp|gif);base64,[A-Za-z0-9+/]+={0,2}$/;
function isCustomIcon(ic) { return typeof ic === "string" && CUSTOM_ICON_RE.test(ic); }

// iconHTML rend une icône de projet partout de la même façon : <img> pour une icône maison (data URL),
// sinon l'emoji en texte. cls donne la classe CSS de taille/forme. La data URL est validée (isCustomIcon)
// ET échappée (défense en profondeur : neutralise toute évasion d'attribut si la validation évoluait).
function iconHTML(ic, cls) {
  if (!ic) return "";
  // Pastille stylisée « color:<clé>|<initiales> » (P8, v1.18.2) : couleur de palette + initiales.
  if (typeof ic === "string" && ic.startsWith("color:")) {
    const rest = ic.slice(6), bar = rest.indexOf("|");
    const key = bar >= 0 ? rest.slice(0, bar) : rest;
    const ini = bar >= 0 ? rest.slice(bar + 1) : "";
    return `<span class="${cls} proj-pastille" style="background:${TAG_COLOR(key)}">${esc(ini)}</span>`;
  }
  if (typeof ic === "string" && ic.startsWith("upload:")) return `<img class="${cls} custom-ico" src="${esc(ic.slice(7))}" alt="" />`;
  if (isCustomIcon(ic)) return `<img class="${cls} custom-ico" src="${esc(ic)}" alt="" />`;
  return `<span class="${cls}">${esc(ic)}</span>`;
}

// openIconCropper : éditeur de CADRAGE CARRÉ pour une icône maison. Overlay autonome (n'interfère pas
// avec la modale en cours). L'utilisateur charge une image, la déplace et la zoome dans un cadre carré ;
// « Utiliser » exporte une vignette 96×96 PNG en data URL passée à onPick. Zéro dépendance (canvas natif).
function openIconCropper(onPick) {
  const inp = document.createElement("input");
  inp.type = "file"; inp.accept = "image/*";
  inp.onchange = () => {
    const f = inp.files && inp.files[0]; if (!f) return;
    const r = new FileReader();
    r.onload = () => { const img = new Image(); img.onload = () => cropUI(img, onPick); img.src = r.result; };
    r.readAsDataURL(f);
  };
  inp.click();
}

function cropUI(img, onPick) {
  const BOX = 240; // viewport carré d'édition
  const ov = document.createElement("div");
  ov.className = "cropper-ov";
  ov.innerHTML = `<div class="cropper-card">
    <div class="cropper-ttl">Cadrer l'icône <span class="muted">(glissez pour positionner, curseur pour zoomer)</span></div>
    <div class="cropper-stage" style="width:${BOX}px;height:${BOX}px"><canvas width="${BOX}" height="${BOX}"></canvas><div class="cropper-ring"></div></div>
    <input type="range" class="cropper-zoom" min="1" max="3" step="0.01" value="1" />
    <div class="cropper-actions"><button type="button" class="btn btn-ghost btn-sm cr-cancel">Annuler</button><button type="button" class="btn btn-primary btn-sm cr-ok">Utiliser</button></div>
  </div>`;
  document.body.appendChild(ov);
  const cv = ov.querySelector("canvas"), ctx = cv.getContext("2d"), zoom = ov.querySelector(".cropper-zoom");
  // « contain » : au zoom minimum l'image tient ENTIÈREMENT dans le cadre (on la voit en entier pour
  // la centrer), puis le zoom remplit/rogne. Le zoom max s'adapte au rapport d'aspect pour qu'on
  // puisse toujours couvrir le carré, même sur une image très allongée (correction P7, 1.18.2).
  const base = Math.min(BOX / img.width, BOX / img.height);
  const cover = Math.max(BOX / img.width, BOX / img.height);
  zoom.max = Math.max(3, (cover / base) * 2).toFixed(2);
  let z = 1, ox = 0, oy = 0; // zoom relatif + décalage
  const clamp = () => {
    const w = img.width * base * z, h = img.height * base * z;
    const mx = Math.max(0, (w - BOX) / 2), my = Math.max(0, (h - BOX) / 2);
    ox = Math.min(mx, Math.max(-mx, ox)); oy = Math.min(my, Math.max(-my, oy));
  };
  const draw = () => {
    clamp();
    const w = img.width * base * z, h = img.height * base * z;
    ctx.clearRect(0, 0, BOX, BOX);
    ctx.drawImage(img, (BOX - w) / 2 + ox, (BOX - h) / 2 + oy, w, h);
  };
  draw();
  zoom.oninput = () => { z = parseFloat(zoom.value); draw(); };
  let drag = null;
  cv.onpointerdown = (e) => { drag = { x: e.clientX, y: e.clientY }; cv.setPointerCapture(e.pointerId); };
  cv.onpointermove = (e) => { if (!drag) return; ox += e.clientX - drag.x; oy += e.clientY - drag.y; drag = { x: e.clientX, y: e.clientY }; draw(); };
  cv.onpointerup = () => { drag = null; };
  const close = () => ov.remove();
  ov.querySelector(".cr-cancel").onclick = close;
  ov.onclick = (e) => { if (e.target === ov) close(); };
  ov.querySelector(".cr-ok").onclick = () => {
    const out = document.createElement("canvas"); out.width = out.height = 96;
    const octx = out.getContext("2d"); const k = 96 / BOX;
    const w = img.width * base * z * k, h = img.height * base * z * k;
    octx.drawImage(img, (96 - w) / 2 + ox * k, (96 - h) / 2 + oy * k, w, h);
    close(); onPick(out.toDataURL("image/png"));
  };
}

// iconGridHTML (1.18.2) : sélecteur d'icône projet ÉPURÉ — plus de grille d'emojis. Un APERÇU vivant
// de la pastille (initiales du projet), une rangée de COULEURS pures (sans initiales répétées), et un
// vrai champ d'import d'image. L'icône résultante est soit « color:<clé>|<initiales> », soit une image.
function iconGridHTML(cur, ini) {
  const isCustom = isCustomIcon(cur);
  const curKey = (typeof cur === "string" && cur.startsWith("color:")) ? cur.slice(6).split("|")[0] : "";
  const letters = esc(ini || "?");
  const preview = isCustom
    ? `<img src="${esc(cur)}" alt="" />`
    : `<span class="ep-pv-pastille" style="background:${TAG_COLOR(curKey || tagAutoColor(ini || ""))}">${letters}</span>`;
  const none = `<button type="button" class="ep-sw ep-sw-auto${!cur ? " on" : ""}" data-ic="" title="Couleur automatique">A</button>`;
  const swatches = TAG_PALETTE.map((c) => {
    const v = "color:" + c.key + "|" + (ini || "");
    return `<button type="button" class="ep-sw${cur === v ? " on" : ""}" data-ic="${esc(v)}" style="--sw:${c.bg}" title="${c.key}"></button>`;
  }).join("");
  const importRow = isCustom
    ? `<div class="ep-custom"><img src="${esc(cur)}" alt="" /><span class="ep-custom-t">Image importée</span><button type="button" class="ep-custom-x" data-ic="" title="Retirer l'image">Retirer</button><button type="button" class="ep-custom-r" data-ic="__up__">Remplacer</button></div>`
    : `<button type="button" class="ep-upload" data-ic="__up__"><svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"><path d="M12 16V4"/><path d="m7 9 5-5 5 5"/><path d="M5 20h14"/></svg><span class="ep-up-t">Importer une image</span><span class="ep-up-s">PNG ou JPG, recadrée en carré</span></button>`;
  return `<div class="ep-icopick">
    <div class="ep-pv">${preview}</div>
    <div class="ep-pick-main">
      <div class="ep-colors"><span class="ep-ctitle">Couleur de la pastille</span><div class="ep-swrow">${none}${swatches}</div></div>
      <div class="ep-import">${importRow}</div>
    </div>
  </div>`;
}

// bindIconGrid remplit le sélecteur et câble la sélection. On RE-REND à chaque choix (l'aperçu suit, et
// l'import bascule entre « Importer » et la vignette « Image importée ») ; le nom saisi vit hors de la
// grille, il n'est donc jamais perdu. getCur/setCur lisent/écrivent l'icône dans l'état du formulaire.
function bindIconGrid(gridEl, getCur, setCur, getName) {
  if (!gridEl) return;
  const render = () => {
    const ini = typeof getName === "function" ? initialsOf(getName()) : "";
    gridEl.innerHTML = iconGridHTML(getCur(), ini);
    gridEl.querySelectorAll("[data-ic]").forEach((btn) => btn.onclick = () => {
      const v = btn.dataset.ic;
      if (v === "__up__") { openIconCropper((url) => { setCur(url); render(); }); return; }
      setCur(v); render();
    });
  };
  render();
}

// projectGraphCard : coquille d'une carte projet = en-tête + actions + le graphe (rempli async).
function projectGraphCard(b, idx) {
  const atl = b.atelier || {}, prods = b.productions || [];
  const syncBtn = b.local && (!b.local.clean || b.local.ahead || b.local.behind) ? `<button class="btn btn-ghost btn-sm" data-sync="${esc(b.name)}" title="Récupérer, enregistrer vos modifications et les envoyer à l'atelier, en un geste, sous PIN. (Proposé seulement quand il y a quelque chose à synchroniser ; la lecture de l'état, elle, est automatique.)">Synchroniser</button>` : "";
  const cloneBtn = !b.local ? `<button class="btn btn-ghost btn-sm" data-clone="${esc(b.name)}" title="Copier le dépôt atelier dans un dossier de ce poste">Cloner ici</button>` : "";
  // Publier la VERSION (tag) local→atelier (1.12) : « Synchroniser » envoie les commits mais PAS les
  // tags. Si le poste est sur une version (tag exact) que l'atelier n'a pas encore, on le propose.
  // locTag = VRAIE version (tag exact) sur laquelle le poste est posé. `describe` vient de
  // `git describe --tags --always` : on écarte la forme « tag-N-g<sha> » (commits APRÈS un tag) ET la
  // forme SHA nu (dépôt SANS aucun tag → --always retombe sur le hash abrégé). Sans ce second filtre, le
  // bouton proposait « Publier <sha> » et poussait un TAG PARASITE nommé d'après le commit.
  const _desc = (b.local && b.local.describe) || "";
  const locTag = (_desc && !/-g[0-9a-f]+$/i.test(_desc) && !/^[0-9a-f]{7,40}$/i.test(_desc)) ? _desc : "";
  const atlVer = (b.atelier && b.atelier.version) || "";
  const publishBtn = (locTag && locTag !== atlVer) ? `<button class="btn btn-ghost btn-sm" data-publishtag="${esc(b.name)}" data-tag="${esc(locTag)}" title="Publier la version ${esc(locTag)} vers l'atelier (le contenu est déjà envoyé ; on nomme la version). L'atelier affichera alors ${esc(locTag)}.">📌 Publier ${esc(locTag)} → atelier</button>` : "";
  const prodBtns = prods.map((p, i) => {
    if (p.error) return ""; // serveur vitrine déconnecté → masque + Reconnecter dans la boîte VITRINE
    const prod = `${esc(p.owner)}/${esc(p.repo)}`;
    return p.balanced
      ? `<button class="lnk" data-promote="${esc(b.name)}" data-idx="${i}" data-label="${prod}">Repromouvoir</button>`
      : `<button class="btn btn-primary btn-sm" data-promote="${esc(b.name)}" data-idx="${i}" data-label="${prod}">Promouvoir →</button>`;
  }).join("");
  const ico = iconHTML(b.icon, "pboard-ico");
  return `<div class="pboard">
    <div class="pboard-h">
      <div class="pboard-ttl">${ico}<b class="pboard-name">${esc(b.name)}</b> <span class="muted">${esc(atl.owner)}/${esc(atl.repo)}</span></div>
      <div class="pbc-act">${syncBtn}${publishBtn}${cloneBtn}${prodBtns}<button class="lnk" data-editproj="${esc(b.name)}" title="Renommer, changer l'icône, l'atelier ou les vitrines du projet">Modifier</button><button class="icon-refresh" data-refreshproj="${esc(b.name)}" title="Rafraîchir l'état maintenant (local + atelier/vitrine)" aria-label="Rafraîchir le projet « ${esc(b.name)} »">${ICO_REFRESH}</button><button class="icon-del" data-delproj="${esc(b.name)}" title="Retirer ce projet (aucun dépôt n'est supprimé)" aria-label="Retirer le projet « ${esc(b.name)} »">${ICO_TRASH}</button></div>
    </div>
    <div class="pgraph" id="pg-${idx}"><div class="skeleton"></div></div>
  </div>`;
}

// fillProjectGraph : récupère les branches (clone local si présent, sinon atelier distant) et dessine
// le graphe à voies.
async function fillProjectGraph(b, idx) {
  const box = el("pg-" + idx); if (!box) return;
  let branches = [];
  try {
    if (b.local) {
      const m = await App().BranchMatrix(b.local.path);
      branches = (m && m.branches) || [];
    } else {
      const br = await App().RepoBranches(b.atelier.instance, b.atelier.owner, b.atelier.repo);
      branches = (br || []).map((x) => ({ name: x.name, has_local: false, has_remote: true, author: x.author, ahead: 0, behind: 0 }));
    }
  } catch (e) { if (!el("pg-" + idx)) return; box.innerHTML = `<div class="muted" style="padding:8px 2px">Branches indisponibles : ${esc(cleanErr(e))}</div>`; return; }
  // Tags RÉELLEMENT publiés sur l'atelier : servent à signaler honnêtement un tag LOCAL non poussé
  // (git describe local montrerait sinon une version que l'atelier n'a pas). Perf (1.16.4) : ils sont
  // déjà fournis par le board (b.atelier_tags) — plus d'appel RepoTags redondant ici. `known` reste
  // faux si l'atelier n'a pas pu être lu (atelier.error) → on ne marque alors JAMAIS « non poussé ».
  let atlTags = new Set(), atlTagsKnown = !!(b.atelier && !b.atelier.error);
  (b.atelier_tags || []).forEach((n) => { if (n) atlTags.add(n); });
  if (el("pg-" + idx)) box.innerHTML = projectGraphHTML(b, branches, atlTags, atlTagsKnown);
}

// projectGraphHTML : une VOIE par branche, 3 zones Local · Atelier · Production. Nœud par zone où la
// branche existe, segment coloré selon l'état ; nuance ambre si modifs non enregistrées.
function projectGraphHTML(b, branches, atlTags, atlTagsKnown) {
  if (!branches.length) return `<div class="muted" style="padding:8px 2px">Aucune branche.</div>`;
  atlTags = atlTags || new Set();
  const pub = (v) => !!v && atlTags.has(v); // ce tag existe-t-il VRAIMENT sur l'atelier ?
  const prods = b.productions || [];
  const names = branches.map((x) => x.name);
  const prodBranch = names.includes("main") ? "main" : names.includes("master") ? "master" : ((branches.find((x) => x.current) || branches[0]).name);
  const sorted = branches.slice().sort((a, c) => (a.name === prodBranch ? -1 : c.name === prodBranch ? 1 : a.name.localeCompare(c.name)));

  // tag d'une branche connue (pour afficher « depuis quoi » un travail local démarre)
  const tagOf = (nm) => { const x = branches.find((y) => y.name === nm); return x ? (x.remote_version || x.local_version || "") : ""; };
  // bulle : vert = présent/à jour, ambre = attention (travail en cours / en retard) ; libellé = tag si connu
  const node = (cls, label, title) => `<span class="pg-node ${cls}${label ? " pg-tagged" : ""}" title="${esc(title)}">${label ? esc(label) : ""}</span>`;

  const lanes = sorted.map((br) => {
    const hereBranch = b.local && br.name === b.local.branch;
    const dirty = hereBranch && !b.local.clean;
    // Nœud LOCAL — on signale un tag LOCAL non encore publié sur l'atelier (marqueur ⬆ + ambre).
    const locVer = br.local_version || "";
    const locUnpushed = atlTagsKnown && br.has_local && !!locVer && !pub(locVer);
    const locLabel = locVer ? (locVer + (locUnpushed ? " ⬆" : "")) : "";
    const locTitle = (dirty
      ? "travail en cours (" + b.local.changed + " fichier" + (b.local.changed > 1 ? "s" : "") + ")"
      : "sur ce poste")
      + (locVer ? " · " + locVer + (locUnpushed ? ", version LOCALE, pas encore publiée sur l'atelier" : "") : "");
    const localNode = br.has_local
      ? node(`pg-local${dirty ? " pg-dirty" : ""}${hereBranch ? " pg-here" : ""}${locUnpushed ? " pg-unpushed" : ""}`, locLabel, locTitle)
      : node("pg-empty", "", "pas sur ce poste");
    // Segment LOCAL→ATELIER — la FLÈCHE pointe vers le maillon EN RETARD (celui qui doit recevoir),
    // l'infobulle dit en clair qui est en avance de combien.
    let la = "pg-s-empty", laTxt = "", laTitle = "";
    if (br.has_local && br.has_remote) {
      if (dirty) { la = "pg-s-dirty"; laTxt = "●"; laTitle = "modifications non enregistrées sur le poste"; }
      else if (br.ahead && br.behind) { la = "pg-s-div"; laTxt = "⇆"; laTitle = `poste et atelier ont divergé (poste +${br.ahead}, atelier +${br.behind}), à réunir`; }
      else if (br.ahead) { la = "pg-s-ahead"; laTxt = br.ahead + " ▸"; laTitle = `le poste est en avance de ${br.ahead} sur l'atelier, ${br.ahead} à publier`; }
      else if (br.behind) { la = "pg-s-behind"; laTxt = "◂ " + br.behind; laTitle = `l'atelier est en avance de ${br.behind}, ${br.behind} à récupérer sur le poste`; }
      else { la = "pg-s-ok"; laTxt = "✓"; laTitle = "poste et atelier alignés"; }
    } else if (br.has_local) { la = "pg-s-local"; laTxt = "local"; laTitle = "présent seulement sur le poste (pas encore sur l'atelier)"; }
    // Nœud ATELIER : vert quand à jour, ambre quand il lui manque des commits locaux (br.ahead).
    // Version AFFICHÉE = la version réellement PUBLIÉE sur l'atelier (et non le `git describe` local qui
    // pourrait montrer un tag local non poussé). Si la pointe distante n'est pas exactement une version
    // publiée, on retombe (branche de prod) sur la dernière version publiée du dépôt, sinon rien.
    let atlVer = br.remote_version || "", atlExtra = "";
    if (atlTagsKnown && br.has_remote) {
      if (pub(br.remote_version)) atlVer = br.remote_version;
      else if (br.name === prodBranch && b.atelier && b.atelier.version) { atlVer = b.atelier.version; atlExtra = " (dernière version publiée)"; }
      else { atlVer = ""; atlExtra = " (aucune version publiée à cette pointe)"; }
    }
    const atelierNode = br.has_remote
      ? node(`pg-atelier${br.has_local && br.ahead ? " pg-late" : ""}`, atlVer,
          "sur l'atelier" + (atlVer ? " · " + atlVer : "") + atlExtra)
      : node("pg-empty", "", "pas sur l'atelier");
    // Segment ATELIER→PROD + nœud PROD (voie principale uniquement) — flèche vers la vitrine si elle est en retard.
    let ap = "pg-s-empty", apTxt = "", apTitle = "", prodNode = node("pg-empty", "", "");
    if (br.name === prodBranch && prods.length && !prods[0].error) {
      const p = prods[0];
      ap = p.balanced ? "pg-s-ok" : "pg-s-behind";
      apTxt = p.balanced ? "✓" : p.behind + " ▸";
      apTitle = p.balanced ? "vitrine à jour" : `la vitrine est en retard de ${p.behind} version(s) sur l'atelier, à promouvoir`;
      prodNode = node(`pg-prod${p.balanced ? "" : " pg-late"}`, p.version || "—", esc(p.owner) + "/" + esc(p.repo) + " · " + esc(p.version || "—"));
    }
    // « depuis quoi » : branche de suivi d'un travail local non encore publié (lien discret pointillé)
    let from = "";
    if (br.has_local && !br.has_remote && br.upstream) {
      const base = br.upstream.replace(/^origin\//, ""); const bt = tagOf(base);
      from = ` <small class="pg-from" title="suit ${esc(br.upstream)}">⇠ ${esc(base)}${bt ? " " + esc(bt) : ""}</small>`;
    }
    // Branche PRINCIPALE (main/master ou la branche de prod) vs SECONDAIRE (feat/work…). Une secondaire
    // non encore réunie vers l'atelier porte un marqueur « en cours » (orange = travail en cours).
    const isPrincipal = br.name === prodBranch || br.name === "main" || br.name === "master";
    const wip = !isPrincipal && br.has_local && (!br.has_remote || br.ahead);
    const wipChip = wip ? ` <span class="chip-wip" title="travail en cours, pas encore réuni vers ${esc(prodBranch)}">en cours</span>` : "";
    return {
      label: `<span class="pg-brn ${isPrincipal ? "pg-brn-main" : "pg-brn-sec"}">⎇ ${esc(br.name)}</span>${hereBranch ? ` <span class="pg-youare">ici</span>` : ""}${wipChip}${from}${br.author ? `<small> · ${esc(br.author)}</small>` : ""}`,
      title: esc(br.name),
      localOn: !!br.has_local, localNode,
      atlOn: !!br.has_remote, atelierNode,
      prodOn: br.name === prodBranch && prods.length && !prods[0].error, prodNode,
      la, laTxt, laTitle, ap, apTxt, apTitle,
    };
  });

  // Chaque palier est une BOÎTE ; les traits de branche la traversent (bulle = présence/état),
  // et franchissent l'espace entre boîtes avec un segment coloré selon l'écart.
  // Présence de branche : deux cas DISTINCTS (1.9.2). Si la branche EXISTE sur ce git → trait plein + sa
  // bulle (vide si pas de version). Si elle N'EXISTE PAS ici → aucun trait et un picto « absent » clair,
  // au lieu d'un trait grisé + bulle vide qui laissait croire qu'elle existait mais était vide.
  const cell = (on, inner) => on
    ? `<div class="pg2-cell pg2-on">${inner}</div>`
    : `<div class="pg2-cell pg2-absent"><span class="pg-absent" title="cette branche n'existe pas ici">–</span></div>`;
  const gap = (cls, txt, title) => `<div class="pg2-cell pg-seg ${cls}"${title ? ` title="${esc(title)}"` : ""}><em>${txt}</em></div>`;
  // Masque grisant posé sur une boîte dont le serveur est déconnecté : message amical + Reconnecter.
  const offMask = (inst, err) => inst ? `<div class="pg2-off-mask"><div class="pg2-off-ico">${ico("warning", 22)}</div><div class="pg2-off-t">Serveur « ${esc(inst)} » déconnecté</div><button class="btn btn-primary btn-sm" data-reconinst="${esc(inst)}">Reconnecter</button></div>` : "";
  // Actions de colonne (1.18.2) : un GROUPE SEGMENTÉ sobre sous le titre, au lieu de deux pastilles
  // empilées. Pictos SVG fins (œil = consulter le contenu, branche = panneau git), même teinte que la
  // colonne. « git » n'apparaît qu'en mode avancé ; seul, « consulter » occupe tout le groupe.
  const zone = (title, cls, cells, icon, mask, action) => `<div class="pg2-col pg2-zone ${cls}"><div class="pg2-head">${icon || ""}<span>${title}</span></div><div class="pg2-head-act">${action || ""}</div>${cells.join("")}${mask || ""}</div>`;
  const ICO_EYE = '<svg class="pg2-ico" viewBox="0 0 24 24" width="13" height="13" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><path d="M2 12s3.6-7 10-7 10 7 10 7-3.6 7-10 7-10-7-10-7Z"/><circle cx="12" cy="12" r="2.6"/></svg>';
  const ICO_BRANCH = '<svg class="pg2-ico" viewBox="0 0 24 24" width="13" height="13" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><circle cx="6" cy="6" r="2.3"/><circle cx="6" cy="18" r="2.3"/><circle cx="18" cy="8" r="2.3"/><path d="M6 8.3v7.4"/><path d="M18 10.3a6 6 0 0 1-6 6H8.3"/></svg>';
  const colAct = (scope, title) => {
    const c = `<button type="button" class="pg2-act pg2-act-view" data-consult="${scope}" data-proj="${esc(b.name)}" title="${esc(title)}">${ICO_EYE}<span>Consulter</span></button>`;
    const g = state.advanced ? `<button type="button" class="pg2-act pg2-act-git" data-gitpanel="${scope}" data-proj="${esc(b.name)}" title="Panneau git de cette colonne (branches, versions)">${ICO_BRANCH}<span>Git</span></button>` : "";
    return `<div class="pg2-acts${g ? " has-git" : ""}">${c}${g}</div>`;
  };
  const gapCol = (cells) => `<div class="pg2-col pg2-gapcol"><div class="pg2-head"></div><div class="pg2-head-act"></div>${cells.join("")}</div>`;

  const atl = b.atelier || {}, prod0 = (b.productions || [])[0] || {};
  const atlMask = atl.error ? offMask(atl.instance, atl.error) : "";
  const prodErr = (b.productions || []).find((p) => p.error);
  const hasVitrine = !!(b.productions || []).length;

  const labelCol = `<div class="pg2-col pg2-labels"><div class="pg2-head"></div><div class="pg2-head-act"></div>` +
    lanes.map((r) => `<div class="pg2-name" title="${r.title}">${r.label}</div>`).join("") + `</div>`;
  const localCol = zone("LOCAL", "pg2-local", lanes.map((r) => cell(r.localOn, r.localNode)), ZICON.desktop,
    "", b.local ? colAct("local", "Votre copie sur ce poste : comparaison avec l'atelier, branches") : "");
  const g1 = gapCol(lanes.map((r) => gap(r.la, r.laTxt, r.laTitle)));
  const atlCol = zone("ATELIER", "pg2-atl", lanes.map((r) => cell(r.atlOn, r.atelierNode)), providerMark(atl.instance), atlMask,
    !atl.error && atl.instance ? colAct("atl", "Fichiers, historique et activité de l'atelier en ligne") : "");

  // Colonne Vitrine CONDITIONNELLE (1.9.2) : affichée seulement s'il y a une vitrine (ou un serveur
  // vitrine déconnecté à signaler). Sans vitrine → pas de colonne « Aucune vitrine » vide, mais un
  // simple bouton « connecter une vitrine » qui ouvre le tunnel à l'étape vitrine.
  let tail;
  if (hasVitrine || prodErr) {
    const prodMask = prodErr ? offMask(prodErr.instance, prodErr.error) : "";
    const g2 = gapCol(lanes.map((r) => gap(r.ap, r.apTxt, r.apTitle)));
    const prodCol = zone("VITRINE", "pg2-prod", lanes.map((r) => cell(r.prodOn, r.prodNode)), providerMark(prod0.instance), prodMask,
      !prodErr && prod0.instance ? colAct("prod:0", "Fichiers, historique et activité de la vitrine en ligne") : "");
    tail = g2 + prodCol;
  } else {
    // Sans vitrine : on insère la MÊME charnière d'espacement que dans le cas avec vitrine (gouttière),
    // pour que « Connecter une vitrine » ne touche pas la colonne ATELIER (Point 4, 1.18.3).
    const g2 = gapCol(lanes.map(() => gap("", "", "")));
    tail = g2 + `<div class="pg2-col pg2-connect"><div class="pg2-head"></div><div class="pg2-head-act"></div><div class="pg2-connect-box"><button type="button" class="btn btn-ghost btn-sm" data-addvitrine="${esc(b.name)}">${ico("plus", 14)} Connecter une vitrine</button></div></div>`;
  }

  return `<div class="pg2">${labelCol}${localCol}${g1}${atlCol}${tail}</div>`;
}

// publishVersionFlow : publie la VERSION (tag local) vers l'atelier — comble « sync envoie les commits
// mais pas les tags ». Atelier autonome par défaut → tenté sans PIN ; sinon on le demande.
async function publishVersionFlow(b, tag) {
  if (!b || !b.local || !tag) return;
  const run = (pin) => App().PublishTag(b.atelier.instance, b.atelier.owner, b.atelier.repo, b.local.path, tag, pin);
  try {
    toast("Publication de la version " + tag + "…");
    await run("");
    toast("Version " + tag + " publiée vers l'atelier", "ok"); refreshProjectsView();
  } catch (e) {
    if (isLocked(e)) return handleLock();
    if (isPinNeeded(e)) {
      pinConfirm("Publier la version " + tag + " vers l'atelier", async (pin) => {
        await run(pin); closeModal(); toast("Version " + tag + " publiée vers l'atelier", "ok"); refreshProjectsView();
      });
    } else toast(cleanErr(e), "err");
  }
}

// projectSync : Synchroniser le clone local avec l'atelier. L'atelier n'exige pas le PIN par défaut
// (politique « atelier autonome ») → on tente sans PIN ; si la politique l'exige, on le demande.
async function projectSync(b) {
  if (!b.local) return;
  const run = (pin) => App().Synchronize(b.atelier.instance, b.local.path, "", pin);
  try {
    toast("Synchronisation…");
    const res = await run("");
    toast(res && res.summary ? res.summary : "Synchronisé", "ok"); refreshProjectsView();
  } catch (e) {
    if (isLocked(e)) return handleLock();
    if (isPinNeeded(e)) {
      pinConfirm("Synchroniser l'atelier « " + b.atelier.owner + "/" + b.atelier.repo + " »", async (pin) => {
        const res = await run(pin); closeModal(); toast(res && res.summary ? res.summary : "Synchronisé", "ok"); refreshProjectsView();
      });
    } else toast(cleanErr(e), "err");
  }
}

// projectCloneModal : cloner le dépôt atelier d'un projet sur ce poste.
function projectCloneModal(b) {
  openModal("Cloner l'atelier ici", `<div class="field">
    <p class="sub">Copier le dépôt atelier <b>${esc(b.atelier.owner)}/${esc(b.atelier.repo)}</b> dans un dossier (il sera créé).</p>
    <label class="form-label">Dossier de destination</label>
    <input id="pcl" class="inp" placeholder="C:\\work\\${esc(b.atelier.repo || "")}" />
    <div class="inline-error hidden" id="pcl-err"></div></div>`, async () => {
    const er = el("pcl-err");
    try {
      toast("Copie en cours…");
      await App().Clone(b.atelier.instance, b.atelier.owner, b.atelier.repo, el("pcl").value.trim());
      closeModal(); toast("Atelier copié sur votre poste", "ok"); refreshProjectsView();
    } catch (e) { er.textContent = cleanErr(e); er.classList.remove("hidden"); }
  });
  el("modal-ok").textContent = "Cloner";
}

// openProjectDetail : ouvre le détail d'un dépôt d'un projet (bascule sur sa connexion au besoin).
function openProjectDetail(instance, owner, repo, localPath, initialTab) {
  if (instance && instance !== state.instance) {
    state.instance = instance;
    const sel = el("instance-select"); if (sel) sel.value = instance;
    state.repos = null; state.repoSig = ""; updateRoleBadge();
  }
  state.detail = { full_name: owner + "/" + repo, owner, repo, has_remote: true, html_url: "", local_path: localPath || "", ref: "", tab: initialTab || "apercu", path: "", refs: [], tags: [], _remote: null, _local: null,
    from: "project", fromProject: state.projectName || "" };
  state.view = "detail"; render();
}

// bindProjectBoard : actions du tableau (délégation stable, résolution par nom de projet).
function bindProjectBoard(boards) {
  const byName = {}; boards.forEach((b) => byName[b.name] = b);
  const root = el("proj-board"); if (!root) return;
  root.onclick = (ev) => {
    const pr = ev.target.closest("[data-promote]");
    if (pr) return promoteWizard(byName[pr.dataset.promote], parseInt(pr.dataset.idx, 10), pr.dataset.label);
    const rc = ev.target.closest("[data-reconinst]"); if (rc) return reconnectModal(rc.dataset.reconinst);
    const rf = ev.target.closest("[data-refreshproj]"); if (rf) return manualProjectRefresh(rf.dataset.refreshproj, rf);
    const ep = ev.target.closest("[data-editproj]"); if (ep) return editProjectModal(byName[ep.dataset.editproj]);
    const av = ev.target.closest("[data-addvitrine]"); if (av) return editProjectModal(byName[av.dataset.addvitrine], { addVitrine: true });
    const sy = ev.target.closest("[data-sync]"); if (sy) return projectSync(byName[sy.dataset.sync]);
    const ptg = ev.target.closest("[data-publishtag]"); if (ptg) return publishVersionFlow(byName[ptg.dataset.publishtag], ptg.dataset.tag);
    const cl = ev.target.closest("[data-clone]"); if (cl) return projectCloneModal(byName[cl.dataset.clone]);
    const gpb = ev.target.closest("[data-gitpanel]");
    if (gpb) { const b = byName[gpb.dataset.proj]; if (b) gitPanelModal(b, gpb.dataset.gitpanel); return; }
    const cs = ev.target.closest("[data-consult]");
    if (cs) {
      const b = byName[cs.dataset.proj]; if (!b) return;
      const scope = cs.dataset.consult;
      // « consulter » ouvre le CONTENU du dépôt de cette colonne (aperçu/fichiers en ligne). Le panneau
      // git (branches/worktrees), lui, s'ouvre par son propre bouton « 🔧 Panneau git » (accordéon).
      if (scope === "local") return openProjectDetail(b.atelier.instance, b.atelier.owner, b.atelier.repo, b.local ? b.local.path : "", "apercu");
      if (scope === "atl") return openProjectDetail(b.atelier.instance, b.atelier.owner, b.atelier.repo, b.local ? b.local.path : "", "fichiers");
      if (scope.indexOf("prod:") === 0) { const p = (b.productions || [])[+scope.slice(5)]; if (p) return openProjectDetail(p.instance, p.owner, p.repo, "", "fichiers"); }
      return;
    }
    const dp = ev.target.closest("[data-delproj]");
    if (dp) {
      const nm = dp.dataset.delproj;
      confirmDelete({
        title: `Supprimer le projet « ${esc(nm)} » ?`,
        lead: `Le projet <b>${esc(nm)}</b> (le regroupement local ↔ atelier ↔ vitrine) sera retiré de SituLab.`,
        items: ["Le lien de projet et son organisation (icône, atelier, vitrines)"],
        safe: ["Aucun dépôt n'est supprimé, ni en local, ni sur les serveurs", "Vos clones et votre travail restent intacts"],
        confirmLabel: "Supprimer le projet",
        onConfirm: async () => { await App().RemoveProject(nm); toast("Projet supprimé", "ok"); state.view = "projects"; renderProjects(); },
      });
    }
  };
}

// promoteWizard : l'utilisateur DÉCIDE ce qu'il promeut — quelle version de quelle branche d'atelier,
// vers quelle branche de production — puis confirme au PIN. Aucune valeur implicite déclenchée seule.
async function promoteWizard(b, idx, label) {
  if (!b) return;
  if (!b.local || !b.local.path) {
    openModal("Clone requis", `<div class="field"><div class="callout warn">Pour promouvoir, l'atelier de ce projet doit d'abord être <b>cloné sur ce poste</b> (bouton « Cloner ici »). On promeut depuis le clone local, jamais à l'aveugle.</div></div>`, () => closeModal());
    el("modal-ok").textContent = "Compris"; return;
  }
  const path = b.local.path, prod = (b.productions || [])[idx] || {};
  let ci;
  const onOk = async () => {
    const er = el("promo-err"); if (!er || !ci) return;
    try {
      const pwMode = el("pw-mode"), pwNotes = el("pw-notes");
      const res = await App().ProjectPromote(b.name, idx, el("pw-src").value, el("pw-ver").value, el("pw-dst").value, (pwMode ? pwMode.value : "tag"), (pwNotes ? pwNotes.value : ""), ci.read());
      closeModal(); toast(res && res.summary ? res.summary : "Promu en production", "ok"); refreshProjectsView();
    } catch (e) { er.textContent = cleanErr(e); er.classList.remove("hidden"); ci.clear(); }
  };
  openModal("Promouvoir en production", `<div class="field"><div class="skeleton"></div></div>`, onOk);
  el("modal-ok").disabled = true; // tant que les listes ne sont pas chargées
  // Charge les branches d'atelier et les branches de la production cible.
  let atlBranches = [], prodBranches = [];
  try {
    const m = await App().BranchMatrix(path);
    atlBranches = ((m && m.branches) || []).filter((x) => x.has_remote).map((x) => x.name);
    prodBranches = ((await App().RepoBranches(prod.instance, prod.owner, prod.repo)) || []).map((x) => x.name);
  } catch (e) { el("modal-body").innerHTML = `<h3>Promouvoir en production</h3><div class="field"><div class="inline-error">${esc(cleanErr(e))}</div></div>`; return; }
  if (!atlBranches.length) atlBranches = ["main"];
  const atlDef = atlBranches.includes("main") ? "main" : atlBranches[0];
  const prodDef = prodBranches.includes("main") ? "main" : (prodBranches.includes("master") ? "master" : (prodBranches[0] || "main"));
  const opt = (v, sel) => `<option value="${esc(v)}"${v === sel ? " selected" : ""}>${esc(v)}</option>`;
  el("modal-body").innerHTML = `<h3 id="modal-title">Promouvoir en production</h3><div class="field">
    <p class="sub">Publiez une version <b>choisie</b> de l'atelier vers la production <b>${esc(label)}</b>, en une version propre.</p>
    <div class="callout warn">La production est une vitrine : rien n'est promu sans que vous ayez décidé quelle version et quelle branche.</div>
    <label>Branche de l'atelier (source)</label>
    <select class="select" id="pw-src">${atlBranches.map((x) => opt(x, atlDef)).join("")}</select>
    <label>Version à publier</label>
    <select class="select" id="pw-ver"><option>…</option></select>
    <label>Branche de la production (cible)</label>
    <select class="select" id="pw-dst">${prodBranches.map((x) => opt(x, prodDef)).join("")}</select>
    <label>Méthode</label>
    <select class="select" id="pw-mode">
      <option value="tag" selected>Version (code + tag)</option>
      <option value="code">Code seul (sans tag)</option>
      <option value="release">Version + Release</option>
    </select>
    <div id="pw-mode-help" class="set-note"></div>
    <div id="pw-notes-wrap" class="hidden"><label>Notes de version</label><textarea class="inp" id="pw-notes" rows="3" placeholder="Nouveautés de cette version…"></textarea></div>
    <label>PIN</label><div id="promo-pin"></div>
    <div class="inline-error hidden" id="promo-err"></div></div>`;
  // Explication de la méthode (promouvoir ≠ publier une Release) + champ notes réservé au mode release.
  const MODE_HELP = {
    code: "Met à jour la branche de la vitrine sans tag, aucune version ni Release créée.",
    tag: "Pousse le code + un tag de version. Sur GitHub, le tag déclenche la CI qui bâtit les installeurs et publie la Release (vérifiez Actions, la Release n'est pas automatique côté app).",
    release: "Pousse le code + un tag ET crée la Release (avec notes). Les installeurs restent bâtis par la CI.",
  };
  const onMode = () => {
    const m = el("pw-mode").value;
    el("pw-mode-help").textContent = MODE_HELP[m] || "";
    el("pw-notes-wrap").classList.toggle("hidden", m !== "release");
  };
  el("pw-mode").onchange = onMode; onMode();
  // Recharge les versions (tags) joignables à chaque changement de branche source.
  const loadVersions = async () => {
    const sel = el("pw-ver"); const src = el("pw-src").value;
    sel.innerHTML = `<option>…</option>`;
    let tags = [];
    try { tags = (await App().BranchTags(path, src)) || []; } catch (_) { tags = []; }
    const tip = `<option value="">pointe de « ${esc(src)} » (sans tag)</option>`;
    sel.innerHTML = tags.map((t, i) => `<option value="${esc(t)}"${i === 0 ? " selected" : ""}>${esc(t)}</option>`).join("") + tip;
  };
  el("pw-src").onchange = loadVersions;
  await loadVersions();
  ci = codeInput(el("promo-pin"), true, () => modalOk && modalOk(), true);
  el("modal-ok").disabled = false;
}

// ===================================================================================================
// Panneau git d'un projet (1.9.8) — branches + copies de travail (worktrees), MANIPULABLES en interface.
// Gestes LOCAUX (basculer, fusionner, supprimer, worktrees) : aucun PIN (le cœur garde la lecture seule).
// Supprimer une branche jamais fusionnée déclenche une alerte VISUELLE (le travail serait perdu).
// ===================================================================================================

// ---- Panneau git À ONGLETS (1.9.10) : un onglet par git — Local · Atelier · Vitrine ----
// Mêmes codes couleur que le graphe du dessus (--ok local, --accent atelier, --vitrine vitrine). Les
// 3 onglets NE sont PAS symétriques, c'est VOULU et rendu lisible : Local = établi (aucun PIN) ; Atelier
// = source partagée (supprimer une branche distante → PIN, branche par défaut protégée) ; Vitrine = prod
// publique (LECTURE + Promouvoir seulement — aucun geste destructif direct sur la prod, Règle 24).

// gpVitrineTargets : productions joignables (sans serveur en erreur), avec leur index d'ORIGINE (pour
// Promouvoir, qui indexe b.productions). gpActiveTab : onglet courant, retombe sur « local » si la
// vitrine demandée n'existe pas.
function gpVitrineTargets(b) {
  return (b.productions || []).map((p, i) => ({ ...p, origIdx: i })).filter((p) => !p.error);
}
function gpActiveTab(b) {
  const t = state.gpTab || "local";
  if (t === "vitrine" && !gpVitrineTargets(b).length) return "local";
  return t;
}

// gitPanelHTML : coquille à onglets. Le panneau existe même SANS clone local (les onglets distants lisent
// par API) ; c'est l'onglet Local qui invite à cloner si besoin. Rempli ensuite par fillGitTab.
function gitPanelHTML(b) {
  const active = gpActiveTab(b);
  const hasVitrine = gpVitrineTargets(b).length > 0;
  const tab = (id, ico, label) => `<button type="button" class="gp-tab gp-tab-${id}${active === id ? " on" : ""}" data-gptab="${id}">${ico}<span>${label}</span></button>`;
  const tabs = [tab("local", ZICON.desktop, "Local"), tab("atelier", ZICON.forgejo, "Atelier")];
  if (hasVitrine) tabs.push(tab("vitrine", ZICON.github, "Vitrine"));
  return `<div class="gitpanel" data-gp>
    <div class="gp-tabs" role="tablist">${tabs.join("")}</div>
    <div class="gp-tabcontent" id="gp-tabcontent"><div class="skeleton"></div></div>
  </div>`;
}

// gitPanelModal : ouvre le panneau git EN MODALE, pré-réglé sur la colonne cliquée (local/atelier/
// vitrine). Déclenché par le bouton « 🔧 Panneau git » de chaque colonne (1.18.2). Réutilise la même
// mécanique d'onglets (id proj-gitpanel : plus de panneau de ce nom sur la page, pas de collision).
function gitPanelModal(b, scope) {
  const tab = scope === "local" ? "local" : scope === "atl" ? "atelier" : "vitrine";
  const label = tab === "local" ? "Local" : tab === "atelier" ? "Atelier" : "Vitrine";
  state.gpTab = tab;
  openModal("Panneau git — " + label, `<div id="proj-gitpanel" class="gitpanel-modal">${gitPanelHTML(b)}</div>`, null);
  const card = document.querySelector("#modal .modal-card"); if (card) card.classList.add("gp-modal-wide");
  if (el("modal-ok")) el("modal-ok").classList.add("hidden");
  const root = el("proj-gitpanel"); if (!root) return;
  root.querySelectorAll(".gp-tab").forEach((x) => x.classList.toggle("on", x.dataset.gptab === tab));
  bindGitPanel(b, () => fillGitTab(b));
  fillGitTab(b);
}

// openGitPanelTab : ouvre (ou bascule) le panneau git EN ACCORDÉON sur l'onglet d'une colonne (P4).
// Déclenché par « consulter › » de chaque colonne. Masqué par défaut ; recliquer la même colonne ferme.
function openGitPanelTab(b, tab) {
  const gp = el("proj-gitpanel"); if (!gp) return;
  if (!gp.dataset.ready) { gp.innerHTML = gitPanelHTML(b); bindGitPanel(b, () => reloadProjectGit(b)); gp.dataset.ready = "1"; }
  const alreadyOpenHere = !gp.classList.contains("acc-collapsed") && state.gpTab === tab;
  if (alreadyOpenHere) { gp.classList.add("acc-collapsed"); return; } // re-clic sur la même colonne : on referme
  state.gpTab = tab;
  gp.classList.remove("acc-collapsed");
  gp.querySelectorAll(".gp-tab").forEach((x) => x.classList.toggle("on", x.dataset.gptab === tab));
  fillGitTab(b);
  gp.scrollIntoView({ behavior: "smooth", block: "nearest" });
}

// fillGitTab : remplit le contenu de l'onglet courant (local / atelier / vitrine).
async function fillGitTab(b) {
  const tab = gpActiveTab(b);
  if (tab === "atelier") return fillRemoteTab(b, "atelier");
  if (tab === "vitrine") return fillRemoteTab(b, "vitrine");
  return fillLocalTab(b);
}

// fillLocalTab : l'établi — branches locales (empreinte Local·Atelier·Vitrine + gestes sans PIN) et
// copies de travail (worktrees). Sans clone local → invite à cloner.
async function fillLocalTab(b) {
  const box = el("gp-tabcontent"); if (!box) return;
  const path = b.local && b.local.path;
  if (!path) {
    box.innerHTML = `<div class="gitpanel-empty">
      <div class="gpe-ico">${ico("desktop", 20)}</div>
      <div><b>Pas encore de clone sur ce poste ${helpDot("git-local")}</b>
      <p class="muted">Clonez l'atelier ici (« Cloner ici » ci-dessus) pour gérer branches et copies de travail.</p></div></div>`;
    return;
  }
  box.innerHTML = `
    <section class="gp-sec gp-coords">${gpCoordRow("Chemin local", path)}</section>
    <section class="gp-sec">
      <div class="gp-sec-h"><span class="gp-sec-t">⎇ Branches ${helpDot("git-local")}</span>
        <button class="btn btn-ghost btn-sm" data-gpnewbranch>${ico("plus", 14)} Nouvelle branche</button></div>
      <div class="gp-list" id="gp-branches"><div class="skeleton"></div></div>
    </section>
    <section class="gp-sec">
      <div class="gp-sec-h gp-wt-head">
        <button type="button" class="gp-wt-toggle collapsed" data-wttoggle><span class="gp-sec-t">${ico("folder", 15)} Copies de travail</span><span class="tag-pill2 gp-wt-pill" id="gp-wt-count" style="--tc:#64748b">…</span><span class="gp-chev">▾</span></button>
        <button class="btn btn-ghost btn-sm" data-gpnewwt>${ico("plus", 14)} Nouveau worktree</button></div>
      <div class="gp-list acc-collapsed" id="gp-worktrees"><div class="skeleton"></div></div>
    </section>`;
  const bbox = el("gp-branches");
  if (bbox) {
    try {
      const m = await App().BranchMatrix(path);
      const allBranches = (m && m.branches) || [];
      const branches = allBranches.filter((x) => x.has_local);
      // Cohérence avec le graphe du haut (1.16.4) : ce graphe montre TOUTES les branches (local ∪
      // atelier), ce panneau ne liste que les branches LOCALES. Une branche présente seulement sur
      // l'atelier (créée/poussée par un collègue, pas encore récupérée ici) semblait donc « manquer ».
      // On ne la masque plus en silence : on la signale et on renvoie vers l'onglet Atelier.
      const remoteOnly = allBranches.filter((x) => !x.has_local && x.has_remote);
      // Présence VITRINE par branche : best-effort réseau. On distingue HONNÊTEMENT « absente » (serveur
      // lu, branche non trouvée) de « inconnu » (serveur non joignable) — jamais de faux « absente ».
      const prods = (b.productions || []).filter((p) => !p.error);
      let vitNames = null, vitOk = true;
      if (prods.length) {
        vitNames = new Set();
        await Promise.all(prods.map(async (p) => {
          try { ((await App().RepoBranches(p.instance, p.owner, p.repo)) || []).forEach((x) => vitNames.add(x.name)); }
          catch (_) { vitOk = false; }
        }));
      }
      const vitState = (name) => !prods.length ? "none" : (vitNames.has(name) ? "present" : (vitOk ? "absent" : "unknown"));
      if (!el("gp-branches")) return;
      const note = remoteOnly.length
        ? `<div class="muted gp-remoteonly-note" style="padding:6px 2px;margin-top:4px">
             ＋ ${remoteOnly.length} branche${remoteOnly.length > 1 ? "s" : ""} seulement sur l'atelier (pas encore sur ce poste) :
             <button type="button" class="lnk" data-gptab="atelier">Voir dans l'onglet Atelier ›</button>
           </div>`
        : "";
      bbox.innerHTML = (branches.length
        ? branches.map((br) => branchRowHTML(br, vitState(br.name))).join("")
        : `<div class="muted" style="padding:6px 2px">Aucune branche locale.</div>`) + note;
    } catch (e) { if (el("gp-branches")) bbox.innerHTML = `<div class="muted" style="padding:6px 2px">Branches indisponibles : ${esc(cleanErr(e))}</div>`; }
  }
  const wbox = el("gp-worktrees");
  if (wbox) {
    try {
      const wts = (await App().GitWorktrees(path)) || [];
      wbox.innerHTML = wts.map(worktreeRowHTML).join("") || `<div class="muted" style="padding:6px 2px">Un seul dossier de travail.</div>`;
      const pill = el("gp-wt-count"); if (pill) pill.textContent = wts.length ? (wts.length + 1) + " copies" : "Copie unique";
    } catch (e) { if (el("gp-worktrees")) wbox.innerHTML = `<div class="muted" style="padding:6px 2px">Copies indisponibles : ${esc(cleanErr(e))}</div>`; const pill = el("gp-wt-count"); if (pill) pill.textContent = "?"; }
  }
}

// fillRemoteTab : onglet ATELIER (source partagée, suppression distante sous PIN) ou VITRINE (prod :
// LECTURE + Promouvoir). Les branches distantes sont lues par API (RepoBranches). Pour l'atelier, la
// branche par défaut (récupérée via reposOf, en cache) est protégée : pas de bouton « supprimer ».
async function fillRemoteTab(b, which) {
  const box = el("gp-tabcontent"); if (!box) return;
  const atelier = which === "atelier";
  const targets = atelier ? (b.atelier ? [{ ...b.atelier, origIdx: -1 }] : []) : gpVitrineTargets(b);
  const note = atelier
    ? `<div class="gp-scope-note gp-note-atelier"><span class="gp-sn-ico">${ZICON.forgejo}</span> <b>Atelier</b> : source de vérité partagée ${helpDot("git-atelier")}</div>`
    : `<div class="gp-scope-note gp-note-vitrine"><span class="gp-sn-ico">${ZICON.github}</span> <b>Vitrine</b> : production publique, lecture seule ${helpDot("git-vitrine")}</div>`;
  if (!targets.length) {
    box.innerHTML = note + `<div class="muted" style="padding:8px 2px">${atelier ? "Aucun atelier défini pour ce projet." : "Aucune vitrine reliée."}</div>`;
    return;
  }
  box.innerHTML = note + `<div id="gp-remote-groups"><div class="skeleton"></div></div>`;
  const groups = await Promise.all(targets.map(async (t) => {
    let branches = [], err = "", def = "", tags = {};
    try {
      branches = (await App().RepoBranches(t.instance, t.owner, t.repo)) || [];
      if (atelier) { try { const rp = (await reposOf(t.instance)).find((r) => r.full_name === t.owner + "/" + t.repo); def = (rp && rp.default_branch) || ""; } catch (_) {} }
      // Correspondance exacte pointe↔version : on bâtit SHA → nom de tag (premier rencontré). Honnête :
      // on ne pourra afficher la version que si la pointe de branche EST exactement ce tag (best-effort).
      try { for (const x of (await App().RepoTags(t.instance, t.owner, t.repo)) || []) { if (x.sha && !tags[x.sha]) tags[x.sha] = x.name; } } catch (_) {}
    } catch (e) { err = cleanErr(e); }
    return { t, branches, err, def, tags };
  }));
  const gb = el("gp-remote-groups"); if (!gb) return;
  gb.innerHTML = groups.map((g) => remoteGroupHTML(g, which, b)).join("");
}

// remoteGroupHTML : un dépôt distant (atelier ou une vitrine) = en-tête + liste de branches. Vitrine :
// bouton « Promouvoir → » (reprend le tunnel existant). Atelier : suppression distante par branche.
function remoteGroupHTML(g, which, b) {
  const atelier = which === "atelier";
  const ico = atelier ? ZICON.forgejo : ZICON.github;
  const promo = !atelier ? `<button class="btn btn-primary btn-sm" data-gppromote="${esc(b.name)}" data-pidx="${g.t.origIdx}" data-plabel="${esc(g.t.owner + "/" + g.t.repo)}">Promouvoir →</button>` : "";
  const head = `<div class="gp-remote-h">${ico}<b>${esc(g.t.owner)}/${esc(g.t.repo)}</b> <span class="muted">${esc(g.t.instance)}</span>${promo}</div>`;
  const webU = repoWebURLFor(g.t.instance, g.t.owner, g.t.repo);
  const cloneU = repoCloneURLFor(g.t.instance, g.t.owner, g.t.repo);
  const coords = (webU || cloneU) ? `<div class="gp-coords">${gpCoordRow("Page du dépôt", webU)}${gpCoordRow("URL de clone", cloneU)}</div>` : "";
  if (g.err) return `<div class="gp-remote-group gp-remote-${which}">${head}${coords}<div class="muted" style="padding:6px 2px">Branches indisponibles : ${esc(g.err)}</div></div>`;
  const rows = g.branches.length ? g.branches.map((br) => remoteBranchRowHTML(br, g, which)).join("") : `<div class="muted" style="padding:6px 2px">Aucune branche.</div>`;
  return `<div class="gp-remote-group gp-remote-${which}">${head}${coords}<div class="gp-list">${rows}</div></div>`;
}

// remoteBranchRowHTML : une branche distante. La branche par défaut porte un badge et N'EST PAS
// supprimable. La suppression (atelier uniquement) est sous PIN.
function remoteBranchRowHTML(br, g, which) {
  const isDefault = g.def ? br.name === g.def : (br.name === "main" || br.name === "master");
  const tag = isDefault ? `<span class="gp-badge" title="branche par défaut, protégée">par défaut</span>` : "";
  const del = (which === "atelier" && !isDefault)
    ? `<button class="icon-del" data-gprdel="${esc(br.name)}" data-inst="${esc(g.t.instance)}" data-owner="${esc(g.t.owner)}" data-repo="${esc(g.t.repo)}" data-scope="atelier" title="Supprimer la branche distante « ${esc(br.name)} »" aria-label="Supprimer la branche distante « ${esc(br.name)} »">${ICO_TRASH}</button>`
    : "";
  const date = (br.commit_date || "").slice(0, 10);
  const ver = gpVerChip((g.tags && br.commit_sha) ? g.tags[br.commit_sha] : "", 0, true);
  return `<div class="gp-row">
    <div class="gp-row-main"><span class="gp-bname">⎇ ${esc(br.name)}</span> ${ver}${tag}</div>
    <div class="gp-row-bits">${date ? `<small class="muted">${esc(date)}</small>` : ""}</div>
    <div class="gp-row-acts">${del}</div>
  </div>`;
}

// deleteRemoteBranchFlow : supprimer une branche DISTANTE (atelier). PIN requis (pinConfirm gère le mode
// lecture seule + saisie). La branche par défaut est déjà écartée côté UI, et re-refusée côté cœur.
function deleteRemoteBranchFlow(d, reload) {
  pinConfirm(`Supprimer la branche distante « ${d.branch} » sur l'atelier ${d.owner}/${d.repo} : elle disparaîtra pour toute l'équipe. (Les clones locaux et la vitrine ne sont pas touchés.)`, async (pin) => {
    await App().DeleteRemoteBranch(d.inst, d.owner, d.repo, d.branch, pin);
    closeModal(); toast("Branche distante « " + d.branch + " » supprimée", "ok"); reload();
  });
}

// scopeTrioHTML : trio de pastilles « où vit la branche » — Local · Atelier · Vitrine. Réutilise le
// langage visuel du graphe (icônes poste/forgejo/github). pleine = présente, éteinte = absente, « ? » =
// inconnu (serveur non joignable → jamais de faux « absente »). vitrine "none" → pastille vitrine masquée.
function scopeTrioHTML(local, atelier, vitrine) {
  // gp-pip-<kind> porte la couleur d'EMPLACEMENT (local=cyan · atelier=rose · vitrine=violet), distincte
  // de la palette d'état, pour qu'on identifie l'emplacement d'un coup d'œil sans confusion.
  const kindCls = { desktop: "gp-pip-local", forgejo: "gp-pip-atelier", github: "gp-pip-vitrine" };
  const pip = (kind, on, label, unknown) => `<span class="gp-pip ${kindCls[kind] || ""} ${on ? "on" : (unknown ? "unknown" : "off")}" title="${esc(label)}">${ZICON[kind]}${unknown ? `<span class="gp-pip-q">?</span>` : ""}</span>`;
  const out = [
    pip("desktop", !!local, local ? "présente sur ce poste (local)" : "absente de ce poste"),
    pip("forgejo", !!atelier, atelier ? "présente sur l'atelier" : "absente de l'atelier"),
  ];
  if (vitrine && vitrine !== "none") {
    out.push(pip("github", vitrine === "present",
      vitrine === "present" ? "présente sur la vitrine" : (vitrine === "unknown" ? "vitrine : état inconnu (serveur non joignable)" : "absente de la vitrine"),
      vitrine === "unknown"));
  }
  return `<span class="gp-scope" aria-hidden="true">${out.join("")}</span>`;
}

// gpVerChip : puce « 🏷 version » d'une branche. ahead>0 → « 🏷 v1.9.10 +N » (N commits APRÈS la version).
// exactOnly=true (onglets distants) : on n'affiche que si la pointe est PILE sur un tag (match SHA), car
// l'API distante ne permet pas de calculer honnêtement l'écart ; vide sinon.
function gpVerChip(name, ahead, exactOnly) {
  if (!name) return "";
  const n = ahead | 0;
  if (exactOnly && n > 0) return "";
  const txt = n > 0 ? `${esc(name)} +${n}` : esc(name);
  const title = n > 0 ? `${n} commit(s) après la version ${name}` : `pile sur la version ${name}`;
  return `<span class="gp-ver ${n > 0 ? "gp-ver-ahead" : "gp-ver-exact"}" title="${esc(title)}">${ico("tag", 13)} ${txt}</span>`;
}

// branchRowHTML : une ligne de branche locale, avec son EMPREINTE (trio Local·Atelier·Vitrine), son état
// et ses actions. Le trio répond à « où vit cette branche » AVANT toute suppression. Une branche NON
// fusionnée (hors courante) porte un badge d'avertissement. `vitrine` : present|absent|unknown|none.
function branchRowHTML(br, vitrine) {
  vitrine = vitrine || "none";
  const cur = br.current ? `<span class="gp-cur" title="branche courante de ce dossier">● ici</span>` : "";
  const ver = gpVerChip(br.local_version, br.local_ver_ahead, false);
  const bits = [];
  if (br.ahead) bits.push(`<span class="gp-ahead" title="${br.ahead} commit(s) d'avance sur l'atelier (non publiés)">↑${br.ahead}</span>`);
  if (br.behind) bits.push(`<span class="gp-behind" title="${br.behind} commit(s) de retard sur l'atelier">↓${br.behind}</span>`);
  const scope = scopeTrioHTML(true, !!br.has_remote, vitrine);
  let badge = "";
  if (!br.current) {
    badge = br.merged
      ? `<span class="gp-badge gp-merged" title="fusionnée dans l'intégration, sûre à supprimer">fusionnée</span>`
      : `<span class="gp-badge gp-unmerged" title="jamais fusionnée : la supprimer perdrait son travail">non fusionnée</span>`;
  }
  const acts = br.current ? "" : `
    <button class="lnk" data-gpswitch="${esc(br.name)}">Basculer</button>
    <button class="lnk" data-gpmerge="${esc(br.name)}" title="fusionner « ${esc(br.name)} » dans la branche courante">Fusionner ici</button>
    <button class="lnk" data-gprebase="${esc(br.name)}" title="rebaser la branche courante sur « ${esc(br.name)} » (historique linéaire)">Rebaser ici</button>
    <button class="icon-del" data-gpdel="${esc(br.name)}" data-merged="${br.merged ? "1" : "0"}" data-atelier="${br.has_remote ? "1" : "0"}" data-vitrine="${esc(vitrine)}" data-ahead="${br.ahead || 0}" title="Supprimer la branche « ${esc(br.name)} »" aria-label="Supprimer la branche « ${esc(br.name)} »">${ICO_TRASH}</button>`;
  return `<div class="gp-row">
    <div class="gp-row-main">${scope}<span class="gp-bname">⎇ ${esc(br.name)}</span> ${ver}${cur}${badge}</div>
    <div class="gp-row-bits">${bits.join(" ")}${br.author ? ` <small class="muted">· ${esc(br.author)}</small>` : ""}</div>
    <div class="gp-row-acts">${acts}</div>
  </div>`;
}

// worktreeRowHTML : une ligne de worktree. Le worktree PRINCIPAL ne se retire pas (c'est le dépôt).
function worktreeRowHTML(w) {
  const main = w.main ? `<span class="gp-badge">principal</span>` : "";
  const lock = w.locked ? `<span class="gp-badge" title="worktree verrouillé">${ico("lock", 13)}</span>` : "";
  const br = w.branch ? `⎇ ${esc(w.branch)}` : (w.detached ? "<span class='muted'>(détaché)</span>" : (w.bare ? "<span class='muted'>(nu)</span>" : ""));
  const rm = w.main ? "" : `<button class="icon-del" data-gpwtrm="${esc(w.path)}" title="Retirer ce worktree (son dossier sera supprimé)" aria-label="Retirer ce worktree">${ICO_TRASH}</button>`;
  return `<div class="gp-row">
    <div class="gp-row-main"><span class="gp-wfolder" title="${esc(w.path)}">${ico("folder", 14)} ${esc(folderOf(w.path))}</span> ${main}${lock}</div>
    <div class="gp-row-bits">${br}</div>
    <div class="gp-row-acts">${rm}</div>
  </div>`;
}

// bindGitPanel : délégation des actions du panneau À ONGLETS. refresh() re-remplit l'onglet courant
// après un geste (et, câblé depuis le détail d'un projet, rafraîchit aussi le graphe au-dessus). Ne
// dépend PAS d'un clone local : les onglets distants et le changement d'onglet marchent sans clone ;
// les gestes locaux ne sont câblés que si leurs boutons existent (onglet Local avec clone).
function bindGitPanel(b, refresh) {
  const root = el("proj-gitpanel"); if (!root) return;
  const reload = refresh || (() => fillGitTab(b));
  const path = b.local && b.local.path;
  root.onclick = async (ev) => {
    const cp = ev.target.closest("[data-gpcopy]"); // copier un chemin/URL de dépôt (1.22.14)
    if (cp) {
      try { await navigator.clipboard.writeText(cp.dataset.gpcopy); toast("Copié", "ok"); }
      catch (_) { toast("Copie impossible, sélectionnez le texte puis Ctrl+C", "err"); }
      return;
    }
    const wt = ev.target.closest("[data-wttoggle]"); // copies de travail repliables (P4)
    if (wt) { const box = el("gp-worktrees"); if (box) box.classList.toggle("acc-collapsed"); wt.classList.toggle("collapsed"); return; }
    // Changement d'onglet (bascule la classe active + remplit).
    const tb = ev.target.closest("[data-gptab]");
    if (tb) {
      state.gpTab = tb.dataset.gptab;
      root.querySelectorAll(".gp-tab").forEach((x) => x.classList.toggle("on", x.dataset.gptab === state.gpTab));
      return fillGitTab(b);
    }
    // Onglets DISTANTS : suppression (atelier, PIN) et Promouvoir (vitrine).
    const rdl = ev.target.closest("[data-gprdel]");
    if (rdl) return deleteRemoteBranchFlow({ branch: rdl.dataset.gprdel, inst: rdl.dataset.inst, owner: rdl.dataset.owner, repo: rdl.dataset.repo }, reload);
    const pr = ev.target.closest("[data-gppromote]");
    if (pr) return promoteWizard(b, parseInt(pr.dataset.pidx, 10), pr.dataset.plabel);
    // Onglet LOCAL (ces boutons n'existent que s'il y a un clone).
    if (!path) return;
    const sw = ev.target.closest("[data-gpswitch]");
    if (sw) {
      try { await App().GitSwitchBranch(path, sw.dataset.gpswitch); toast("Sur la branche « " + sw.dataset.gpswitch + " »", "ok"); reload(); }
      catch (e) { if (isLocked(e)) return handleLock(); toast(cleanErr(e), "err"); }
      return;
    }
    const mg = ev.target.closest("[data-gpmerge]"); if (mg) return mergeBranchFlow(path, mg.dataset.gpmerge, reload);
    const rb = ev.target.closest("[data-gprebase]"); if (rb) return rebaseBranchFlow(path, rb.dataset.gprebase, reload);
    const dl = ev.target.closest("[data-gpdel]");
    if (dl) return deleteBranchFlow(path, dl.dataset.gpdel, {
      merged: dl.dataset.merged === "1",
      atelier: dl.dataset.atelier === "1",
      vitrine: dl.dataset.vitrine,
      ahead: parseInt(dl.dataset.ahead || "0", 10),
    }, reload);
    const nb = ev.target.closest("[data-gpnewbranch]"); if (nb) return newBranchModal(path, reload);
    const nw = ev.target.closest("[data-gpnewwt]"); if (nw) return addWorktreeModal(b, reload);
    const wr = ev.target.closest("[data-gpwtrm]"); if (wr) return removeWorktreeFlow(path, wr.dataset.gpwtrm, reload);
  };
}

// newBranchModal : créer une branche locale (et basculer dessus).
function newBranchModal(path, reload) {
  openModal("Nouvelle branche", `<div class="field">
    <label>Nom de la branche</label><input id="nb-name" class="inp" placeholder="ex. feat/ma-fonction" autocomplete="off" />
    <div class="inline-error hidden" id="nb-err"></div></div>`, async () => {
    const name = (el("nb-name").value || "").trim(); const er = el("nb-err");
    if (!name) { er.textContent = "Donnez un nom."; er.classList.remove("hidden"); return; }
    try { await App().GitCreateBranch(path, name); closeModal(); toast("Branche « " + name + " » créée", "ok"); reload(); }
    catch (e) { er.textContent = cleanErr(e); er.classList.remove("hidden"); }
  });
  el("modal-ok").textContent = "Créer";
  const i = el("nb-name"); if (i) { i.focus(); i.onkeydown = (e) => { if (e.key === "Enter") modalOk(); }; }
}

// mergeBranchFlow : fusionner une branche dans la courante. Conflit → message guidé + « annuler la fusion ».
function mergeBranchFlow(path, branch, reload) {
  openModal("Fusionner une branche", `<div class="field">
    <div class="callout">Fusionner <b>⎇ ${esc(branch)}</b> dans la branche <b>courante</b> de ce dossier.</div>
    <p class="sub">La branche courante reçoit les commits de « ${esc(branch)} ». En cas de conflit, SituLab vous guidera.</p></div>`, async () => {
    try { await App().GitMerge(path, branch); closeModal(); toast("Fusionné", "ok"); reload(); }
    catch (e) {
      closeModal();
      const msg = cleanErr(e);
      if (/conflit|conflict/i.test(msg)) {
        openModal("Conflit de fusion", `<div class="field"><div class="callout warn">La fusion a rencontré un <b>conflit</b>. Résolvez les fichiers en conflit puis enregistrez, ou annulez la fusion pour revenir en arrière.</div></div>`, async () => {
          try { await App().GitMergeAbort(path); closeModal(); toast("Fusion annulée", "ok"); reload(); }
          catch (e2) { toast(cleanErr(e2), "err"); }
        });
        el("modal-ok").textContent = "Annuler la fusion"; el("modal-ok").classList.add("danger-btn");
      } else { toast(msg, "err"); }
    }
  });
  el("modal-ok").textContent = "Fusionner";
}

// rebaseBranchFlow : rejouer la branche COURANTE au sommet de `base` (git rebase base) — réaligner une
// branche de travail sur l'atelier à jour, en gardant un historique linéaire. Geste 100 % local (pas de
// PIN). Conflit → message guidé + « annuler le rebase » (retour à l'état d'avant).
function rebaseBranchFlow(path, base, reload) {
  openModal("Rebaser la branche courante", `<div class="field">
    <div class="callout">Rebaser la branche <b>courante</b> de ce dossier sur <b>⎇ ${esc(base)}</b>.</div>
    <p class="sub">Les commits de la branche courante sont <b>rejoués au sommet</b> de « ${esc(base)} » (historique linéaire). En cas de conflit, SituLab vous guidera. À réserver à une branche de travail non partagée.</p></div>`, async () => {
    try { await App().GitRebase(path, base); closeModal(); toast("Branche rebasée sur « " + base + " »", "ok"); reload(); }
    catch (e) {
      closeModal();
      const msg = cleanErr(e);
      if (/conflit|conflict/i.test(msg)) {
        // Deux issues : POURSUIVRE (git rebase --continue, après résolution + enregistrement des fichiers)
        // ou ANNULER (git rebase --abort, retour à l'état d'avant). L'ancienne version n'offrait QUE
        // l'annulation, en contradiction avec son propre texte « poursuivez le rebase ».
        openModal("Conflit de rebase", `<div class="field"><div class="callout warn">Le rebase a rencontré un <b>conflit</b>. Résolvez les fichiers en conflit dans votre éditeur, <b>enregistrez-les</b>, puis <b>Poursuivre</b>. Ou <b>Annuler</b> pour revenir à l'état d'avant.</div><div class="inline-error hidden" id="rbc-err"></div></div>`, async () => {
          const er = el("rbc-err");
          try { await App().GitRebaseContinue(path); closeModal(); toast("Rebase poursuivi et terminé", "ok"); reload(); }
          catch (e2) {
            const m2 = cleanErr(e2);
            if (er) { er.textContent = /conflit|conflict/i.test(m2) ? "Il reste des conflits non résolus. Résolvez-les et enregistrez, puis réessayez." : m2; er.classList.remove("hidden"); }
          }
        });
        el("modal-ok").textContent = "Poursuivre le rebase";
        const cx = el("modal-cancel");
        if (cx) {
          cx.textContent = "Annuler le rebase"; cx.classList.remove("hidden");
          cx.onclick = async () => {
            try { await App().GitRebaseAbort(path); closeModal(); toast("Rebase annulé", "ok"); reload(); }
            catch (e3) { toast(cleanErr(e3), "err"); }
          };
        }
      } else { toast(msg, "err"); }
    }
  });
  el("modal-ok").textContent = "Rebaser";
}

// deleteBranchFlow : supprimer une branche LOCALE, avec un message CONSCIENT DE LA PORTÉE (où la branche
// survit). scope = {merged, atelier(bool), vitrine(present|absent|unknown|none), ahead(int)}. Quatre cas
// honnêtes : (A) vit aussi sur atelier/vitrine sans commit local en attente → serein, rien perdu ;
// (B) idem mais des commits locaux non publiés → prudent, perte réelle ; (C) locale seule mais fusionnée
// → doux ; (D) locale seule jamais fusionnée → alerte forte. Geste 100 % local (pas de PIN).
function deleteBranchFlow(path, branch, scope, reload) {
  scope = scope || {};
  const onAtelier = !!scope.atelier, onVitrine = scope.vitrine === "present";
  const elsewhere = onAtelier || onVitrine, aheadLost = (scope.ahead || 0) > 0;
  const where = [onAtelier ? "l'atelier" : null, onVitrine ? "la vitrine" : null].filter(Boolean);
  const whereTxt = where.length === 2 ? "l'atelier et la vitrine" : (where[0] || "");

  const doDelete = async (force) => {
    try { await App().GitDeleteBranch(path, branch, force); closeModal(); toast("Branche « " + branch + " » supprimée", "ok"); reload(); }
    catch (e) {
      const msg = cleanErr(e);
      // Repli : si git refuse (branche non fusionnée détectée côté git) et qu'elle ne vit pas ailleurs,
      // bascule sur l'alerte forte. Sinon on force (le travail existe sur atelier/vitrine).
      if (!force && /fusionn|not fully merged|merged/i.test(msg)) {
        if (elsewhere && !aheadLost) return doDelete(true);
        closeModal(); return unmergedAlert();
      }
      toast(msg, "err");
    }
  };
  const unmergedAlert = () => {
    openModal("Supprimer une branche NON fusionnée ?", `<div class="field">
      <div class="danger-hero"><div class="dh-ico">${ico("trash", 22)}</div><div class="dh-burst">${ico("warning", 16)}</div></div>
      <div class="callout danger"><b>« ${esc(branch)} » n'existe que sur ce poste et n'a jamais été fusionnée.</b><br>Son travail n'existe nulle part ailleurs : le supprimer, c'est le <b>perdre définitivement</b>.</div>
      <p class="sub">Si vous en êtes sûr·e, confirmez. Sinon, fusionnez-la d'abord (« fusionner ici »).</p></div>`, () => doDelete(true));
    el("modal-ok").textContent = "Supprimer quand même"; el("modal-ok").classList.add("danger-btn");
  };

  // (A) Vit aussi sur atelier/vitrine, rien en attente localement → serein.
  if (elsewhere && !aheadLost) {
    openModal("Supprimer la copie locale ?", `<div class="field">
      <div class="callout ok"><b>⎇ ${esc(branch)}</b> existe aussi sur <b>${whereTxt}</b>.<br>Vous retirez seulement la copie de <b>ce poste</b>, re-clonable à tout moment. <b>Aucun travail n'est perdu.</b></div>
      <div class="gp-del-scope">Où vit la branche : ${scopeTrioHTML(true, onAtelier, scope.vitrine)}</div></div>`, () => doDelete(true));
    el("modal-ok").textContent = "Retirer la copie locale";
    return;
  }
  // (B) Vit ailleurs MAIS des commits locaux ne sont pas encore publiés → perte réelle.
  if (elsewhere && aheadLost) {
    openModal("⚠ Commits locaux non publiés", `<div class="field">
      <div class="callout warn"><b>« ${esc(branch)} » a ${scope.ahead} commit(s) d'avance</b> qui ne sont <b>pas encore</b> sur ${whereTxt}.<br>Supprimer la copie locale maintenant <b>perdrait ces ${scope.ahead} commit(s)</b> : la version de ${whereTxt} est plus ancienne.</div>
      <p class="sub">Pour les garder, publiez d'abord (« Synchroniser »). Sinon, confirmez la perte.</p></div>`, () => doDelete(true));
    el("modal-ok").textContent = "Supprimer malgré la perte"; el("modal-ok").classList.add("danger-btn");
    return;
  }
  // (C) Locale seule, mais fusionnée dans l'intégration → aucun travail perdu.
  if (scope.merged) {
    openModal("Supprimer la branche ?", `<div class="field"><div class="callout">La branche <b>⎇ ${esc(branch)}</b> n'existe que sur ce poste, mais elle est <b>fusionnée dans l'intégration</b> : la supprimer ne perd aucun travail.</div></div>`, () => doDelete(false));
    el("modal-ok").textContent = "Supprimer"; el("modal-ok").classList.add("danger-btn");
    return;
  }
  // (D) Locale seule, jamais fusionnée → alerte forte.
  unmergedAlert();
}

// addWorktreeModal : créer un worktree (autre dossier, autre branche, même historique). Option « nouvelle
// branche » pour démarrer une ligne de travail neuve (ex. une session IA parallèle).
function addWorktreeModal(b, reload) {
  const path = b.local.path;
  openModal("Nouveau worktree", `<div class="field">
    <p class="sub">Un worktree ouvre une <b>autre branche</b> dans un <b>autre dossier</b>, en partageant l'historique de ce dépôt. Idéal pour travailler en parallèle sans re-cloner.</p>
    <label>Dossier du worktree (sera créé)</label>
    <input id="wt-dir" class="inp" placeholder="C:\\work\\${esc((b.atelier && b.atelier.repo) || "projet")}-parallele" autocomplete="off" />
    <label style="margin-top:8px">Branche</label>
    <input id="wt-branch" class="inp" placeholder="ex. feat/essai" autocomplete="off" />
    <label class="set-row toggle" style="margin-top:8px"><div class="set-row-l">Créer une nouvelle branche <small>sinon, extraire une branche existante</small></div>
      <span class="switch"><input id="wt-new" type="checkbox" checked /><span class="track"></span></span></label>
    <div class="inline-error hidden" id="wt-err"></div></div>`, async () => {
    const dir = (el("wt-dir").value || "").trim(), branch = (el("wt-branch").value || "").trim(), neuf = el("wt-new").checked, er = el("wt-err");
    if (!dir || !branch) { er.textContent = "Indiquez un dossier et une branche."; er.classList.remove("hidden"); return; }
    try { await App().GitWorktreeAdd(path, dir, branch, neuf); closeModal(); toast("Worktree créé", "ok"); reload(); }
    catch (e) { er.textContent = cleanErr(e); er.classList.remove("hidden"); }
  });
  el("modal-ok").textContent = "Créer le worktree";
}

// removeWorktreeFlow : retirer un worktree (son dossier est supprimé). Si modifications non enregistrées,
// git refuse → on propose le retrait forcé.
function removeWorktreeFlow(path, wtPath, reload) {
  const doRemove = async (force) => {
    try { await App().GitWorktreeRemove(path, wtPath, force); closeModal(); toast("Worktree retiré", "ok"); reload(); }
    catch (e) {
      const msg = cleanErr(e);
      if (!force && /modif|dirty|contains modified|use --force/i.test(msg)) {
        closeModal();
        openModal("Worktree avec des modifications", `<div class="field"><div class="callout warn">Ce worktree a des <b>modifications non enregistrées</b>. Le retirer de force les <b>perdra</b>.</div></div>`, () => doRemove(true));
        el("modal-ok").textContent = "Retirer de force"; el("modal-ok").classList.add("danger-btn");
        return;
      }
      toast(msg, "err");
    }
  };
  openModal("Retirer ce worktree ?", `<div class="field"><div class="callout warn">Le dossier <b>${esc(folderOf(wtPath))}</b> sera <b>supprimé</b> de ce poste. L'historique du dépôt n'est pas touché.</div></div>`, () => doRemove(false));
  el("modal-ok").textContent = "Retirer"; el("modal-ok").classList.add("danger-btn");
}

// refreshProjectsView : re-rendu de la bonne vue selon qu'on est sur l'accueil « classeurs » ou dans
// le détail d'un projet. Utilisé par les actions partagées (sync, promote, clone, modifier).
function refreshProjectsView() {
  if (state.view === "project" && state.projectName) renderProject(state.projectName);
  else renderProjects();
}

// classeurVerdict : un mot d'état HONNÊTE, déduit du SEUL clone local (aucun réseau). « à jour » n'est
// pas affirmé (il exigerait le serveur) : on parle du clone (propre / en cours / à publier / en retard).
function classeurVerdict(p) {
  const loc = p.local;
  if (!loc) return { tone: "muted", label: "non cloné ici" };
  if (!loc.clean) return { tone: "wip", label: "travail en cours" };
  if (loc.ahead && loc.behind) return { tone: "wip", label: "à réunir" };
  if (loc.ahead) return { tone: "accent", label: "à publier ↑" + loc.ahead };
  if (loc.behind) return { tone: "warn", label: "en retard ↓" + loc.behind };
  return { tone: "ok", label: "propre" };
}

// chealthHTML : glyphe de santé COMPACT et STATIQUE (jamais de pulse : il dit « dernier état connu »).
// Triptyque Local · Atelier · Vitrine, lu 100% sans réseau : présence (plein / pointillé), état du clone
// local (couleur), nombre de vitrines (compteur violet = identité production). aria porté par le classeur.
function chealthHTML(p) {
  const loc = p.local;
  const localState = !loc ? "absent" : (!loc.clean ? "dirty" : (loc.ahead ? "ahead" : (loc.behind ? "behind" : "clean")));
  const vit = (p.vitrines || 0) > 0 ? "1" : "0";
  // Delta local↔atelier porté PAR LE SEGMENT (1.12) : sens + nombre lisibles d'un coup d'œil, sans texte.
  // ↑N = le poste est en avance (à publier) · ↓N = l'atelier est en avance (à récupérer) · ⇅ = divergé.
  let segState = "off", segTxt = "", segTitle = "";
  if (loc) {
    if (loc.ahead && loc.behind) { segState = "div"; segTxt = "⇅"; segTitle = `divergé : poste +${loc.ahead}, atelier +${loc.behind}`; }
    else if (loc.ahead) { segState = "ahead"; segTxt = "↑" + loc.ahead; segTitle = `le poste est en avance de ${loc.ahead} (à publier vers l'atelier)`; }
    else if (loc.behind) { segState = "behind"; segTxt = "↓" + loc.behind; segTitle = `l'atelier est en avance de ${loc.behind} (à récupérer sur le poste)`; }
    else if (!loc.clean) { segState = "dirty"; segTitle = "modifications non enregistrées sur le poste"; }
    else { segState = "ok"; segTitle = "poste et atelier alignés"; }
  }
  return `<span class="chealth" aria-hidden="true">
    <span class="chealth-node" data-role="local" data-state="${localState}"></span>
    <span class="chealth-seg" data-on="${loc ? "1" : "0"}" data-delta="${segState}" title="${esc(segTitle)}">${segTxt ? `<span class="chealth-delta">${segTxt}</span>` : ""}</span>
    <span class="chealth-node" data-role="atelier" data-state="on"></span>
    <span class="chealth-seg" data-on="${vit}"></span>
    <span class="chealth-node" data-role="vitrine" data-state="${vit === "1" ? "on" : "absent"}"></span>
    ${(p.vitrines || 0) > 0 ? `<span class="chealth-count">×${p.vitrines}</span>` : ""}
  </span>`;
}

// classeurCardHTML : un projet = un classeur à onglet (même langage visuel que la carte détail .pboard).
// Onglet = icône + nom ; corps = atelier + glyphe de santé + verdict. Le classeur entier ouvre le détail.
// NAV_ICO : les pictos SVG identiques au menu principal, pour les titres de chapitres de Dépôts git.
const NAV_ICO = {
  kernel: `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"><path d="M12 3 3 7.5v9L12 21l9-4.5v-9L12 3Z"/><path d="M12 12 3 7.5M12 12l9-4.5M12 12v9"/></svg>`,
  spokes: `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="2.3"/><ellipse cx="12" cy="12" rx="9.2" ry="4.3" transform="rotate(-28 12 12)"/><circle cx="20" cy="8" r="1.5" fill="currentColor" stroke="none"/></svg>`,
  git: `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"><circle cx="6" cy="5" r="2.2"/><circle cx="6" cy="19" r="2.2"/><circle cx="18" cy="8.5" r="2.2"/><path d="M6 7.2v9.6M18 10.7c0 3.1-2.2 4.9-5.2 4.9H6"/></svg>`,
};
// TAG_ICO : étiquette (tag projet) pour les chapitres de classement.
const TAG_ICO = `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"><path d="M3 12V5a2 2 0 0 1 2-2h7l9 9-9 9-9-9Z"/><circle cx="8" cy="8" r="1.4"/></svg>`;

// --- Boucle d'interaction git ↔ WebDAV (v1.22.10) -------------------------------------------------
// Un projet publié en ligne via WebDAV le MONTRE sur sa carte (page Dépôts git), et le badge ouvre le
// dépôt WebDAV au bon dossier. Réciproquement, la cartographie WebDAV ouvre le dépôt git dans SituLab.
// L'index inverse (dépôt git → où publié) vient du cœur (App().SFTPGitLinks), chargé en fond.

// normGitURL : réduit une URL git (https/ssh/scp) à « host/owner/repo » minuscules — miroir JS du
// normURL du cœur, pour apparier une URL de lien à l'atelier d'un projet sans aller-retour serveur.
function normGitURL(raw) {
  raw = (raw || "").trim();
  if (!raw) return "";
  let host = "", path = "";
  if (raw.includes("://")) { try { const u = new URL(raw); host = u.hostname; path = u.pathname; } catch (e) { return ""; } }
  else if (raw.includes("@") && raw.includes(":")) { const rest = raw.split("@")[1]; const c = rest.split(":"); host = c[0]; path = c.slice(1).join(":"); }
  else return "";
  path = path.replace(/^\/+/, "").replace(/\/+$/, "").replace(/\.git$/i, "");
  if (!host || !path) return "";
  return (host + "/" + path).toLowerCase();
}
// ownerRepoOf : « owner/repo » minuscule d'une URL git (sans l'hôte).
function ownerRepoOf(raw) { const n = normGitURL(raw); const i = n.indexOf("/"); return i >= 0 ? n.slice(i + 1) : n; }

// loadSFTPLinks : charge (best-effort, en fond) l'index inverse des publications WebDAV et le range par
// clé « instance|owner/repo » (et « |owner/repo » pour les dépôts sans instance connue). Repeint la page
// Dépôts git quand c'est prêt, pour faire apparaître les badges sans bloquer l'affichage initial.
async function loadSFTPLinks() {
  try {
    const links = (await App().SFTPGitLinks()) || [];
    const idx = new Map();
    const push = (k, l) => { const a = idx.get(k) || []; a.push(l); idx.set(k, a); };
    for (const l of links) {
      const or = (l.owner_repo || ownerRepoOf(l.git_url) || "").toLowerCase();
      if (!or) continue;
      if (l.known_instance) push(l.known_instance.toLowerCase() + "|" + or, l);
      else push("|" + or, l);
    }
    state.sftpLinkIndex = idx;
    if (state.view === "projects" && typeof state.projRender === "function") state.projRender();
  } catch (e) { /* best-effort : pas de badge, jamais d'erreur visible */ }
}

// webdavLinksFor : les liens WebDAV d'un projet (via son atelier). Instance connue d'abord (anti-collision
// d'hôtes homonymes), repli sur owner/repo seul pour un dépôt git sans instance SituLab connue.
function webdavLinksFor(p) {
  const idx = state.sftpLinkIndex; if (!idx) return [];
  const atl = p.atelier || {};
  if (!atl.owner || !atl.repo) return [];
  const or = (atl.owner + "/" + atl.repo).toLowerCase();
  return idx.get((atl.instance || "").toLowerCase() + "|" + or) || idx.get("|" + or) || [];
}

// webdavBadgeHTML : pastille « en ligne » / « relié » sur la carte d'un projet publié via WebDAV.
// Cliquable (saute au dépôt WebDAV, dossier focalisé). Vit DANS la carte-bouton : un span role=button,
// intercepté avant l'ouverture du projet (stopPropagation dans le gestionnaire de la page).
function webdavBadgeHTML(p) {
  const ls = webdavLinksFor(p); if (!ls.length) return "";
  const published = ls.some((l) => l.published);
  const first = ls[0];
  const where = ls.map((l) => esc(l.conn) + " · " + esc(l.dir || "(racine)")).join(", ");
  const tip = (published ? "Publié en ligne (lab)" : "Relié à un dépôt lab, pas encore publié") + " : " + where + " — cliquer pour ouvrir le dépôt lab";
  return `<span class="classeur-webdav${published ? " on" : ""}" role="button" tabindex="0" data-webdav-open="${esc(first.conn)}" data-webdav-dir="${esc(first.dir || "")}" title="${tip}">${ico("flask", 11)} ${published ? "en ligne" : "relié"}</span>`;
}

// Petit glyphe spoke (12px) pour les pieds de carte et les actions de survol (NAV_ICO.spokes est en 24).
const ICO_SPOKE_SM = '<svg viewBox="0 0 24 24" width="12" height="12" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><circle cx="12" cy="12" r="2.3"/><ellipse cx="12" cy="12" rx="9.2" ry="4.3" transform="rotate(-28 12 12)"/><circle cx="20" cy="8" r="1.5" fill="currentColor" stroke="none"/></svg>';

// spokeBadgeHTML : pastille « spoke référent » sur la carte d'un dépôt de la liste (1.24.2). Indicateur
// DYNAMIQUE de la liaison git → spoke ; la gestion (relier/changer/retirer) passe par l'action « spoke »
// au survol. Vit DANS la carte-bouton : un clic dessus ouvre le détail (où le lien est montré en grand).
function spokeBadgeHTML(p) {
  const s = (p.spoke_ref || "").trim(); if (!s) return "";
  return `<span class="classeur-spk" title="Spoke référent : ${esc(s)} · maillon de la chaîne lab → git → spoke">${ICO_SPOKE_SM}<span>${esc(s)}</span></span>`;
}

// openWebDAVDeposit : saute à la vue Dépôt WebDAV sur la bonne connexion, en demandant de focaliser
// (surligner + défiler) la carte du dossier concerné dans la cartographie.
function openWebDAVDeposit(conn, dir) {
  if (typeof sftpUI === "object") { sftpUI.conn = conn; sftpUI.focusDir = dir || ""; }
  navTo("sftp");
}

// openGitRepoFromWebDAV : boucle inverse — depuis la cartographie WebDAV, ouvrir le DÉPÔT GIT (projet)
// correspondant dans SituLab. Apparie par owner/repo sur les projets connus ; ouvre le détail du projet,
// ou route vers Dépôts git avec un message si le dépôt n'est pas (encore) appairé.
async function openGitRepoFromWebDAV(gitURL, knownInstance) {
  const target = ownerRepoOf(gitURL);
  if (!target) { toast("Dépôt git illisible.", "err"); return; }
  let rows = state.projCache;
  try { rows = (await App().ProjectsLight()) || rows || []; } catch (e) { rows = rows || []; }
  const p = (rows || []).find((x) => { const a = x.atelier || {}; return a.owner && a.repo && (a.owner + "/" + a.repo).toLowerCase() === target; });
  if (p) { openProject(p.name); return; }
  navTo("projects");
  toast("« " + target + " » n'est pas appairé en projet. Appaire-le dans Dépôts git pour l'ouvrir ici.", "err");
}

function classeurCardHTML(p, dotsHTML) {
  const atl = p.atelier || {};
  const v = classeurVerdict(p);
  const aria = `${p.name}${p.kernel ? " (KERNEL)" : ""}${p.spoke ? " (SPOKE)" : ""} : atelier ${atl.owner || ""}/${atl.repo || ""}${p.local ? ", cloné sur ce poste" : ", pas de clone local"}, ${p.vitrines || 0} vitrine(s), ${v.label}`;
  const kTab = p.kernel ? `<span class="classeur-kbadge" title="Désigné comme KERNEL (mémoire)">${NAV_ICO.kernel} KERNEL</span>` : (p.spoke ? `<span class="classeur-sbadge" title="Désigné comme SPOKE (projection de mission)">${NAV_ICO.spokes} SPOKE</span>` : "");
  return `<button type="button" class="classeur${p.kernel ? " classeur-kernel" : (p.spoke ? " classeur-spoke" : "")}" data-open-project="${esc(p.name)}" aria-label="${esc(aria)}">
    <span class="classeur-tab">${iconHTML(p.icon, "classeur-ico")}<span class="classeur-name">${esc(p.name)}</span>${dotsHTML || ""}${kTab}</span>
    <span class="classeur-body">
      <span class="classeur-repo"><span class="classeur-k">atelier</span> <span class="org">${esc(atl.owner || "")}/</span>${esc(atl.repo || "")}</span>
      <span class="classeur-foot">${chealthHTML(p)}${webdavBadgeHTML(p)}${spokeBadgeHTML(p)}<span class="classeur-state" data-tone="${v.tone}">${esc(v.label)}</span></span>
    </span>
  </button>`;
}

// openProject : ouvre le détail d'un projet (vue « project »).
function openProject(name) {
  if (typeof openTab === "function") openTab(name); // onglet (P3)
  state.projectName = name;
  state.view = "project";
  render();
}

// renderProjects(live) : ACCUEIL « classeurs » — LÉGER et INSTANTANÉ (App().ProjectsLight(), zéro réseau).
// Le graphe lourd (branches, tags) part au clic, dans le détail. live=true recharge en silence sans
// flicker (signature). C'est la réponse à « la page Projets est lente » : plus d'appel réseau par carte.
// updateOrganizeBadge : affiche discrètement « (N en attente) » sur le bouton Organiser. Appel
// réseau NON bloquant (la page Projets reste légère) ; silencieux si hors ligne / verrouillé.
async function updateOrganizeBadge() {
  const btn = el("proj-organize");
  if (!btn) return;
  try {
    const m = await App().RepoMatrix();
    const n = (m && m.pending) || 0;
    setPendingPairings(n);
    applyOrganizeBtn(n);
  } catch (_) { /* hors ligne / verrouillé : on laisse le libellé nu */ }
}

// applyOrganizeBtn : le bouton sonne comme une ALERTE quand des dépôts attendent d'être appairés.
function applyOrganizeBtn(n) {
  const btn = el("proj-organize");
  if (!btn) return;
  if (n > 0) {
    btn.innerHTML = `⚠ ${n} dépôt${n > 1 ? "s" : ""} à appairer`;
    btn.classList.add("btn-alarm");
  } else {
    // innerHTML (pas textContent) pour conserver le picto « grid » du bouton primaire.
    btn.innerHTML = `${ico("grid", 14)} Organiser mes dépôts`;
    btn.classList.remove("btn-alarm");
  }
}

// setPendingPairings : mémorise le nombre d'appariements en attente et rafraîchit la pastille header.
function setPendingPairings(n) {
  state.pendingPairings = n;
  if (typeof updateHealth === "function") updateHealth();
}

// refreshPairingAlert : calcule (best-effort) le nombre d'appariements en attente pour alimenter la
// pastille d'alerte du header — même quand on n'est pas sur la page Dépôts git. Silencieux si KO.
async function refreshPairingAlert() {
  try { const m = await App().RepoMatrix(); setPendingPairings((m && m.pending) || 0); }
  catch (_) {}
  // Met à jour l'état « facultatif ouvert » de l'entrée permanente Actions nécessaires (#27).
  if (typeof renderSetupNav === "function") renderSetupNav();
}

// scanFolderModal : « Scanner un dossier » (#12, 1.19) — l'utilisateur choisit un dossier ; SituLab y
// découvre les dépôts git et propose de suivre en lot ceux qui ne le sont pas encore (lecture pure ;
// le suivi passe par AddLocalRepo, geste local sans PIN). Les déjà suivis sont montrés, cochés et
// désactivés, pour que la liste reflète l'état réel.
async function scanFolderModal() {
  let root;
  try { root = await App().PickFolder(); } catch (e) { return toast(cleanErr(e), "err"); }
  if (!root) return; // annulé
  let hits = [];
  try { hits = (await App().ScanFolderRepos(root)) || []; }
  catch (e) { if (isLocked(e)) return handleLock(); return toast(cleanErr(e), "err"); }
  if (!hits.length) return toast("Aucun dépôt git trouvé dans ce dossier.", "err");
  const fresh = hits.filter((h) => !h.known).length;
  const rowHTML = (h, i) => `<label class="scan-row" style="display:flex;align-items:center;gap:10px;padding:7px 2px;border-bottom:1px solid var(--line,#2a2a2a)">
      <input type="checkbox" data-scan="${i}" ${h.known ? "disabled" : "checked"} />
      <span style="flex:1;min-width:0;overflow:hidden">
        <b>${esc(h.name)}</b>${h.known ? ' <span class="muted">— déjà suivi</span>' : (h.role ? ` <span class="muted">— déjà ${esc(h.role)}</span>` : "")}
        <br><small class="muted" style="word-break:break-all">${esc(h.path)}${h.remote ? " · " + esc(h.remote) : " · (sans distant)"}</small>
      </span></label>`;
  const body = `<div class="field">
    <p class="sub">Dossier : <code>${esc(root)}</code> — <b>${hits.length}</b> dépôt(s) trouvé(s), <b>${fresh}</b> à suivre.</p>
    <div style="max-height:320px;overflow:auto;margin-top:6px">${hits.map(rowHTML).join("")}</div>
  </div>`;
  openModal("Scanner un dossier", body, async () => {
    const chosen = [...document.querySelectorAll("[data-scan]:checked")]
      .map((c) => hits[+c.getAttribute("data-scan")]).filter((h) => h && !h.known);
    if (!chosen.length) { closeModal(); return; }
    let added = 0, failed = 0;
    for (const h of chosen) { try { await App().AddLocalRepo(h.path); added++; } catch (e) { failed++; } }
    closeModal();
    toast(added + " dépôt(s) suivi(s)" + (failed ? ", " + failed + " en échec" : ""), failed ? "err" : "ok");
    renderProjects(false);
    if (typeof refreshPairingAlert === "function") refreshPairingAlert();
  });
  if (el("modal-ok")) el("modal-ok").textContent = fresh ? "Suivre la sélection" : "Fermer";
}

async function renderProjects(live) {
  if (!live) {
    el("view").innerHTML = pageHero("accent", NAV_ICO.git, "Dépôts git",
      "Vos dépôts par projet, et leur état entre poste, atelier et vitrine.",
      `<button class="btn btn-ghost btn-sm" id="proj-scan">${ico("search", 14)} Scanner un dossier</button><button class="btn btn-ghost btn-sm" id="proj-tags">${ico("tag", 14)} Gérer les tags</button><button class="btn btn-primary btn-sm" id="proj-organize">${ico("grid", 14)} Organiser mes dépôts</button>`) +
    `<div id="proj-filters"></div>
    <div id="proj-home"><div class="skeleton"></div><div class="skeleton" style="margin-top:10px"></div></div>`;
    el("proj-organize").onclick = () => navTo("organize");
    el("proj-tags").onclick = () => tagManagerModal();
    el("proj-scan").onclick = scanFolderModal;
    updateOrganizeBadge();
    loadSFTPLinks(); // index inverse WebDAV (badges « en ligne »), chargé en fond puis repeint
    if (!state.projFilter) state.projFilter = { q: "", tags: [] };
  }
  // buildAndPaint : construit et peint la page à partir d'une liste de projets. Extrait en fonction
  // pour peindre d'ABORD depuis le cache (navigation instantanée), puis REPEINDRE si le fond a changé.
  const buildAndPaint = (rows) => {
  const home = el("proj-home"); if (!home) return;
  if (!rows.length) {
    home.innerHTML = `<div class="proj-empty">
      <div class="pe-ico">⇄</div>
      <div class="pe-title">Appairez vos premiers dépôts</div>
      <p class="pe-txt">Un projet relie un dépôt <b>atelier</b> à sa <b>vitrine</b>, et montre en une vue l'état entre <b>poste</b>, <b>atelier</b> et <b>prod</b>.</p>
      <div class="pe-act"><button class="btn btn-primary" id="proj-organize2">${ico("grid", 14)} Organiser mes dépôts</button><button class="btn btn-ghost" id="proj-add2">⇄ Appairer à la main</button></div>
      <p class="pe-txt muted" style="margin-top:4px">« Organiser » liste vos dépôts locaux, ateliers et vitrines et vous propose les appariements tout faits.</p>
    </div>`;
    if (el("proj-add2")) el("proj-add2").onclick = addProjectModal;
    if (el("proj-organize2")) el("proj-organize2").onclick = () => navTo("organize");
    return;
  }
  // P1 : « Dépôts git » ne liste QUE les dépôts NON classés. Les KERNEL vivent dans le menu KERNEL,
  // les spokes dans SPOKES — plus de doublon ici.
  const others = rows.filter((p) => !p.kernel && !p.spoke);
  state.projRows = others;
  // Couleur par tag (depuis les projets) : tag → clé de palette.
  const colorOf = {};
  others.forEach((p) => { const cm = p.tag_colors || {}; (p.tags || []).forEach((t) => { if (cm[t]) colorOf[t] = cm[t]; }); });
  state.projColorOf = colorOf;
  const allTags = [...new Set(others.flatMap((p) => p.tags || []))].sort((a, b) => a.localeCompare(b));

  const matches = (p) => {
    const f = state.projFilter || { q: "", tags: [] };
    const q = (f.q || "").trim().toLowerCase();
    if (q && !p.name.toLowerCase().includes(q)) return false;
    if (f.tags && f.tags.length && !f.tags.every((t) => (p.tags || []).includes(t))) return false;
    return true;
  };
  // Pied de carte ALLÉGÉ (1.18.2) : plus de pastille redondante (le tag est déjà en tête de groupe) ni de
  // « modifier » répété. Juste des POINTS de couleur des tags, cliquables pour gérer les tags du dépôt ;
  // sans tag → « + classer » discret.
  // Les points de couleur des tags vivent À CÔTÉ DU NOM, dans l'onglet de la carte (identité en un coup
  // d'œil). L'édition des tags n'encombre plus un pied permanent : un bouton discret apparaît AU SURVOL.
  const ICO_TAG = '<svg viewBox="0 0 24 24" width="12" height="12" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M3 7.5v4.1a2 2 0 0 0 .6 1.4l7 7a2 2 0 0 0 2.8 0l4.1-4.1a2 2 0 0 0 0-2.8l-7-7A2 2 0 0 0 11.1 3H7a4 4 0 0 0-4 4Z"/><circle cx="8" cy="8" r="1.3" fill="currentColor" stroke="none"/></svg>';
  const cardTag = (p) => {
    const tags = p.tags || [];
    const dots = tags.length ? `<span class="classeur-dots">${tags.map((t) => `<span class="ctag-dot" style="--tc:${TAG_COLOR(colorOf[t] || tagAutoColor(t))}" title="${esc(t)}"></span>`).join("")}</span>` : "";
    // Deux actions de carte discrètes (au survol), côte à côte (#21, 1.19) : « modifier le projet »
    // (nom, icône, atelier, vitrines, désappairer) ET « classer » (tags). Même style, pas de fouillis.
    const spkOn = !!(p.spoke_ref || "").trim();
    const edit = `<span class="card-acts">` +
      `<button type="button" class="ctag-edit" data-editproj="${esc(p.name)}" title="Modifier le projet « ${esc(p.name)} »">${ico("gear", 12)}<span>modifier</span></button>` +
      `<button type="button" class="ctag-edit${spkOn ? " on" : ""}" data-spk="${esc(p.name)}" title="${spkOn ? `Spoke référent : ${esc(p.spoke_ref)} · changer / retirer` : `Relier un spoke référent à « ${esc(p.name)} »`}">${ICO_SPOKE_SM}<span>${spkOn ? "spoke" : "+ spoke"}</span></button>` +
      (navShown() ? `<button type="button" class="ctag-edit${(p.web_origins || []).length ? " on" : ""}" data-weborig="${esc(p.name)}" title="Adresses web de « ${esc(p.name)} »${(p.web_origins || []).length ? ` : ${esc(p.web_origins.join(", "))}` : ""}">${ico("globe", 12)}<span>${(p.web_origins || []).length ? "web" : "+ web"}</span></button>` : "") +
      `<button type="button" class="ctag-edit" data-tag="${esc(p.name)}" title="Gérer les tags de « ${esc(p.name)} »">${tags.length ? `${ICO_TAG}<span>tags</span>` : "+ classer"}</button>` +
      `</span>`;
    return `<div class="desig-wrap">${classeurCardHTML(p, dots)}${edit}</div>`;
  };
  const renderHome = () => {
    const h = el("proj-home"); if (!h) return;
    const shown = (state.projRows || []).filter(matches);
    const tagged = {}; const untagged = [];
    shown.forEach((p) => { const ts = p.tags || []; if (ts.length) ts.forEach((t) => (tagged[t] = tagged[t] || []).push(p)); else untagged.push(p); });
    const groupHead = (dot, label, count) => `<div class="proj-group-h"${dot ? ` style="--tc:${dot}"` : ""}>${dot ? `<span class="pgh-dot"></span>` : `<span class="pgh-ico">${NAV_ICO.git}</span>`}<span class="pgh-name">${esc(label)}</span><span class="pgh-count">${count}</span></div>`;
    const tagSecs = Object.keys(tagged).sort((a, b) => a.localeCompare(b)).map((t) =>
      `<section class="proj-group">${groupHead(TAG_COLOR(colorOf[t] || tagAutoColor(t)), t, tagged[t].length)}<div class="classeur-grid">${tagged[t].map(cardTag).join("")}</div></section>`).join("");
    const unclSec = untagged.length
      ? `<section class="proj-group">${groupHead("", "Non classés", untagged.length)}<div class="classeur-grid">${untagged.map(cardTag).join("")}</div></section>`
      : "";
    h.innerHTML = (tagSecs + unclSec) || `<div class="proj-sec-empty">Aucun dépôt ne correspond au filtre.</div>`;
    h.onclick = (ev) => {
      const wd = ev.target.closest("[data-webdav-open]");
      if (wd) { ev.stopPropagation(); openWebDAVDeposit(wd.dataset.webdavOpen, wd.dataset.webdavDir || ""); return; }
      const ep = ev.target.closest("[data-editproj]");
      if (ep) { ev.stopPropagation(); const b = (state.projRows || []).find((x) => x.name === ep.dataset.editproj); if (b) editProjectModal(b); return; }
      const tg = ev.target.closest("[data-tag]");
      if (tg) { ev.stopPropagation(); return tagProjectModal(tg.dataset.tag); }
      const sp = ev.target.closest("[data-spk]");
      if (sp) { ev.stopPropagation(); const row = (state.projRows || []).find((x) => x.name === sp.dataset.spk) || {}; return spokePickerModal(sp.dataset.spk, row.spoke_ref || "", () => renderProjects()); }
      const wo = ev.target.closest("[data-weborig]");
      if (wo) { ev.stopPropagation(); const row = (state.projRows || []).find((x) => x.name === wo.dataset.weborig) || {}; return webOriginsModal(wo.dataset.weborig, row.web_origins, () => renderProjects()); }
      const c = ev.target.closest("[data-open-project]"); if (c) openProject(c.dataset.openProject);
    };
  };
  state.projRender = renderHome;

  // Barre de filtres : recherche par nom + chips par tag (multi).
  const fb = el("proj-filters");
  if (fb) {
    const f = state.projFilter;
    const chips = allTags.map((t) => `<button type="button" class="tagf${f.tags.includes(t) ? " on" : ""}" data-chip="${esc(t)}" style="--tc:${TAG_COLOR(colorOf[t] || tagAutoColor(t))}">${esc(t)}</button>`).join("");
    fb.innerHTML = chips || f.q
      ? `<div class="proj-filterbar"><input type="text" class="proj-search" id="proj-q" placeholder="Filtrer par nom…" value="${esc(f.q || "")}" />${chips ? `<div class="proj-chips">${chips}</div>` : ""}</div>`
      : "";
    const q = el("proj-q");
    if (q) q.oninput = () => { state.projFilter.q = q.value; renderHome(); };
    fb.querySelectorAll("[data-chip]").forEach((ch) => ch.onclick = () => {
      const t = ch.dataset.chip; const i = state.projFilter.tags.indexOf(t);
      if (i >= 0) state.projFilter.tags.splice(i, 1); else state.projFilter.tags.push(t);
      ch.classList.toggle("on"); renderHome();
    });
  }
  renderHome();
  };
  // Peinture INSTANTANÉE depuis le cache (navigation sans attente), puis rafraîchissement en fond.
  if (!live && state.projCache && state.projCache.length) buildAndPaint(state.projCache);
  let rows = [];
  try { rows = (await App().ProjectsLight()) || []; }
  catch (e) { if (isLocked(e)) return handleLock(); if (!live && !state.projCache) { const b = el("proj-home"); if (b) b.innerHTML = surfaceError("Lecture impossible", cleanErr(e), null); } return; }
  const sig = JSON.stringify(rows);
  if (sig === state.projSig && (live || state.projCache)) return; // inchangé : on garde l'affichage courant
  state.projSig = sig;
  state.projCache = rows;
  buildAndPaint(rows);
}

// tagProjectModal : assigner 1..N tags à un dépôt (multi-sélection colorée) + créer un tag à la volée.
function tagProjectModal(name) {
  const proj = (state.projRows || []).find((p) => p.name === name) || {};
  const sel = new Set(proj.tags || []);
  const colorOf = state.projColorOf || {};
  let allTags = [...new Set((state.projRows || []).flatMap((p) => p.tags || []))].sort((a, b) => a.localeCompare(b));
  const chipsHTML = () => allTags.map((t) => `<button type="button" class="tagf${sel.has(t) ? " on" : ""}" data-t="${esc(t)}" style="--tc:${TAG_COLOR(colorOf[t] || tagAutoColor(t))}">${esc(t)}</button>`).join("") || '<span class="muted">Aucun tag encore. Créez-en un.</span>';
  openModal(`Tags de « ${esc(name)} »`, `<div class="field">
    <div class="tp-chips" id="tp-chips">${chipsHTML()}</div>
    <div class="tp-new"><input id="tp-new-in" class="inp" placeholder="Nouveau tag…" autocomplete="off" /><button type="button" class="btn btn-ghost btn-sm" id="tp-new-go">${ico("plus", 14)} Créer</button></div>
    <div class="inline-error hidden" id="tp-e"></div></div>`, async () => {
    try { await App().SetProjectTags(name, [...sel]); closeModal(); toast("Tags enregistrés", "ok"); renderProjects(); }
    catch (e) { if (isLocked(e)) return handleLock(); const er = el("tp-e"); if (er) { er.textContent = cleanErr(e); er.classList.remove("hidden"); } }
  });
  const bind = () => el("tp-chips").querySelectorAll("[data-t]").forEach((b) => b.onclick = () => {
    const t = b.dataset.t; if (sel.has(t)) sel.delete(t); else sel.add(t); b.classList.toggle("on");
  });
  bind();
  el("tp-new-go").onclick = () => {
    const v = el("tp-new-in").value.trim(); if (!v) { el("tp-new-in").focus(); return; }
    if (!allTags.includes(v)) allTags.push(v);
    allTags.sort((a, b) => a.localeCompare(b)); sel.add(v); el("tp-new-in").value = "";
    el("tp-chips").innerHTML = chipsHTML(); bind();
  };
  el("tp-new-in").onkeydown = (e) => { if (e.key === "Enter") { e.preventDefault(); el("tp-new-go").click(); } };
}

// tagManagerModal : administration centralisée des tags — renommer, coloriser, supprimer.
async function tagManagerModal() {
  let defs = [];
  try { defs = (await App().TagDefs()) || []; } catch (e) { if (isLocked(e)) return handleLock(); }
  const byName = {}; defs.forEach((d) => byName[d.name] = d.color || "");
  [...new Set((state.projRows || []).flatMap((p) => p.tags || []))].forEach((t) => { if (!(t in byName)) byName[t] = (state.projColorOf || {})[t] || ""; });
  const names = Object.keys(byName).sort((a, b) => a.localeCompare(b));
  const ICO_PEN = '<svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M12 20h9"/><path d="M16.5 3.5a2.1 2.1 0 0 1 3 3L7 19l-4 1 1-4Z"/></svg>';
  const swatches = (cur) => TAG_PALETTE.map((c) => `<button type="button" class="tm-sw${cur === c.key ? " on" : ""}" data-color="${c.key}" style="--sw:${c.bg}" title="${c.key}"></button>`).join("");
  const rowHTML = (n) => `<div class="tm-row" data-tag="${esc(n)}">
    <div class="tm-top">${tagPillHTML(n, byName[n])}<div class="tm-acts"><button type="button" class="tm-act" data-rename="${esc(n)}">${ICO_PEN}<span>renommer</span></button><button type="button" class="tm-act danger" data-del="${esc(n)}" title="Supprimer le tag">${ICO_TRASH}</button></div></div>
    <div class="tm-colors"><span class="tm-clabel">Couleur</span><div class="tm-sws">${swatches(byName[n])}</div></div>
  </div>`;
  openModal("Gérer les tags", `<div class="field">
    <p class="sub" style="margin-top:0">Créez, renommez, recolorez ou supprimez vos tags. La couleur sert uniquement au repérage visuel dans la liste des dépôts.</p>
    <div class="tm-create" style="display:flex;gap:8px;align-items:center;margin:4px 0 12px">
      <input class="inp" id="tm-new" placeholder="Nouveau tag…" autocomplete="off" maxlength="40" style="max-width:220px" />
      <button type="button" class="btn btn-primary btn-sm" id="tm-add">${ico("plus", 14)} Créer le tag</button>
    </div>
    <div id="tm-list">${names.length ? names.map(rowHTML).join("") : '<div class="tm-empty">Aucun tag pour l&rsquo;instant. Créez-en un ci-dessus, ou classez un dépôt.</div>'}</div>
    <div class="inline-error hidden" id="tm-e"></div></div>`, null);
  if (el("modal-ok")) el("modal-ok").classList.add("hidden");
  const fail = (e) => { if (isLocked(e)) return handleLock(); const er = el("tm-e"); if (er) { er.textContent = cleanErr(e); er.classList.remove("hidden"); } };
  const refresh = () => { closeModal(); renderProjects(); setTimeout(tagManagerModal, 90); };
  // Créer un tag directement ici (#20, 1.19) — plus besoin de passer par un dépôt. Couleur par défaut
  // (auto) ; l'utilisateur la change ensuite via les pastilles de la ligne du tag.
  const addTag = () => { const nv = (el("tm-new").value || "").trim(); if (!nv) return; App().CreateProjectTag(nv, "").then(refresh).catch(fail); };
  if (el("tm-add")) el("tm-add").onclick = addTag;
  if (el("tm-new")) { el("tm-new").onkeydown = (e) => { if (e.key === "Enter") { e.preventDefault(); addTag(); } }; setTimeout(() => { const n = el("tm-new"); if (n) n.focus(); }, 40); }
  const list = el("tm-list"); if (!list) return;
  list.querySelectorAll("[data-color]").forEach((sw) => sw.onclick = () => App().SetProjectTagColor(sw.closest(".tm-row").dataset.tag, sw.dataset.color).then(refresh).catch(fail));
  list.querySelectorAll("[data-del]").forEach((b) => b.onclick = () => App().DeleteProjectTag(b.dataset.del).then(refresh).catch(fail));
  list.querySelectorAll("[data-rename]").forEach((b) => b.onclick = () => {
    const row = b.closest(".tm-row"); const old = row.dataset.tag;
    row.classList.add("editing");
    row.innerHTML = `<div class="tm-rename"><input class="inp tm-rn" value="${esc(old)}" /><button type="button" class="btn btn-primary btn-sm tm-rn-ok">OK</button><button type="button" class="btn btn-ghost btn-sm tm-rn-no">Annuler</button></div>`;
    const inp = row.querySelector(".tm-rn"); inp.focus();
    const go = () => { const nv = inp.value.trim(); if (!nv || nv === old) return refresh(); App().RenameProjectTag(old, nv).then(refresh).catch(fail); };
    row.querySelector(".tm-rn-ok").onclick = go;
    row.querySelector(".tm-rn-no").onclick = refresh;
    inp.onkeydown = (e) => { if (e.key === "Enter") go(); if (e.key === "Escape") refresh(); };
  });
}

// renderProjectConstellation : dans le DÉTAIL d'un dépôt, boucle la mémoire situative (1.18.4). Si le
// dépôt est un KERNEL, montre ses spokes reliés ; si c'est un SPOKE, montre son KERNEL relié. Nœuds
// CLIQUABLES → on saute au détail de l'entité reliée (on parcourt la boucle KERNEL<->SPOKE). Lecture
// seule, best-effort ; la section reste masquée pour un dépôt ordinaire.
async function renderProjectConstellation(name) {
  const sec = el("proj-constell-sec"); if (!sec) return;
  let rows = [], spCfg = [];
  try { [rows, spCfg] = await Promise.all([App().ProjectsLight(), App().Spokes()]); }
  catch (_) { return; }
  if (!(state.view === "project" && state.projectName === name)) return; // la vue a changé
  const me = (rows || []).find((r) => (r.name || "").toLowerCase() === (name || "").toLowerCase());
  if (!me || (!me.kernel && !me.spoke)) return; // dépôt ordinaire : pas de section
  const isK = !!me.kernel;
  const head = el("proj-constell-head"), body = el("proj-constell");
  if (!head || !body) return;
  head.innerHTML = `${isK ? NAV_ICO.kernel : NAV_ICO.spokes}<span>${isK ? "Spokes reliés" : "KERNEL relié"}</span>`;
  const branch = (inner, cut) => `<div class="cst-branch"><span class="cst-wire${cut ? " cut" : ""}" aria-hidden="true"><i></i></span>${inner}</div>`;
  if (isK) {
    const proc = me.kernel_spokes_file || "";
    const spokes = (spCfg || []).filter((s) => (s.kernel || "").toLowerCase() === (name || "").toLowerCase()).map((s) => s.name);
    const core = `<div class="cst-core"><span class="cst-selfmark">ce dépôt</span>${NAV_ICO.kernel}<span class="cst-core-l">${esc(name)}</span><i class="cst-orbit" aria-hidden="true"></i></div>`;
    const branches = spokes.length ? spokes.map((n) => branch(satSpoke(n, proc, true), false)).join("") : branch(`<span class="cst-empty">Aucun spoke rattaché</span>`, true);
    body.innerHTML = `<div class="cst cst-detail">${core}<div class="cst-branches">${branches}</div></div>`;
  } else {
    const my = (spCfg || []).find((s) => (s.name || "").toLowerCase() === (name || "").toLowerCase());
    const parent = (my && my.kernel) || "";
    const parentRow = (rows || []).find((r) => (r.name || "").toLowerCase() === (parent || "").toLowerCase());
    const proc = (parentRow && parentRow.kernel_spokes_file) || "";
    const core = parent
      ? `<button type="button" class="cst-core cst-nav" data-goto="${esc(parent)}" title="Ouvrir « ${esc(parent)} »">${NAV_ICO.kernel}<span class="cst-core-l">${esc(parent)}</span><i class="cst-orbit" aria-hidden="true"></i></button>`
      : `<div class="cst-core empty">${NAV_ICO.kernel}<span class="cst-core-l">Aucun KERNEL</span></div>`;
    const self = `<span class="cst-sat self" title="ce dépôt">${NAV_ICO.spokes}<span>${esc(name)}</span></span>`;
    const coh = parent ? `<div class="cst-actions" style="margin-top:10px"><button type="button" class="lnk kcore-coh" data-coherence="${esc(name)}" data-proc="${esc(proc)}">${CO_ICON} Mise en cohérence</button></div>` : "";
    body.innerHTML = `<div class="cst cst-detail">${core}<div class="cst-branches">${branch(self, !parent)}</div></div>${coh}`;
  }
  body.querySelectorAll("[data-goto]").forEach((b) => b.onclick = () => openProject(b.dataset.goto));
  body.querySelectorAll("[data-coherence]").forEach((b) => b.onclick = () => coherenceModal(b.dataset.coherence, b.dataset.proc || ""));
  sec.classList.remove("hidden");
}

// renderProject(name) : DÉTAIL d'un projet — le tableau 3 colonnes (réseau pour ce projet seul) + le
// panneau git (branches, fusions, worktrees : local, sans PIN). Bouton retour vers l'accueil « classeurs ».
async function renderProject(name) {
  if (!name) { state.view = "projects"; return renderProjects(); }
  state.projSig = "";
  // Le « Panneau git » (matrice des branches, rebase, worktrees, réglages de dépôt) est la surface
  // AVANCÉE : on ne l'affiche que si le module « Git avancé » est actif — cohérent avec le détail de
  // dépôt (06-detail) qui masque déjà « Git local » et « Réglages » hors mode avancé (v1.17, besoin #3).
  // Le tableau du projet (promouvoir, synchroniser) reste, lui, toujours accessible : c'est l'essentiel.
  const adv = state.advanced && !state.readOnly;
  // Le panneau git est CONSULTABLE dès le mode avancé, même en lecture seule (voir les branches/versions
  // par colonne est de la lecture) : les gestes d'écriture, eux, restent bridés par le cœur (P4, 1.18.2).
  const showGit = state.advanced;
  el("view").innerHTML = `<div class="view-head view-head-row">
      <div><button class="btn btn-ghost btn-sm" id="proj-back">‹ Dépôts git</button>
      <div class="view-title view-title-stacked">${esc(name)}</div></div></div>
    <div id="proj-board"><div class="skeleton"></div></div>
    <div id="proj-spokeref" class="pcx-spokeref"></div>
    <div id="proj-weborigins"></div>
    <div id="proj-constell-sec" class="pcx-section hidden">
      <div class="pcx-section-head" id="proj-constell-head"></div>
      <div id="proj-constell"></div>
    </div>
    <div class="pcx-section">
      <div class="pcx-section-head"><svg viewBox="0 0 24 24" width="17" height="17" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M10 13a5 5 0 0 0 7 0l2.5-2.5a5 5 0 0 0-7-7L11 5"/><path d="M14 11a5 5 0 0 0-7 0L4.5 13.5a5 5 0 0 0 7 7L13 19"/></svg><span>CORPUS relié</span></div>
      <div id="proj-corpus"><div class="skeleton"></div></div>
    </div>`;
  el("proj-back").onclick = () => { state.view = "projects"; render(); };
  renderWebOriginsBar(name); // 1.26 : adresses web, pour reconnaître ses pages dans le navigateur
  renderSpokeRefBar(name); // 1.22.16 : spoke référent de CE dépôt (maillon git→spoke de la chaîne WebDAV)
  renderProjectConstellation(name); // boucle KERNEL<->SPOKE : spokes reliés (si KERNEL) ou KERNEL relié (si SPOKE)
  // Accordéons (P4) : chaque panneau se replie, état mémorisé par poste. CORPUS ouvert par défaut.
  document.querySelectorAll(".gp-acc").forEach((h) => {
    const key = "situlab.acc." + h.dataset.acc, panel = el(h.dataset.acc);
    let collapsed = h.dataset.acc === "proj-gitpanel"; // le panneau git est FERMÉ par défaut (ouvert au clic)
    try { const v = localStorage.getItem(key); if (v !== null) collapsed = v === "1"; } catch (_) {}
    const apply = () => { if (panel) panel.classList.toggle("acc-collapsed", collapsed); h.classList.toggle("collapsed", collapsed); };
    apply();
    h.onclick = () => { collapsed = !collapsed; try { localStorage.setItem(key, collapsed ? "1" : "0"); } catch (_) {} apply(); };
  });
  // Réactivité (1.18.3) : on peint le détail INSTANTANÉMENT depuis le dernier board connu — mémoire
  // PUIS disque (cache persistant inter-sessions) — puis on rafraîchit en fond et on ne repeint que si
  // quelque chose a changé (stale-while-revalidate, helper swr). Supprime la « boîte vide » au lancement.
  const paintBoard = (bb) => {
    const board = el("proj-board"); if (!board) return;
    board.innerHTML = projectGraphCard(bb, 0);
    bindProjectBoard([bb]);
    fillProjectGraph(bb, 0);
  };
  const alive = () => state.view === "project" && state.projectName === name;
  let corpusPainted = false;
  const ensureCorpus = () => { if (!corpusPainted && typeof renderProjectCorpusPanel === "function") { renderProjectCorpusPanel(name); corpusPainted = true; } };
  let b;
  try {
    b = await swr("board:" + name, () => App().ProjectBoardOne(name),
      (bb) => { paintBoard(bb); ensureCorpus(); }, { alive });
  } catch (e) {
    if (isLocked(e)) return handleLock();
    const bd = el("proj-board"); if (bd) bd.innerHTML = surfaceError("Projet indisponible", cleanErr(e), null);
    return;
  }
  if (!b || !alive()) return;
  // Le panneau git n'est plus un bloc de page : il s'ouvre EN MODALE par le bouton « 🔧 Panneau git »
  // de chaque colonne (gitPanelModal). On ne le rend donc plus ici.
  // Instantanéité (1.17, Point 3) : rapatriement best-effort des refs distantes À L'OUVERTURE, pour que
  // la présence « atelier/vitrine » des branches (pastilles) soit à jour sans geste serveur ni retour au
  // menu. Non bloquant : l'état local est déjà peint ; dès que le fetch revient, on repeint le graphe —
  // mais seulement si on est toujours sur CE projet (sinon la vue a changé, on ne touche à rien).
  if (b.local && b.local.path && b.atelier && b.atelier.instance) {
    App().Fetch(b.atelier.instance, b.local.path)
      .then(async () => {
        if (state.view !== "project" || state.projectName !== name) return;
        // Le fetch a pu changer le RETARD : on relit l'état local puis on repeint la carte ENTIÈRE
        // (en-tête inclus : bouton « Synchroniser » et compteurs), pas seulement le graphe.
        await refreshProjectLocal(b);
        if (state.view === "project" && state.projectName === name) repaintProjectCard(b);
      })
      .catch(() => {});
  }
}

// renderSpokeRefBar : désigner le SPOKE RÉFÉRENT de ce dépôt git (1.22.16, Feature C). C'est le maillon
// « dépôt git → spoke » de la chaîne de contexte « maquette WebDAV → dépôt git → spoke » : un agent lancé
// sur une maquette ouvre d'abord ce spoke (sa procédure de lancement) pour se contextualiser. Écriture de
// config locale (sans PIN, comme Modifier) ; visible aussi en sens inverse dans la vue SPOKES.
// 1.24.2 : au lieu d'un <select> brut, le spoke référent se montre en CARTE-FLUX futuriste, à l'image
// de « CORPUS relié » dessous — le lien dynamique « dépôt git → spoke » avec l'identité du spoke
// (mission, KERNEL parent, procédure de lancement) et des actions Changer / Retirer. Relier/changer/
// retirer passe par le MÊME sélecteur (spokePickerModal) que les cartes de la liste « Dépôts git ».
async function renderSpokeRefBar(name) {
  const host = el("proj-spokeref"); if (!host) return;
  let spokes = [], cur = "";
  try {
    spokes = ((await App().Spokes()) || []).filter((s) => s && s.name);
    const rows = (await App().ProjectsLight()) || [];
    const me = rows.find((p) => p.name === name);
    cur = (me && me.spoke_ref) || "";
  } catch (e) { if (isLocked(e)) return; }
  // Ni spoke désigné sur le poste, ni liaison existante : rien à relier → on n'encombre pas la fiche.
  if (!spokes.length && !cur) { host.innerHTML = ""; return; }

  const refresh = () => renderSpokeRefBar(name);
  const SICO = NAV_ICO.spokes, GICO = NAV_ICO.git;

  if (!cur) {
    // Empty-state RICHE (schéma du flux en version fantôme), aligné sur CORPUS relié — invite à relier.
    host.innerHTML = `<div class="pcx-empty-rich spkx-empty">
      <div class="pcx-empty-viz" aria-hidden="true">
        <span class="pcx-node pcx-src">${GICO}<span class="pcx-nname">dépôt git</span></span>
        <span class="pcx-wire ghost"><i></i></span>
        <span class="pcx-node spkx-node">${SICO}<span class="pcx-nname">spoke</span></span>
      </div>
      <div class="pcx-empty-ttl">Reliez un spoke référent</div>
      <p class="pcx-empty-txt">Le <b>spoke référent</b> est le maillon « dépôt git → spoke » de la chaîne de contexte : un agent lancé sur une maquette de ce dépôt ouvre d'abord ce spoke pour se situer.</p>
      <button class="btn btn-primary" id="spkx-connect">${ico("link", 14)} Relier un spoke référent</button>
    </div>`;
    const b = el("spkx-connect");
    if (b) b.onclick = () => spokePickerModal(name, cur, refresh);
    return;
  }

  // Lié : carte-flux « magique » teintée spoke. Nœud cible = le spoke, avec mission + KERNEL + run-file.
  const spk = spokes.find((s) => (s.name || "").toLowerCase() === cur.toLowerCase());
  const missing = !spk;
  const mission = (spk && spk.mission) || "";
  const kernel = (spk && spk.kernel) || "";
  const runFile = (spk && spk.run_file) || "";
  const metaBits = [];
  if (kernel) metaBits.push(`<span class="spkx-meta-bit" title="KERNEL parent">${NAV_ICO.kernel}<span>${esc(kernel)}</span></span>`);
  metaBits.push(runFile
    ? `<span class="spkx-meta-bit ok" title="Procédure de lancement : ${esc(runFile)}">${ico("check", 12)}<span>procédure de lancement</span></span>`
    : `<span class="spkx-meta-bit warn" title="Ce spoke n'a pas de fichier d'ouverture">${ico("info", 12)}<span>sans procédure de lancement</span></span>`);
  const missionRow = mission ? `<div class="spkx-mission" title="Mission du spoke">${esc(mission)}</div>` : "";
  const warnRow = missing ? `<div class="spkx-mission warn">${ico("info", 12)}<span>Ce spoke n'est plus désigné sur ce poste : la liaison pointe vers « ${esc(cur)} ».</span></div>` : "";

  host.innerHTML = `<div class="pcx-magic pcx-spoke spkx-card${missing ? " spkx-missing" : ""}">
    <div class="pcx-head">
      <span class="pcx-cloud spkx-title">${SICO}<span>Spoke référent</span></span>
      <span class="pcx-acts">
        <button class="lnk" id="spkx-edit">Changer</button>
        <button class="btn-icon danger" id="spkx-unlink" title="Retirer le spoke référent" aria-label="Retirer le spoke référent">${ICO_TRASH}</button>
      </span>
    </div>
    <div class="pcx-flow">
      <span class="pcx-node pcx-src" title="Ce dépôt git">${GICO}<span class="pcx-nname">${esc(name)}</span></span>
      <span class="pcx-wire" aria-hidden="true"><i></i></span>
      <span class="pcx-node spkx-node" title="${esc(mission || cur)}">${SICO}<span class="pcx-nname">${esc(cur)}</span></span>
    </div>
    ${missionRow}${warnRow}
    <div class="spkx-foot"><span class="spkx-meta">${metaBits.join("")}</span><span class="spkx-hint muted">maillon de la chaîne lab → git → spoke</span></div>
  </div>`;
  const e = el("spkx-edit"); if (e) e.onclick = () => spokePickerModal(name, cur, refresh);
  const u = el("spkx-unlink"); if (u) u.onclick = async () => {
    try { await App().SetProjectSpoke(name, ""); toast("Spoke référent retiré", "ok"); refresh(); }
    catch (err) { if (isLocked(err)) return handleLock(); toast(cleanErr(err), "err"); }
  };
}

// spokePickerModal : relier / changer / retirer le SPOKE RÉFÉRENT d'un dépôt. Source UNIQUE, réutilisée
// par la fiche détail ET par les cartes de la liste « Dépôts git » (1.24.2). Écriture de config locale
// (sans PIN, comme « Modifier »). onDone repeint la surface appelante.
async function spokePickerModal(projectName, cur, onDone) {
  cur = (cur || "").trim();
  let spokes = [];
  try { spokes = ((await App().Spokes()) || []).filter((s) => s && s.name); }
  catch (e) { if (isLocked(e)) return handleLock(); toast(cleanErr(e), "err"); return; }
  const SICO = NAV_ICO.spokes;
  const low = (s) => (s || "").toLowerCase();
  const item = (s) => {
    const on = low(s.name) === low(cur);
    const sub = [s.mission, s.kernel ? "KERNEL : " + s.kernel : ""].filter(Boolean).join(" · ");
    const tail = on
      ? `<span class="spk-pick-chk">${ico("check", 15)}</span>`
      : (s.run_file ? "" : `<span class="spk-pick-flag" title="Ce spoke n'a pas de procédure de lancement">${ico("info", 13)}</span>`);
    return `<button type="button" class="spk-pick${on ? " on" : ""}" data-spk="${esc(s.name)}">
      <span class="spk-pick-ic">${SICO}</span>
      <span class="spk-pick-txt"><span class="spk-pick-name">${esc(s.name)}</span>${sub ? `<span class="spk-pick-sub">${esc(sub)}</span>` : ""}</span>${tail}</button>`;
  };
  const noneItem = `<button type="button" class="spk-pick spk-pick-none${!cur ? " on" : ""}" data-spk="">
      <span class="spk-pick-ic">${ICO_TRASH}</span>
      <span class="spk-pick-txt"><span class="spk-pick-name">Aucun spoke référent</span><span class="spk-pick-sub">retirer la liaison</span></span>${!cur ? `<span class="spk-pick-chk">${ico("check", 15)}</span>` : ""}</button>`;
  const listHTML = spokes.length
    ? spokes.map(item).join("")
    : `<div class="pcx-empty">Aucun spoke désigné sur ce poste. Désignez un dépôt comme SPOKE dans le menu <b>SPOKES</b> pour pouvoir le relier.</div>`;
  openModal(`Spoke référent de « ${esc(projectName)} »`, `<div class="spk-pickwrap">
    <p class="sub" style="margin-top:0">Le spoke à ouvrir en premier quand un agent travaille sur ce dépôt · maillon « chaîne lab → git → spoke ».</p>
    <div class="spk-picklist">${(cur ? noneItem : "") + listHTML}</div>
  </div>`, null);
  if (el("modal-ok")) el("modal-ok").classList.add("hidden");
  const apply = async (val) => {
    try { await App().SetProjectSpoke(projectName, val); closeModal(); toast(val ? "Spoke référent : " + val : "Spoke référent retiré", "ok"); if (onDone) onDone(); }
    catch (e) { if (isLocked(e)) return handleLock(); toast(cleanErr(e), "err"); }
  };
  const body = el("modal-body");
  if (body) body.querySelectorAll(".spk-pick").forEach((b) => b.onclick = () => apply(b.dataset.spk));
}

// reloadProjectGit : recharge l'affichage git d'un projet APRÈS un geste local (créer/basculer/
// fusionner/supprimer une branche…). L'instantanéité (Point 3) : on ré-interroge le clone (LocalDetail,
// lecture disque, sans réseau) et on recopie l'état frais dans b.local — avance/retard, propreté,
// branche, description — pour que la colonne « Local » reflète le geste TOUT DE SUITE ; puis on repeint
// l'onglet et le graphe (fillProjectGraph relit lui-même la matrice des branches à jour).
// refreshProjectLocal relit l'état du clone (disque, SANS réseau) dans b.local — avance/retard, propreté,
// branche, version — pour refléter un geste local ou un fetch tout de suite. Best-effort.
async function refreshProjectLocal(b) {
  if (!(b && b.local && b.local.path)) return;
  try {
    const d = await App().LocalDetail(b.local.path);
    if (d && d.is_repo) {
      b.local.branch = d.branch;
      b.local.clean = d.clean;
      b.local.ahead = d.ahead;
      b.local.behind = d.behind;
      b.local.changed = (d.changed || []).length;
      b.local.describe = d.describe;
    }
  } catch (e) { /* best-effort : on repeint quand même avec l'état connu */ }
}

// repaintProjectCard repeint la carte ENTIÈRE (en-tête = boutons Synchroniser/Publier/Cloner + graphe),
// pas seulement le graphe : l'en-tête dépend de b.local (retard, version), qui vient de changer.
function repaintProjectCard(b) {
  const board = el("proj-board");
  if (!board) return;
  board.innerHTML = projectGraphCard(b, 0);
  bindProjectBoard([b]);
  fillProjectGraph(b, 0);
}

async function reloadProjectGit(b) {
  await refreshProjectLocal(b);
  fillGitTab(b);
  repaintProjectCard(b);
}

// refreshProjectInPlace (optimisation 1.20) : relit l'état du projet et NE REPEINT QUE SI quelque chose
// a VRAIMENT changé (zéro clignotement, contrairement à une reconstruction de page). doFetch=true
// récupère d'abord les refs distantes pour que le RETARD local vs atelier et les pastilles de branches
// soient à jour après un geste distant. Best-effort, non bloquant ; abandonne si la vue a changé.
async function refreshProjectInPlace(name, opts) {
  opts = opts || {};
  const alive = () => state.view === "project" && state.projectName === name;
  if (!alive()) return;
  let bb;
  try { bb = await App().ProjectBoardOne(name); } catch (_) { return; }
  if (!alive() || !bb) return;
  if (opts.doFetch && bb.local && bb.local.path && bb.atelier && bb.atelier.instance) {
    try { await App().Fetch(bb.atelier.instance, bb.local.path); } catch (_) {}
    if (!alive()) return;
    await refreshProjectLocal(bb); // relit avance/retard après le fetch
    if (!alive()) return;
  }
  // Repeindre UNIQUEMENT en cas de changement réel : on compare à l'état connu (cache swr). Même
  // signature ⇒ on ne touche pas au DOM (pas de clignotement sur un signal sans effet).
  const sig = JSON.stringify(bb);
  const prev = (typeof swrPeek === "function") ? swrPeek("board:" + name) : null;
  if (prev && JSON.stringify(prev) === sig) return;
  if (typeof __swrMem !== "undefined" && __swrMem && __swrMem.set) __swrMem.set("board:" + name, { data: bb, sig });
  try { App().UICacheSave("board:" + name, sig); } catch (_) {}
  repaintProjectCard(bb);
}

// manualProjectRefresh : rafraîchissement IMMÉDIAT à la demande (icône ↻ à côté de « Modifier »), sans
// attendre l'intervalle auto. Rotation de l'icône le temps de la récupération. Réaligne l'horloge du
// throttle auto pour éviter un double rafraîchissement juste après.
async function manualProjectRefresh(name, btn) {
  gitRefreshLast = Date.now();
  if (gitRefreshTimer) { clearTimeout(gitRefreshTimer); gitRefreshTimer = null; }
  if (btn) btn.classList.add("spinning");
  try { await refreshProjectInPlace(name, { doFetch: true }); }
  catch (_) {}
  finally { if (btn) btn.classList.remove("spinning"); }
}

// Cache des dépôts accessibles par connexion (évite de recharger à chaque changement).
const _repoCache = {};
async function reposOf(instance) {
  if (_repoCache[instance]) return _repoCache[instance];
  const repos = (await App().Repos(instance)) || [];
  _repoCache[instance] = repos;
  return repos;
}
// splitFull découpe « owner/repo » (sur le 1er « / »).
function splitFull(fn) {
  const i = fn.indexOf("/");
  return i < 0 ? { owner: "", repo: fn } : { owner: fn.slice(0, i), repo: fn.slice(i + 1) };
}
// addProjectModal : tunnel PAS À PAS. Nom → Atelier (compte → organisation si plusieurs → dépôt)
// → Production (uniquement les connexions marquées « production » ; sinon message « impossible »)
// → dépôt → « ajouter une autre production ? » → créer. Navigation Retour/Annuler.
function addProjectModal() {
  const insts = state.instances || [];
  const ateliers = insts.filter((i) => (i.role || "atelier") !== "production");
  const prods = insts.filter((i) => i.role === "production");
  const W = { name: "", icon: "", atelier: null, productions: [] };
  const hist = []; // pile des écrans pour « Retour »
  const m = el("modal"), okBtn = el("modal-ok"), cancelBtn = el("modal-cancel");
  m.classList.remove("hidden");
  m.onclick = (ev) => { if (ev.target === m) closeModal(); };

  const head = (n, total, t) => `<h3 id="modal-title">Appairer des dépôts</h3><div class="wiz-head"><span class="wiz-step">Étape ${n}/${total}</span> · ${esc(t)}</div>`;
  function screen(html) { el("modal-body").innerHTML = html; }
  function buttons(okText, okFn) {
    okBtn.classList.toggle("hidden", !okText);
    okBtn.classList.remove("danger-btn"); okBtn.disabled = false;
    okBtn.textContent = okText || ""; okBtn.onclick = okFn || null;
    cancelBtn.textContent = hist.length ? "Retour" : "Annuler";
    cancelBtn.onclick = hist.length ? back : closeModal;
  }
  function go(fn) { hist.push(fn); fn(); }
  function back() { hist.pop(); const prev = hist[hist.length - 1]; prev ? prev() : stepName(); }

  // Liste de choix cliquable (auto-avance). items : {label, sub, value}.
  function pickItems(items) {
    return items.map((it, ix) => `<button type="button" class="pick-item" data-ix="${ix}"><span class="pick-main">${esc(it.label)}</span>${it.sub ? `<span class="pick-sub">${esc(it.sub)}</span>` : ""}</button>`).join("");
  }
  function pickList(items) { return `<div class="pick-list">${pickItems(items)}</div>`; }
  function bindPick(items, onPick) { el("modal-body").querySelectorAll(".pick-item").forEach((b) => b.onclick = () => onPick(items[+b.dataset.ix])); }
  // Habillage coloré par type : atelier (bleu) vs production (ambre), bien distincts.
  const kindCls = (kind) => kind === "production" ? "wiz-prod" : "wiz-atelier";
  const kindBanner = (kind) => kind === "production"
    ? `<div class="wiz-banner"><span class="role-badge role-production">VITRINE</span> <span>la <b>vitrine</b> (production) : on n'y publie que des versions validées, jamais depuis le local</span></div>`
    : `<div class="wiz-banner"><span class="role-badge role-atelier">ATELIER</span> <span>votre <b>terrain de dev</b> : la source de vérité du projet</span></div>`;
  // Liste de dépôts AVEC recherche (les listes peuvent être longues). Filtre en direct sur le nom.
  function searchablePick(headHtml, items, onPick, kind) {
    screen(`<div class="wiz-scope ${kindCls(kind)}">${kindBanner(kind)}${headHtml}<input id="wiz-search" class="inp" placeholder="Rechercher un dépôt…" autocomplete="off" /><div id="wiz-list" class="pick-list" style="margin-top:8px"></div></div>`);
    const draw = (f) => {
      const q = (f || "").trim().toLowerCase();
      const shown = q ? items.filter((it) => (it.label + " " + (it.sub || "")).toLowerCase().includes(q)) : items;
      const box = el("wiz-list");
      box.innerHTML = shown.length ? pickItems(shown) : `<div class="muted" style="padding:8px 2px">Aucun dépôt ne correspond à « ${esc(f)} ».</div>`;
      box.querySelectorAll(".pick-item").forEach((b) => b.onclick = () => onPick(shown[+b.dataset.ix]));
    };
    draw("");
    const s = el("wiz-search"); if (s) { s.oninput = () => draw(s.value); setTimeout(() => s.focus(), 30); }
  }

  // Après le choix d'une connexion : organisation (si plusieurs) puis dépôt. cb(ref).
  async function chooseRepo(kind, instance, cb) {
    const label = kind === "atelier" ? "Atelier" : "Vitrine";
    screen(`${head(kind === "atelier" ? 2 : 4, 4, label + " : chargement des dépôts…")}<div class="skeleton"></div>`); buttons("", null);
    let repos;
    try { repos = (await reposOf(instance)) || []; } catch (e) {
      screen(`${head(kind === "atelier" ? 2 : 4, 4, label)}<div class="callout warn">Lecture impossible : ${esc(cleanErr(e))}</div>`); buttons("", null); return;
    }
    if (!repos.length) { screen(`${head(kind === "atelier" ? 2 : 4, 4, label)}<div class="callout warn">Aucun dépôt accessible sur « ${esc(instance)} ».</div>`); buttons("", null); return; }
    const ownerOf = (r) => splitFull(r.full_name).owner; // forgejo.Repo n'a pas de champ owner séparé
    const owners = [...new Set(repos.map(ownerOf).filter(Boolean))].sort();
    const repoStep = (owner) => go(() => {
      const list = repos.filter((r) => ownerOf(r) === owner);
      const items = list.map((r) => ({ label: r.full_name, sub: r.private ? "privé" : "public", value: r.full_name }));
      searchablePick(head(kind === "atelier" ? 2 : 4, 4, label + " : choisissez le dépôt (" + list.length + ")"),
        items, (it) => { const s = splitFull(it.value); cb({ instance, owner: s.owner, repo: s.repo }); }, kind);
      buttons("", null);
    });
    if (owners.length <= 1) { repoStep(owners[0] || ""); return; }
    go(() => {
      const items = owners.map((o) => ({ label: o, sub: repos.filter((r) => ownerOf(r) === o).length + " dépôt(s)", value: o }));
      screen(`<div class="wiz-scope ${kindCls(kind)}">${kindBanner(kind)}${head(kind === "atelier" ? 2 : 4, 4, label + " : choisissez l'organisation")}${pickList(items)}</div>`);
      bindPick(items, (it) => repoStep(it.value));
      buttons("", null);
    });
  }

  // Étape 1 — nom.
  function stepName() {
    screen(`${head(1, 4, "Nom & icône du projet")}<input id="wiz-name" class="inp" placeholder="ex. mon-site" value="${esc(W.name)}" />
      <label style="margin-top:10px">Icône <span class="muted">(facultatif)</span></label><div class="ep-icogrid" id="wiz-icogrid"></div>`);
    buttons("Suivant", () => { const v = el("wiz-name").value.trim(); if (!v) { toast("Donnez un nom de projet.", "err"); return; } W.name = v; go(stepAtelierConn); });
    const inp = el("wiz-name"); if (inp) { inp.focus(); inp.oninput = () => W.name = inp.value; inp.onkeydown = (e) => { if (e.key === "Enter") okBtn.click(); }; }
    // Grille d'icônes (emoji + icône maison) ; la sélection ne re-rend pas l'écran → le nom saisi est
    // préservé (correction du bug 1.9.1 « changer d'icône efface le nom »).
    bindIconGrid(el("wiz-icogrid"), () => W.icon, (v) => W.icon = v, () => W.name);
  }
  // Étape 2 — atelier : compte git.
  function stepAtelierConn() {
    if (!ateliers.length) { screen(`${head(2, 4, "Atelier")}<div class="callout warn">Aucune connexion « atelier ». Marquez une connexion comme atelier dans Réglages → Connexions → « rôle & PIN ».</div>`); buttons("", null); return; }
    const items = ateliers.map((i) => ({ label: i.name, sub: i.url, value: i.name }));
    screen(`<div class="wiz-scope wiz-atelier">${kindBanner("atelier")}${head(2, 4, "Quel est l'atelier ? (compte git)")}${pickList(items)}</div>`);
    bindPick(items, (it) => chooseRepo("atelier", it.value, (ref) => { W.atelier = ref; go(stepProdIntro); }));
    buttons("", null);
  }
  // Étape 3 — production : intro (ou impossible), puis chooseRepo.
  function stepProdConn() {
    const items = prods.map((i) => ({ label: i.name, sub: i.url, value: i.name }));
    screen(`<div class="wiz-scope wiz-prod">${kindBanner("production")}${head(3, 4, "Quelle est la vitrine ? (production)")}${pickList(items)}</div>`);
    bindPick(items, (it) => chooseRepo("production", it.value, (ref) => { addProd(ref); go(stepAddMore); }));
    buttons("", null);
  }
  // Étape 3 — portée : atelier seul, ou atelier + vitrine. Choix explicite (un projet n'exige qu'un
  // atelier ; la vitrine se rajoute ici ou plus tard via « modifier »).
  function stepProdIntro() {
    const noProd = !prods.length;
    screen(`${head(3, 4, "Portée du projet")}
      <p class="sub">Un projet se crée au minimum avec un <b>atelier</b>. Vous pouvez y relier une <b>vitrine</b> (production) maintenant, ou plus tard via « modifier ».</p>
      <div class="pick-list" style="margin-top:8px">
        <button type="button" class="pick-item" id="scope-solo"><span class="pick-main">🏠 Local + Atelier seul</span><span class="pick-sub">le poste et l'atelier interne, pas de vitrine publique pour l'instant</span></button>
        <button type="button" class="pick-item" id="scope-vitrine"${noProd ? " disabled" : ""}><span class="pick-main">${ico("globe", 14)} Local + Atelier + Vitrine</span><span class="pick-sub">${noProd ? "aucune connexion « production », marquez-en une dans Réglages" : "relier une vitrine (production) à promouvoir"}</span></button>
      </div>`);
    buttons("", null);
    el("scope-solo").onclick = () => { W.productions = []; go(stepAddMore); };
    const sv = el("scope-vitrine"); if (sv && !noProd) sv.onclick = () => go(stepProdConn);
  }
  function addProd(ref) {
    const key = ref.instance + "/" + ref.owner + "/" + ref.repo;
    if (!W.productions.some((p) => p.instance + "/" + p.owner + "/" + p.repo === key)) W.productions.push(ref);
  }
  // Étape 4 — récapitulatif + « ajouter une autre production ? ».
  function stepAddMore() {
    const prodList = W.productions.map((p) => `<li>${esc(p.owner)}/${esc(p.repo)} <span class="muted">(${esc(p.instance)})</span></li>`).join("");
    screen(`${head(4, 4, "Récapitulatif")}
      <div class="wiz-recap">
        <div>${W.icon ? iconHTML(W.icon, "pboard-ico") + " " : ""}<b>${esc(W.name)}</b></div>
        <div style="margin-top:6px"><span class="role-badge role-atelier">ATELIER</span> ${esc(W.atelier.owner)}/${esc(W.atelier.repo)} <span class="muted">(${esc(W.atelier.instance)})</span></div>
        <div class="wiz-recap-t">Vitrine(s) :</div>
        <ul class="wiz-recap-prods">${prodList || '<li class="muted">aucune, local + atelier</li>'}</ul>
      </div>
      ${prods.length ? `<button type="button" class="btn btn-ghost btn-sm" id="wiz-more">${ico("plus", 14)} Ajouter une vitrine</button>` : ""}`);
    buttons("Appairer les dépôts", finish);
    const more = el("wiz-more"); if (more) more.onclick = () => go(stepProdConn);
  }
  async function finish() {
    try { await App().AddProject(W.name, W.icon, W.atelier, W.productions); closeModal(); toast("Dépôts appairés", "ok"); renderProjects(); }
    catch (e) { toast(cleanErr(e), "err"); }
  }

  stepName(); // démarre le tunnel (écran racine, non empilé)
}

// editProjectModal : modifier un projet à tout moment — renommer, icône, changer l'atelier, ajouter/
// retirer des vitrines (passer de « local + atelier » à « local + atelier + vitrine » et inversement).
function editProjectModal(b, opts) {
  if (!b) return;
  opts = opts || {};
  const insts = state.instances || [];
  const ateliers = insts.filter((i) => (i.role || "atelier") !== "production");
  const prodsConn = insts.filter((i) => i.role === "production");
  const oldName = b.name;
  const E = {
    name: b.name, icon: b.icon || "",
    atelier: b.atelier ? { instance: b.atelier.instance, owner: b.atelier.owner, repo: b.atelier.repo } : null,
    productions: (b.productions || []).map((p) => ({ instance: p.instance, owner: p.owner, repo: p.repo })),
  };
  openModal("Modifier le projet", `<div class="field" id="ep-body"></div>`, async () => {
    const er = el("ep-err");
    try {
      const newName = (E.name || "").trim();
      await App().UpdateProject(oldName, newName, E.icon, E.atelier, E.productions);
      // Si on renomme depuis le détail, réaligner la vue sur le NOUVEAU nom (sinon renderProject(ancien)
      // → « projet introuvable » après une opération pourtant réussie).
      if (state.view === "project" && state.projectName === oldName) state.projectName = newName;
      closeModal(); toast("Projet modifié", "ok"); refreshProjectsView();
    } catch (e) { if (er) { er.textContent = cleanErr(e); er.classList.remove("hidden"); } else toast(cleanErr(e), "err"); }
  });
  el("modal-ok").textContent = "Enregistrer";

  async function repoPickInto(kind, conns, onPick) {
    const pick = el("ep-pick"); if (!pick) return;
    if (!conns.length) { pick.innerHTML = `<div class="callout warn">Aucune connexion « ${kind === "atelier" ? "atelier" : "production"} » disponible.</div>`; return; }
    pick.innerHTML = `<div class="ep-picker"><label>Connexion</label><select class="select" id="ep-conn">${conns.map((c) => `<option value="${esc(c.name)}">${esc(c.name)}</option>`).join("")}</select>
      <label style="margin-top:6px">Dépôt</label><input class="inp" id="ep-rsearch" placeholder="Rechercher un dépôt…" autocomplete="off" />
      <div id="ep-rlist" class="pick-list" style="margin-top:6px;max-height:190px;overflow:auto"></div></div>`;
    const loadRepos = async () => {
      const inst = el("ep-conn").value, list = el("ep-rlist"); list.innerHTML = `<div class="skeleton"></div>`;
      let repos = []; try { repos = (await reposOf(inst)) || []; } catch (e) { list.innerHTML = `<div class="callout warn">${esc(cleanErr(e))}</div>`; return; }
      const draw2 = (f) => {
        const q = (f || "").trim().toLowerCase();
        const shown = q ? repos.filter((r) => r.full_name.toLowerCase().includes(q)) : repos;
        list.innerHTML = shown.length ? shown.map((r) => `<button type="button" class="pick-item" data-fn="${esc(r.full_name)}"><span class="pick-main">${esc(r.full_name)}</span><span class="pick-sub">${r.private ? "privé" : "public"}</span></button>`).join("") : `<div class="muted" style="padding:6px">Aucun dépôt.</div>`;
        list.querySelectorAll(".pick-item").forEach((btn) => btn.onclick = () => { const s = splitFull(btn.dataset.fn); pick.innerHTML = ""; onPick({ instance: inst, owner: s.owner, repo: s.repo }); });
      };
      draw2(""); const s = el("ep-rsearch"); if (s) s.oninput = () => draw2(s.value);
    };
    el("ep-conn").onchange = loadRepos; await loadRepos();
  }

  function draw() {
    const prodRows = E.productions.length
      ? E.productions.map((p, i) => `<div class="ep-slot"><span class="role-badge role-production">VITRINE</span> ${esc(p.owner + "/" + p.repo)} <span class="muted">(${esc(p.instance)})</span> <button type="button" class="icon-del" data-rmprod="${i}" title="Retirer cette vitrine" aria-label="Retirer cette vitrine">${ICO_TRASH}</button></div>`).join("")
      : `<div class="muted">Aucune vitrine, projet <b>local + atelier</b>.</div>`;
    el("ep-body").innerHTML = `
      <label>Nom du projet</label><input id="ep-name" class="inp" value="${esc(E.name)}" />
      <label style="margin-top:10px">Icône</label><div class="ep-icogrid" id="ep-icogrid"></div>
      <details class="ep-compo" style="margin-top:12px">
        <summary>⚙ Composition : atelier et vitrines</summary>
        <label style="margin-top:10px">Atelier (source)</label>
        <div class="ep-slot"><span class="role-badge role-atelier">ATELIER</span> ${E.atelier ? esc(E.atelier.owner + "/" + E.atelier.repo) + ` <span class="muted">(${esc(E.atelier.instance)})</span>` : '<span class="muted">non défini</span>'} <button type="button" class="lnk" id="ep-chg-atl">Changer…</button></div>
        <label style="margin-top:10px">Vitrines (production)</label>
        <div id="ep-prods">${prodRows}</div>
        ${prodsConn.length ? `<button type="button" class="btn btn-ghost btn-sm" id="ep-add-prod" style="margin-top:6px">${ico("plus", 14)} Ajouter une vitrine</button>` : `<div class="set-note">Aucune connexion « production » : marquez-en une dans Réglages pour ajouter une vitrine.</div>`}
        <div id="ep-pick" style="margin-top:10px"></div>
      </details>
      <div class="inline-error hidden" id="ep-err" style="margin-top:10px"></div>
      <div style="margin-top:14px;border-top:1px solid var(--line,#2a2a2a);padding-top:10px">
        <button type="button" class="btn btn-ghost btn-sm btn-danger" id="ep-unpair">Désappairer ce dépôt</button>
        <span class="muted" style="margin-left:8px;font-size:12px">Défait l'appariement. Vos dépôts ne sont pas touchés.</span>
      </div>`;
    el("ep-name").oninput = () => E.name = el("ep-name").value;
    // Grille d'icônes (emoji + icône maison) sans re-render destructif (préserve le nom et le focus).
    bindIconGrid(el("ep-icogrid"), () => E.icon, (v) => E.icon = v, () => (b && b.name) || "");
    el("ep-body").querySelectorAll("[data-rmprod]").forEach((btn) => btn.onclick = () => { E.productions.splice(+btn.dataset.rmprod, 1); draw(); });
    const chg = el("ep-chg-atl"); if (chg) chg.onclick = () => repoPickInto("atelier", ateliers, (ref) => { E.atelier = ref; draw(); });
    const addp = el("ep-add-prod"); if (addp) addp.onclick = () => repoPickInto("production", prodsConn, (ref) => { const k = ref.instance + "/" + ref.owner + "/" + ref.repo; if (!E.productions.some((p) => p.instance + "/" + p.owner + "/" + p.repo === k)) E.productions.push(ref); draw(); });
    // Désappairer (#15, 1.19) : défait l'appariement (supprime le projet) — réversible par « Appairer ».
    // Les dépôts (poste, atelier, vitrine) et leur git ne sont pas touchés. Geste local, sans PIN.
    const up = el("ep-unpair"); if (up) up.onclick = () => {
      closeModal();
      confirmDelete({
        title: `Désappairer « ${esc(oldName)} » ?`,
        lead: `L'appariement <b>${esc(oldName)}</b> (poste ↔ atelier ↔ vitrine) sera défait. Vous pourrez le refaire à tout moment par « Appairer ».`,
        items: ["L'appariement et son classement (tags, icône)"],
        safe: ["Vos dépôts locaux, atelier et vitrine ne sont pas touchés", "Aucune donnée git n'est supprimée"],
        confirmLabel: "Désappairer",
        onConfirm: async () => { await App().RemoveProject(oldName); toast("Désappairé", "ok"); if (state.view === "project" && state.projectName === oldName) state.view = "projects"; refreshProjectsView(); },
      });
    };
  }
  draw();
  // Entrée depuis « connecter une vitrine » (projet local+atelier seul) : ouvrir directement le choix
  // de vitrine, sinon guider vers Réglages s'il n'existe aucune connexion « production ».
  if (opts.addVitrine) {
    if (prodsConn.length) repoPickInto("production", prodsConn, (ref) => { const k = ref.instance + "/" + ref.owner + "/" + ref.repo; if (!E.productions.some((p) => p.instance + "/" + p.owner + "/" + p.repo === k)) E.productions.push(ref); draw(); });
    else toast("Aucune connexion « production » : marquez-en une dans Réglages d'abord.", "err");
  }
}

