# Journal des modifications — SituLab

Format : [Keep a Changelog](https://keepachangelog.com/fr/). Versions : [SemVer](https://semver.org/lang/fr/).

## [1.26.2] — 2026-12-30

Version de maintenance : SituLab démarre sur les Ubuntu récents, et les outils de construction sont à jour.

### Corrigé

- **Démarrage sous Ubuntu 24.04 et 26.04.** SituLab dépendait de WebKit2GTK 4.0, retiré d'Ubuntu depuis la 24.04 : ni la fenêtre ni la ligne de commande ne démarraient. Il utilise maintenant WebKit2GTK 4.1. Démarrage vérifié sous Ubuntu 22.04, 24.04 et 26.04, Debian 12 et 13. Sur un poste qui n'a que la 4.0 : `sudo apt install libwebkit2gtk-4.1-0`.
- **Version affichée par macOS** dans les propriétés de l'application : elle était restée à 1.22.0.

### Modifié

- **Construction des versions.** Ubuntu 24.04 remplace 22.04, que GitHub retire le 17 avril 2027. Node.js 24 remplace 22 pour le contrôle du code.

### Ajouté

- **Contrôle nocturne des failles** (`veille.yml`) sur les trois systèmes livrés : une faille publiée entre deux versions est repérée sans attendre la suivante.

### Sécurité

- **Wails 2.17.1.** Sous Linux, un cadre intégré à la fenêtre ne peut plus atteindre les commandes internes de l'application ([GHSA-r5j2-ghh9-2jqw](https://github.com/wailsapp/wails/security/advisories/GHSA-r5j2-ghh9-2jqw)). Le seul cadre de SituLab, l'aperçu HTML, bloquait déjà les scripts.
- **cross-spawn 7.1.2**, outil de développement non livré : faille critique corrigée (GHSA-w3gc-668g-rf8f).

## [1.26.1] — 2026-12-29

### Corrigé

- **Navigateur sous Linux.** Grand-Désert ne trouvait pas SituLab, déclaré seulement à Chromium : l'extension ne pouvait pas s'appairer. SituLab se déclare maintenant aux deux. Un navigateur lancé avec un autre dossier de profil (`--user-data-dir`) reste hors de portée.
- **Retrait de la déclaration sous Linux et macOS.** SituLab retire la sienne chez chaque navigateur, y compris celle de la 1.26.0, et laisse celle d'un autre programme ou un fichier illisible.

### Modifié

- **Construction des versions.** Une panne du serveur de paquets ne bloque plus la CI : téléchargements bornés, trois essais, miroir de secours et durée maximale par travail. Le linter est figé en v2.16.0.

## [1.26.0] — 2026-12-29

**Dialogue avec le navigateur.** Par l'extension SituLab, un agent peut demander à voir une page ouverte dans le navigateur de l'utilisateur. L'utilisateur décide, SituLab transmet. Lecture seule : aucune action dans une page.

### Ajouté

- **Réglages › Navigateur.** Trois règles : toujours, uniquement quand SituLab est déverrouillé (par défaut), jamais. « Toujours » demande le PIN. L'écran montre les navigateurs appairés, reliés ou absents, et les pages reçues ; il se met à jour seul.
- **Pastille « Web »**, à côté de Git, Cloud et Lab, et dans la mini-vue : relié, à appairer, absent, verrouillé ou en panne. Elle suit l'état en direct ; un clic ouvre Réglages › Navigateur. Le diagnostic donne le même état.
- **Module « Navigateur »** (Réglages › Modules) : affiche ou masque l'onglet, la pastille et les adresses web. Masquer ne coupe pas le dialogue.
- **Appairage par code et PIN.** L'extension en fait la demande, les deux côtés affichent le même code à six chiffres, et le PIN est toujours exigé. Une révocation prend effet immédiatement.
- **`situlab nav`** : `status`, `tabs`, `page`, `shares`, `share`. `nav page` exige une raison (`--intent`), que l'utilisateur lit avant de décider. Codes de sortie : `5` refusé, `6` sans réponse, `7` dialogue fermé ou navigateur absent.
- **MCP** : `nav_status`, `nav_tabs`, `nav_page`, `nav_shares`, `nav_share_read`. L'image de la page arrive dans un bloc image. Un appel annulé par le client retire la question du navigateur.
- **Adresses web d'un projet**, dans sa fiche. L'extension reconnaît ainsi le dépôt et le spoke d'une page. `situlab map` les donne (champ `web_origins`).
- **Journal** : une ligne par demande, par partage et par lecture d'un partage, sans contenu de page.
- **Fenêtre PIN.** Une réponse ne vaut que pour la demande affichée. Une demande qui perd son objet referme sa fenêtre.
- **Fiche AGENTS.md toujours à jour.** SituLab la vérifie à l'ouverture, toutes les 30 minutes et à chaque appairage. La section « Notre collaboration » est gardée telle quelle ; tout autre texte ajouté à la main est mis de côté dans un exemplaire daté. Agent IA montre la dernière mise à jour, le journal les garde toutes (`agents.doc`).
- **« Dire bonjour à mon agent »** : une ligne nomme le navigateur appairé et donne la route, en CLI comme en MCP. La fiche le nomme aussi.
- **Serveur MCP.** Il indique à l'agent, dès la connexion, la fiche à lire et la route du navigateur. Il se reconnecte à SituLab après une relance ou une longue inactivité.
- **Reprise du service.** Quand la fenêtre qui servait les agents se ferme et qu'une autre reste ouverte, celle-ci prend le relais en quelques secondes.

### Corrigé

- **Module « Lab »** : son interrupteur se rallumait seul, le choix n'était pas enregistré.

### Sécurité

- Rien n'est servi à une extension avant sa preuve : une signature ECDSA P-256 propre à chaque connexion. Les navigateurs appairés et la règle sont signés par la clé du poste : un fichier modifié à la main est ignoré.
- Un second filet masque les secrets reconnus dans les textes reçus, après celui de l'extension.
- Les pages reçues restent en mémoire : 20 au plus, 64 Mio, 24 heures.

## [1.25.4] — 2026-12-29

Refonte de la **purge des données des agents IA** : elle atteint enfin le gros du volume, épargne les sessions ouvertes, rend un rapport exact et peut se faire seule.

### Ajouté

- **Purge automatique.** Toutes les 30 minutes, ou à 3 h chaque nuit, chaque dimanche ou le 1er du mois. Un réglage global vaut pour tous les agents, et chacun peut avoir son propre rythme. Désactivée tant qu'aucune fréquence n'est choisie. Elle fonctionne session verrouillée (aucun secret requis) et respecte le mode lecture seule.
- **Nuit manquée.** Poste éteint ou en veille : une pastille s'allume sur « Agent IA » et la page demande s'il faut faire la purge maintenant. Oui : purge et rapport. Non : on attend la prochaine échéance. Une seule alerte, quel que soit le nombre de nuits manquées.
- **Rapport de purge.** Fichiers réellement supprimés et volume réellement libéré, par agent, avec ce qui a été épargné et ce qu'un programme tenait ouvert. Le dernier rapport reste consultable, purges automatiques comprises ; un passage sans rien à effacer ne le remplace pas.
- **Purges au journal** (Réglages, Journaux) : manuelles, automatiques et nuits manquées, avec le détail par agent et l'état (succès, partiel, échec, non réalisée). Elles sont retenues même au niveau « échecs seulement ». L'état s'affiche désormais pour toutes les opérations du journal.
- **Bouton d'arrêt dans la barre de titre**, à côté du repli : laisser tourner, fermer et relancer, ou fermer. Il fonctionne aussi session verrouillée et dans la mini-vue. Jusqu'ici, seul le menu du picto permettait de quitter.
- **« Tout purger »** pour traiter tous les agents d'un coup.

### Corrigé

- **Espaces de travail temporaires de Claude Code** (`%TEMP%\claude`), journaux MCP et journaux de Claude Desktop : jamais purgés jusqu'ici, ils peuvent peser plusieurs gigaoctets.
- **Sessions ouvertes épargnées.** La purge pouvait effacer l'historique d'une session en cours. Les sessions de Claude Code sont désormais reconnues une à une (registre et processus vivant), y compris avec un autre dossier de configuration ou quand la session est reprise pendant la purge ; pour les autres agents ouverts, les données récentes sont gardées.
- **Seul ce qui est reconnu comme produit par l'agent s'efface.** La purge prenait tout sauf une liste d'exceptions ; un jeton de messagerie, un arbre de travail git ou un outil tiers rangé dans le même dossier pouvait partir. Tout ce que SituLab ne reconnaît pas est maintenant gardé, et l'aperçu le montre. La purge n'entre pas dans un dossier qui est un lien.
- **Volumes affichés.** Ce qui sera libéré et ce qui est gardé sont distingués ; les chiffres sont recalculés dès la fin de la purge.
- **Login de Claude Desktop.** `Local State` et `Network` (clé et cookies de session) sont gardés, ainsi que les extensions.
- **Contenus de l'utilisateur gardés** : commandes, agents, skills, règles, thèmes, consignes, scripts, tâches planifiées et mémoire des sous-agents. La mémoire automatique des projets de Claude Code, elle, est effacée quand aucune session n'est ouverte.
- **Fermeture pendant une purge** : la purge s'arrête proprement, l'écrit au rapport et au journal, et le reste part à la purge suivante.
- **« Quitter » depuis le picto.** La question de sauvegarde pouvait s'afficher dans une fenêtre repliée, après le retrait du picto : SituLab restait actif et invisible. La fenêtre s'affiche désormais, et le picto ne part qu'à la fermeture effective.

### Modifié

- **La purge « à la fermeture » est retirée**, sans objet depuis que SituLab est résident. Rien ne s'active tout seul : les agents qui étaient cochés suivent le réglage global, les autres restent sur « jamais ».
- **Confirmation par bouton**, après l'aperçu détaillé, à la place de la saisie de « PURGER ».

## [1.25.3] — 2026-12-25

Accès à la **mini-vue** (le popover résident) depuis le **menu du picto**, pour les bureaux **Linux** où le clic gauche ne l'ouvre pas.

### Corrigé

- **Mini-vue accessible sous Linux (GNOME / Ubuntu).** Le clic gauche sur le picto de la zone de notification ouvre la mini-vue sur Windows et macOS ; sous Linux, l'indicateur (StatusNotifierItem / AppIndicator) n'émet **pas** d'événement « Activate » au clic gauche — il ouvre directement le menu —, si bien que seul l'affichage en grande fenêtre était atteignable. Ajout d'une entrée de menu **« Aperçu rapide »** (en tête) qui affiche la mini-vue sur tous les systèmes. Aucun changement sur Windows/macOS, où le clic gauche continue d'ouvrir directement la mini-vue.

## [1.25.2] — 2026-12-25

Correctif d'outillage, **sans aucun changement fonctionnel** par rapport à 1.25.1. Republication après l'échec de promotion de `v1.25.1` (job `quality` — gofmt).

### Corrigé

- **Fins de ligne de `internal/config/config_test.go` remises en LF.** Le fichier avait été figé en CRLF (normalisation d'EOL maladroite), ce que `gofmt` du job `quality` refuse (bloquant) lors de la promotion en vitrine. Aucun autre fichier n'était concerné ; le contenu du test est inchangé.

## [1.25.1] — 2026-12-24

Renommage d'interface : la catégorie de connexion **« WebDAV » devient « lab »**, au même rang que **git** et **cloud**. Socle sécurité du moteur inchangé.

### Modifié

- **« WebDAV » → « lab » dans toute l'interface.** Un jeton lab.apcom ouvre l'accès **WebDAV** *et* l'**API** ; le nommer « WebDAV » était réducteur. Le menu latéral, la vue, la section de réglages (**« Connexions lab »**), les pastilles de santé, le plateau résident et le lanceur de job (« Dire bonjour ») parlent désormais de **lab**. Les mentions du **transport** WebDAV/HTTPS et l'accès **cloud** par WebDAV (kDrive) sont conservés — ce sont des protocoles, pas la catégorie.
- **Nouveau picto « lab »** (fiole/erlenmeyer), cohérent avec les icônes git et cloud, partout où apparaît la connexion lab.
- **Présentation de lab** ajoutée dans Réglages ▸ Connexions lab : un seul jeton ouvre WebDAV + API.

## [1.25.0] — 2026-12-24

Refonte des **sauvegardes d'environnement vers lab.apcom : « sans secret »**, avec les correctifs de récupération préparés sous 1.24.9 (jamais publiés séparément, consolidés ici). Socle sécurité du moteur inchangé.

### Sécurité

- **Les sauvegardes lab ne contiennent plus aucun secret.** Une sauvegarde est désormais une **cartographie** (réglages non secrets + URL distante de chaque dépôt local) ; jetons, clés et mots de passe **restent dans le trousseau local et ne quittent jamais la machine**. Correction du vrai défaut de restauration : les sauvegardes étaient scellées sous le **secret du jeton WebDAV**, si bien que régénérer ce jeton — ce que conseillait la procédure de secours — rendait toute restauration impossible (`cipher: message authentication failed`).
- **Clé de déchiffrement = le PIN.** Chaque sauvegarde est scellée par une clé de backup aléatoire (BK), elle-même déposée sur le lab **enveloppée sous (PIN + poivre servi par le lab)**. Changer de **jeton** ou de **PIN** ne casse plus jamais une restauration ; le lab ne voit jamais le PIN ni la BK en clair. Crypto réutilisant les primitives existantes (SealBlob/OpenBlob), **aucune primitive nouvelle**.

### Ajouté

- **Récupération guidée sur machine neuve.** La restauration demande le **PIN du poste d'origine** (déchiffrement), applique la cartographie, puis ouvre un **assistant de reconstruction** : recoller un jeton neuf par connexion et **re-cloner les dépôts depuis l'atelier** en un clic. Point d'entrée dans l'onboarding (après le PIN) et dans « Actions nécessaires ».

### Corrigé

- **Modale « Récupérer depuis lab » illisible et trop haute** (préparé en 1.24.9) : lignes fondues dans la carte → fond/bordure/texte contrastés ; hauteur bornée avec défilement interne.
- **Instance de test isolée (`SITULAB_CONFIG_DIR`) ne touche plus l'autostart global de l'OS** (préparé en 1.24.9) : une instance lancée depuis un autre dossier ne détourne ni n'efface plus l'entrée de démarrage `HKCU…\Run\SituLab` de l'installation principale.

### Lab

- Contrat backup **2.3** côté lab.apcom : `GET /api/espace/backup/pepper` (poivre du membre) et `PUT`/`GET /api/espace/backup/key` (BK enveloppée), rangés par **identité membre** (survivent à la régénération du jeton), hors de la rétention 10/10.

## [1.24.8] — 2026-12-18

Patch d'affichage (suite de 1.24.7). Socle sécurité inchangé (Go 1.27.5).

### Corrigé

- **Carte « Spoke référent » : noms repliés caractère par caractère.** Le correctif 1.24.7 affichait bien les noms en entier, mais le fil animé du flux (`flex: 1`) écrasait les nœuds, qui se repliaient alors en colonne (« Sit / uL / ab », « spoke- / situla / b »). Les nœuds prennent désormais la **largeur de leur contenu** (`flex: 0 0 auto`, sans rétrécissement) et s'affichent **sur une seule ligne** ; le fil absorbe l'espace restant.

## [1.24.7] — 2026-12-18

Patch d'affichage. Socle sécurité inchangé (Go 1.27.5).

### Corrigé

- **Carte « Spoke référent » : noms tronqués.** Dans le flux « dépôt git → spoke » de la fiche d'un dépôt, les deux nœuds (nom du dépôt et nom du spoke) étaient coupés par une ellipse (ex. « S… », « spo… ») à cause du plafond `max-width: 42%` + troncature hérités du système de cartes-flux. Dans cette carte, les deux noms s'affichent désormais **en entier** (repli à la ligne si nécessaire), lisibles quelle que soit la largeur du panneau.

## [1.24.6] — 2026-12-17

Version de **republication**. La promotion vitrine de 1.24.5 a poussé le commit mais échoué à l'étiquetage (`tag v1.24.5 already exists` côté GitHub) : 1.24.6 reprend **le même contenu que 1.24.5** sous un tag vierge, pour une Release propre. **Aucun changement fonctionnel** depuis 1.24.5. Socle sécurité inchangé (Go 1.27.5).

## [1.24.5] — 2026-12-17

Patch d'affichage, après confirmation en ligne que la récupération des réglages (1.24.4) fonctionne. Basé sur **1.24.4**. Aucune évolution côté sécurité du moteur (Go 1.27.5).

### Corrigé

- **Sauvegarde automatique affichée « manuelle ».** Le bandeau de progression (`bkTriggerLabel`) ne connaissait que `on_open` / `on_close` : toute autre valeur, **y compris `auto`**, retombait sur « manuelle ». Une sauvegarde déclenchée par la cadence 30 min s'annonçait donc « Sauvegarde manuelle en cours ». Le déclencheur `auto` affiche désormais **« automatique »** (commentaires backend alignés).
- **Badge « plus récente » terne dans la récupération.** La liste de récupération des réglages utilisait la classe inexistante `pill ok` (rendue en gris neutre). Badge repris en **chip d'accent** (`pill latest`).

### Modifié

- **Style de la fenêtre « Récupérer les paramètres depuis lab ».** Chaque sauvegarde s'affiche en ligne soignée : **pastille d'icône** (bouclier) à gauche, nom + badge, méta (**horodatage** avec picto horloge · taille), et **affordance de téléchargement** révélée au survol. Cohérent avec la charte du produit.

## [1.24.4] — 2026-12-17

Correctif de la **récupération des réglages depuis lab** (révélé au premier aller-retour réel avec lab 2.2.0) et retrait de l'ancien export `.slbak` local de Réglages. Basé sur **1.24.3**. Aucune évolution côté sécurité du moteur (Go 1.27.5).

### Corrigé

- **Liste des sauvegardes de réglages illisible.** Lab 2.2.0 renvoie `backups[].id` en **nombre** ; SituLab l'attendait en chaîne → `cannot unmarshal number into …id of type string`, donc impossible de lister (et donc de récupérer). Le décodage de la réponse lab (liste **et** écho du push) devient **tolérant** : `id` en nombre ou en chaîne, et noms de champs alternatifs (`name`/`filename`, `created`/`created_at`, `hash`/`sha256`, `size`/`bytes`). La vérification d'intégrité sha256 du push, auparavant sautée quand l'écho ne se décodait pas, fonctionne de nouveau.
- **Récupération tolérante à la clé.** La récupération tente la sauvegarde par son `id`, et si lab répond **404**, résout l'identifiant « de l'autre forme » (id ↔ nom) via la liste et réessaie une fois — robuste quelle que soit la convention de clé du contrat.

### Retiré

- **Ancien export/import `.slbak` de Réglages ▸ Compte & sécurité.** La sauvegarde de configuration vit désormais **uniquement** dans le module **BACKUP** (vers lab, chiffrée, automatique 30 min). Le moteur `.slbak` reste en interne (réutilisé par la sauvegarde lab) ; seule l'interface locale de fichier est retirée.

## [1.24.3] — 2026-12-17

**Hub du cycle 1.24** — tout ce qui a été livré depuis la dernière version publique **1.22.22**, regroupé en une seule release (incréments 1.24.0 → 1.24.3, **sans date par incrément**). Fil conducteur : lab.apcom devient une **plateforme logicielle médiée** — un projet de type logiciel reçoit un **backend de données dédié** et une **surface fichier**, l'employé **cadre** puis **construit** son app auto-hébergée, et SituLab **sauvegarde ses réglages chiffrés** — le tout **à travers SituLab** : clé nominative jamais remise à l'agent, écritures sous **politique PIN**, création de schéma **réservée à l'humain**. Socle sécurité inchangé (**Go 1.27.5**).

### 1.24.3 — Surface fichier du companion, PIN WebDAV par classe, sauvegarde des réglages

**Ajouté**

- **Surface fichier du companion lab (2.1).** L'arborescence **servie** d'un projet (la maquette publiée), distincte des données : `situlab sftp manifest <slug>` (inventaire avec tailles/ETag/sha256, sans rapatrier les octets ; `--if-none-match` pour un **304** « inchangé »), `sftp cat` (lecture), `sftp put-file` (publication depuis un fichier local ; `--if-match` → **412**, `--on-exist`, plafond 25 Mio), `sftp mv` (réorganisation), `sftp rm` (suppression). MCP : `lab_manifest`, `lab_file_read`, `lab_file_write`, `lab_file_move`, `lab_file_delete`. `.versions/` refusé en écriture. Même clé nominative WebDAV, aucun nouveau secret ; l'agent passe par SituLab.
- **Politique PIN WebDAV par CLASSE (4 au lieu de 2).** Lecture (sans PIN par défaut — inspecter/manifeste en autonomie), Publication, Réorganisation, Suppression ; chaque classe réglable Sans PIN / PIN requis / Interdiction en fenêtre. Fail-closed.
- **Sauvegarde CHIFFRÉE des réglages vers lab.apcom (lab ≥ 2.2.0).** Seconde destination, en plus des `.slbak` locaux : SituLab pousse une copie **chiffrée** de l'environnement complet (réglages, dépôts, connexions git/cloud/**WebDAV**, trousseau ré-enveloppé) vers lab, scellée sous le secret du **jeton WebDAV** (reconstructible sur un poste neuf). Opération **cœur ↔ lab**, invisible à l'agent (aucun verbe CLI/MCP). Centre BACKUP scindé en deux (paramètres / dépôts), récupération par liste. Lab ne reçoit que du **chiffré opaque** ; rétention des 10 dernières côté lab.

**Modifié**

- **Centre de mises à jour.** La notification de mise à jour du pied de menu pointe désormais vraiment vers le centre de réglage ; dans la mini-fenêtre, la version en fond est cliquable et ouvre le centre en grande fenêtre.
- **Cadence des sauvegardes forcée à 30 min.** Les options de fréquence sont retirées : tous les plans **gérés** tournent en arrière-plan toutes les 30 min, en incrémental (les plans hérités mono-dépôt restent manuels). La sauvegarde des paramètres suit la même cadence.
- **Page « Dépôts git » et message « Lancer un projet lab ».** Bouton « Organiser mes dépôts » en action principale (icône adaptée) ; message d'ouverture d'un projet lab allégé (les mécaniques de la plateforme vivent dans le guide agent du lab), garde-fou de médiation renforcé.
- **`docs/AGENTS.md`** : surface fichier du companion documentée.

### 1.24.2 — Relations dépôt ↔ spoke ↔ KERNEL, spoke référent en carte-flux

**Ajouté**

- **Spoke référent en carte-flux (fiche d'un dépôt).** Le `<select>` laisse place à une carte qui montre le lien animé **dépôt git → spoke**, l'identité du spoke (mission, KERNEL parent, présence de la procédure de lancement) et des actions **Changer / Retirer**, à l'image de « CORPUS relié » juste en dessous. Sans spoke relié, une invite riche propose d'en relier un.
- **Liaison spoke depuis la liste « Dépôts git ».** Chaque carte porte une **pastille** du spoke référent quand il existe, et une action **spoke** au survol (relier / changer / retirer) via un sélecteur partagé avec la fiche détail.
- **Interrelations dépôt ↔ spoke ↔ KERNEL dans `situlab map` et MCP `situlab_map`, résolues dans les deux sens.** Sur un dépôt : `spoke_ref` + `spoke_ref_kernel` (chaîne dépôt→spoke→KERNEL) ; sur un spoke : `spoke_kernel` + `referenced_by[]` (les dépôts qu'il sert) ; sur un KERNEL : `spokes[]`. Champs `omitempty`.
- **Guide agent de la plateforme lab dans la chaîne de contexte.** `WebDAVChain` expose `lab_agent_doc`, dérivé de l'origine de la connexion WebDAV (`<origine>/docs/agent.md`), donc multi-tenant. `situlab retours chain` et MCP `retours_chain` le remontent.

**Modifié**

- **Message « Dire bonjour à mon agent ».** Onglets renommés : « Lancer une ouverture » devient **« Lancer un spoke »**, « WebDAV » devient **« Lancer un projet lab »** ; segment restylé, libellés sur une seule ligne. Le message d'ouverture d'un spoke liste les **dépôts git qui le référencent** ; celui d'un KERNEL, ses **spokes**. Le message « Lancer un projet lab » invite l'agent à lire le **guide agent du lab** (`lab_agent_doc`) pour se contextualiser.
- **`docs/AGENTS.md`** : relations dépôt ↔ spoke ↔ KERNEL documentées dans la carte.

### 1.24.1 — Companion de lab 2.1 (cadrage, schéma humain, fichiers)

Le round-trip live des capacités distantes (capabilities, schema-request, fichiers, enveloppe d'erreur enrichie) s'active une fois **lab 2.1 déployée** ; côté SituLab, prêt et testé (unitaire).

**Ajouté**

- **`labdata capabilities <slug>` — cadrage en une lecture.** Manifeste des **collections + champs**, **tiers d'accès** par opération, **auth utilisateur**, **runtime front**, **limites** et **types** : l'agent sait *ce que le BaaS permet* avant de proposer ou coder. Lecture (sans PIN).
- **Boucle « demande de schéma » agent→humain.** `labdata schema-request <slug> --data '{"changes":[…]}'` **propose** un changement (`create_collection`/`add_field`/`set_access`/`enable_auth_user`) — **l'agent n'écrit jamais le schéma**, un **humain approuve côté lab** ; `labdata schema-status <slug> <id>` suit l'avancement. Écriture → **politique PIN** du dépôt.
- **Fichiers (multipart).** `labdata create/update … --file champ=@/chemin` (répétable) téléverse en **multipart/form-data** (SituLab lit le fichier local et le streame avec la clé, jamais remis à l'agent) ; `labdata file <slug> <coll> <id> <filename> [--out]` **récupère** un fichier (écrit sur disque — le binaire ne transite pas par l'IPC). Écritures → politique PIN.
- **MCP** : `labdata_capabilities` / `labdata_schema_request` / `labdata_schema_status` / `labdata_file`, et `labdata_create` / `labdata_update` acceptent désormais un tableau **`files`** `[{field,path}]`. **Fenêtre** : bindings `LabdataCapabilities` / `LabdataSchemaStatus` / `LabdataFileGet` / `LabdataSchemaRequest` / `LabdataCreateFiles` / `LabdataUpdateFiles` (même porte PIN, `afterWrite`).

**Modifié**

- **Erreurs DONNÉES enrichies.** SituLab lit désormais l'enveloppe lab 2.1 `{error:{code,message,target,fields}}` : le **404** distingue **projet / collection / enregistrement** (champ `target`) et les **400/422** remontent les **erreurs de validation par champ** (`fields`) — l'agent s'auto-corrige et conseille le user précisément. Rétro-compatible (repli sur le message générique, et sur la forme héritée `{error:"texte"}` du challenge Basic). Ajout du mapping **429** (trop de requêtes).
- **Aligné sur lab 2.1 en ligne (contrat figé).** `schema-request` accepte le **202 Accepted** (accusé d'une demande en revue, pas 200). Statuts réels d'une demande = **pending / applied / rejected / error** (pas d'état « approved » : l'approbation humaine **applique** directement — l'agent constate via `status=applied` ou via `schema_rev` qui change dans `capabilities`). Les **401/429** gardent une forme héritée hors enveloppe (anti-bruteforce de la clé Basic) : non parsés comme enveloppe structurée. **Collections à propriétaire** : lab ne pose l'`owner` que pour l'acteur *user* (front) ; l'agent (clé d'équipe) **fournit `owner` lui-même** dans un `create` sur collection owner-scoped.

**Sécurité**

- Les nouvelles capacités **respectent les garde-fous** : SituLab reste le **canal unique**, la clé nominative **ne quitte jamais le cœur**, la **création de schéma reste humaine** (l'agent propose, lab dispose), et les bornes d'entrée s'étendent au **nom de fichier** (segment simple, sans `/` ni `..`). L'API de schéma directe et l'UI admin demeurent **hors de portée** du canal agent.

### 1.24.0 — Passerelle DONNÉES médiée (labdata)

**Passerelle DONNÉES médiée** (lab.apcom **2.0**, contrat **1.24**) : un projet de type **logiciel** reçoit côté lab un **backend de données dédié** (une instance par projet, en loopback du serveur lab, **jamais exposée au web**). L'agent de l'employé n'a **jamais** d'accès direct ni d'identifiant backend : il lit/écrit ses données **à travers SituLab**, qui porte la **même clé nominative WebDAV** que mapping/version/retours/diffusion — **aucun nouveau secret, aucune rotation parallèle**, attribution par membre conservée.

**Ajouté**

- **`labdata` — lire/écrire les données d'un projet logiciel (agent + fenêtre).** SituLab relaie les appels **CRUD** vers l'endpoint DONNÉES de lab (`{base}/api/espace/app/<slug>/collections/<coll>/records[/<id>]`, `…/health`) en **injectant la clé nominative** (jamais remise à l'agent), **cloisonné par `<slug>`**. Lectures (sans PIN, session déverrouillée) : `situlab labdata agent <slug>` (sert **agent.md**, la source de vérité, **servie telle quelle**), `labdata health <slug>` (sonde ; le backend peut démarrer à la volée), `labdata list <slug> <coll> [--filter --sort --page --per-page]` (page PocketBase), `labdata get <slug> <coll> <id>`. Écritures : `labdata create <slug> <coll> --data '{…}'`, `labdata update <slug> <coll> <id> --data '{…}'`, `labdata delete <slug> <coll> <id>` — **écriture distante → la politique PIN du dépôt WebDAV** (sans PIN | PIN | interdiction), **attribuée au membre porteur de la clé** côté lab (source `situlab`, `actor_kind=agent`). MCP : `labdata_agent` / `labdata_health` / `labdata_list` / `labdata_get` / `labdata_create` / `labdata_update` / `labdata_delete` (le champ `data` accepte un objet natif ou une chaîne JSON). Surface fenêtre : bindings `Labdata*` (même porte PIN, `afterWrite`).
- **Transport décidé : capacité native (pas de proxy HTTP).** L'accès données est exposé à l'agent **par la CLI et le MCP** (comme retours/diffusion), la clé restant au démon — et non par un proxy local qui exposerait un port et contournerait la porte PIN.

**Sécurité**

- Les enregistrements **CRUD** passent par le relais `/api/*` du backend uniquement ; l'**UI admin** et l'**API de schéma** (collections) ne sont **pas** joignables par ce canal (schéma géré côté lab). Bornes d'entrée côté SituLab (nom de collection `[A-Za-z0-9_]`, id `[A-Za-z0-9_-]`, charge utile = **objet JSON** strict) pour couper l'injection de chemin et les 400/422 inutiles. Mapping clair des codes du contrat : 401 clé invalide · 403 hors périmètre · 404 inconnu · 409 projet non-logiciel · 503 backend indisponible.

## [1.22.22] — 2026-12-12

Cycle **1.22**. **Correctif diffusion** : lecture du détail d'une diffusion configurée. Aucune évolution sécurité (Go 1.27.5).

### Corrigé

- **Panneau Diffusion « non configuré » alors que lab l'a bien configurée.** Le GET détail de lab renvoie la config **imbriquée** sous une clé `diffusion` (comme la réponse de `publier`) ; SituLab la décodait **à plat** et ne récupérait que le `slug` — domaine, hôte SFTP, docroot, secret et journal apparaissaient vides. Le décodage est désormais **tolérant** aux deux formes (à plat **ou** enveloppe `diffusion`), en préférant l'enveloppe quand elle porte réellement la config. `sftp diffusion show`, `sftp_diffusion` et le panneau fenêtre affichent maintenant l'état réel (domaine, cible, `secret_set`, statut, publications).

## [1.22.21] — 2026-12-12

Cycle **1.22**. **Diffusion : déclencher la publication + interface dédiée** (contrat lab.apcom **1.2.3**). Après avoir câblé la **configuration** d'accès en 1.22.19, SituLab **déclenche** désormais la publication de la maquette vers son domaine, lit le **journal** enrichi, et offre un **panneau Diffusion** dans l'interface Dépôt WebDAV. Plus un correctif d'affichage de la matrice Dépôts git. Aucune évolution côté sécurité (reste sur Go 1.27.5).

### Ajouté

- **Publier vers le domaine (agent + fenêtre).** `situlab sftp diffusion publish <slug> [--ref <version>] [--by <libellé>]` (MCP `sftp_publish_diffusion`) déclenche, côté lab, l'envoi SFTP **synchrone** de la maquette : **miroir du docroot** (dépose + **élague**), bilan `uploaded`/`pruned` rendu à la fin. `--ref` défaut = version **courante** ; idempotent (republier = re-synchronisation). **Écriture distante → la politique PIN du dépôt WebDAV** (sans PIN | PIN | interdiction). Pré-requis : diffusion **configurée** (sinon le serveur répond « non configurée »). Le journal des publications porte désormais `uploaded`/`pruned` (alias historiques `files_sent`/`files_pruned`/`actor`/`created_at` tolérés).
- **Panneau Diffusion dans l'interface Dépôt WebDAV.** Chaque carte projet ouvre une vue dédiée : **héro** du domaine (état `à jour` / `en attente` / `jamais publié`, version courante), tuiles de **config** (hôte SFTP, auth, docroot, secret scellé), bouton **Publier maintenant** (désactivé si le secret n'est pas posé), et **journal** des publications (date, version, envoyés/élagués, auteur). Rendu soigné, cohérent avec la charte ; la **configuration du secret** reste côté lab / CLI.

### Corrigé

- **Matrice Dépôts git : plus de troncage.** Les colonnes LOCAL / ATELIER / VITRINE débordaient (scroll horizontal, vitrine coupée) sur une fenêtre standard. La grille devient **responsive** : les colonnes se **rétractent** pour épouser la largeur (les libellés de branche s'ellipsent, nom complet au survol), les **trois piliers restent toujours visibles** — sans agrandir la fenêtre.

## [1.22.20] — 2026-12-12

Cycle **1.22**. **Persistance de l'utilitaire résident**. SituLab étant un **résident** de la zone de notification, il doit se **relancer tout seul** à l'ouverture de session — sans aucun réglage. Jusqu'ici le lancement au démarrage était désactivé par défaut et ne se réparait pas après une mise à jour (binaire remplacé) : au reboot, plus d'icône. Corrigé. Aucune évolution côté sécurité (reste sur Go 1.27.5).

### Corrigé

- **Lancement au démarrage ACTIF par défaut, auto-réparé.** La préférence passe en **tri-état** (`autostart` : absent = **actif par défaut**, `true` = actif, `false` = **refus explicite** de l'utilisateur, respecté). À **chaque ouverture**, SituLab **ré-aligne** l'entrée de démarrage de l'OS (registre `HKCU\…\Run` sous Windows) sur le chemin **courant** de son exécutable : une mise à jour ou un déplacement du binaire ne casse plus la persistance (c'était la cause du « plus d'icône au redémarrage après mise à jour »). L'app tourne avec les droits de l'utilisateur → bon profil. Best-effort : n'empêche jamais le démarrage.
- **Installateur : entrée de démarrage posée dès l'installation.** L'installateur Windows (NSIS) écrit l'entrée `Run` de l'utilisateur vers le binaire installé (et la retire à la désinstallation), garantissant la persistance **même avant le premier lancement**. Cohérent avec le PATH utilisateur déjà posé. Le commutateur **Réglages ▸ Lancer au démarrage** reste disponible pour un refus explicite ; il s'affiche désormais à **ON** par défaut (reflet fidèle).

## [1.22.19] — 2026-12-11

Cycle **1.22**. **Diffusion vers un domaine externe** (contrat lab.apcom **1.2.1**) : lab peut publier la maquette d'un projet par **SFTP** vers son propre **domaine** ; SituLab permet à l'agent de **pousser et consulter la configuration d'accès** de cette diffusion. Le **déclenchement** de la publication reste **côté lab** (un endpoint de publication par API est annoncé pour 1.2.2). Aucune évolution côté sécurité (reste sur Go 1.27.5).

### Ajouté

- **Config de diffusion SFTP (lecture).** `situlab sftp diffusion` affiche le **digest** des projets ayant une diffusion (slug, domaine, statut `jamais | a_jour | en_attente`) ; `sftp diffusion show <slug>` détaille un projet — domaine, `sftp{host,port,user,auth}`, `remote_path`, `secret_set`/`passphrase_set` (jamais le secret), statut, réf courante, dernière publication et **journal** des publications. MCP : `sftp_diffusions`, `sftp_diffusion`. Auth = la **clé de dépôt** WebDAV (comme mapping/version/retours).
- **Enregistrer/mettre à jour un accès de diffusion (écriture).** `situlab sftp diffusion set <slug> --domain --host --port --user --auth key|password --secret-file <fichier> --passphrase-file <fichier> --path <docroot>` (MCP : `sftp_set_diffusion`). Le **secret** (clé privée ou mot de passe) est transmis **une seule fois** et **scellé** côté lab — jamais relu ; en CLI il se lit depuis un **fichier** (jamais inline). **MAJ partielle** : sans secret, l'existant est **conservé** (on peut ne changer que `--path`, `--domain`, etc.). Validation locale : domaine sans schéma ni chemin, `remote_path` non vide ni racine ni `..`, `auth` ∈ {password, key}. **Écriture distante → la politique PIN du dépôt WebDAV** (sans PIN | PIN | interdiction). Après succès, l'état est **relu** (round-trip) pour confirmer `secret_set`/statut.

## [1.22.18] — 2026-12-11

Cycle **1.22**. **Retours de maquette, suite** (contrat lab.apcom **1.1.2**) : l'agent perçoit désormais les **dessins** du client sur la maquette et les **versions impliquées** par un retour, un **5ᵉ statut** `en_attente` arrive, le message « Dire bonjour à mon agent » (onglet WebDAV) **contextualise plus large** sans orienter le travail, et la fenêtre de **PIN se replie proprement** dans la miniature. Aucune évolution côté sécurité (reste sur Go 1.27.5).

### Ajouté

- **Annotations de retour (dessins client).** `RetourThread` porte `has_annotation` (bool) et `annotation` : un **tracé vectoriel** à main levée (`strokes` = traits `{c,p}` : une **couleur par trait** `c` + des points `p` `[x,y]` **normalisés [0,1]**, origine coin **haut-gauche** du document `w`×`h` px). Rattaché au **fil** (une annotation par retour, figée à la création), dans les réponses existantes de l'API (aucun nouvel appel). Ce n'est **pas** une image (les captures collées restent sur les messages, `image`). `Annotation.BBox()`/`Points()`/`Colors()` dérivent la **zone** pour un agent texte ; `situlab retours list|show` affiche une ligne *« ✎ tracé client : N traits, P points, couleur(s) …, zone ~ x…/ y… (doc w×h) »*.
- **Versions impliquées par un retour.** `RetourThread.versions[]` (`is_origin` = version de création, `is_current` = courante) et `version_ref`/`version_tag` par message : un retour naît sur une version mais se traite parfois sur d'autres. En écriture, `retours reply --version <ref>` (MCP : champ `version`, borné `[A-Za-z0-9._-]{1,64}`) enregistre la **version traitée** — elle alimente `versions[]` et laisse le client basculer entre versions. `retours list|show` liste les versions du fil et marque chaque message de sa version.
- **5ᵉ statut `en_attente`.** Statut **ouvert** (compté dans `ouverts`, pas dans les clos), posable par `retours status`/`reply`. Présent dans les compteurs (`counts.en_attente`), le CLI, les outils MCP, et la fenêtre (filtre, métrique, badge — tonalité violette).

### Modifié

- **Message « Dire bonjour à mon agent » — onglet WebDAV, plus large, moins directif.** Il **contextualise** (environnement SituLab, dépôt maquette, spoke, archi WebDAV : retours + versions) et invite à un **tour d'horizon** — retours **nouveaux** *et* **derniers traités**, **dernières versions** de maquette — puis **demande le job du jour** (traitement de retour **ou** dev logiciel lié, souvent le même spoke), sans orienter d'avance. Ton sec.

### Corrigé

- **Fenêtre de PIN repliée : plus de scroll vertical.** Depuis l'utilitaire résident, une demande de PIN peut survenir fenêtre **repliée** (popover miniature) : la modale d'autorisation débordait avec un scroll vertical. En mode mini, le popover **épouse désormais la hauteur** de la modale (aucun scroll) et revient à sa taille nominale à la fermeture ; en grand, la fenêtre centrée l'affiche telle quelle. Helper `fitMiniToModal` partagé avec le lanceur « Dire bonjour ».

## [1.22.17] — 2026-12-11

Cycle **1.22**. Version de **sécurité** : aucune évolution fonctionnelle par rapport à 1.22.16. La chaîne de compilation passe à **Go 1.27.5** pour corriger quatre vulnérabilités de la bibliothèque standard signalées après 1.22.16 et détectées par `govulncheck` (porte **BLOQUANTE** de la CI).

### Corrigé

- **Montée de la chaîne Go 1.27.4 → 1.27.5** (directive `go.mod` et `GO_VERSION` des workflows CI/release). Corrige **GO-2026-7038** (`encoding/json` — consommation mémoire au décodage), **GO-2026-7049** et **GO-2026-7051** (`net/http` — réutilisation de connexion proxy HTTP/2 et CPU IDNA), **GO-2026-7052** (`net/http/httputil` — CPU du ReverseProxy sur de nombreux *trailers*). `govulncheck ./...` repasse à **0 vulnérabilité appelée**.

## [1.22.16] — 2026-12-10

Cycle **1.22**. Grande montée en force **WebDAV** autour des **retours clients de maquette**. Sur lab.apcom, chaque client dépose ses retours — un fil de chat par **page** et par **version** d'une maquette, avec captures et statuts. SituLab ouvre dessus un **flux complet** : consultation et filtres par statut dans la fenêtre, **réponses** et **changements de statut** sous la politique PIN du dépôt, et une **pastille d'alerte sur le picto résident** qui compte les retours « nouveau » de tous les dépôts actifs — la **charge maquette en cours**. Le lanceur « Dire bonjour à mon agent » gagne un **troisième onglet WebDAV** qui chaîne *maquette → dépôt git → spoke référent*, et chaque dépôt git peut désormais **désigner son spoke référent**. CLI, MCP et carte logicielle suivent, pour que l'agent cerne tout le fonctionnement WebDAV.

### Ajouté

- **Retours clients de maquette (fenêtre).** Refonte de la surface WebDAV autour d'un **suivi des retours** par projet : sélecteur de maquette, barre de compteurs (ouverts / nouveau / en cours / résolu / abandonné), **filtres par statut**, liste des fils et détail d'un fil (messages, **captures** chargées à la demande, ancrage page + version). On **répond** (commentaire dev) et on **change le statut** (prise en charge, résolution, abandon) ; « Répondre et résoudre » enchaîne les deux. Chaque carte de dossier porte sa **pastille de retours**, et l'espace affiche une **bannière de charge** quand des retours « nouveau » attendent.
- **Pastille d'alerte sur le picto résident.** Le picto de la zone de notification porte une **pastille ambre** avec le nombre total de retours « nouveau » sur l'ensemble des dépôts WebDAV actifs (la charge maquette), repris dans l'info-bulle et sur la carte « Dépôt WebDAV » du mini tableau de bord. Rafraîchie au déverrouillage, après chaque écriture de retour et toutes les 5 minutes.
- **« Dire bonjour à mon agent » — trois onglets.** *Prompt global* (rien à sélectionner), *Lancer une ouverture* (KERNEL et spokes, avec **moteur de recherche**) et un nouvel onglet ***WebDAV*** qui liste les maquettes et compose un prompt **chaîné** : on travaille sur cette maquette, elle vient de tel dépôt git, dont le spoke référent est tel — ouvre-le d'abord, puis branche-toi sur les retours.
- **Spoke référent par dépôt git.** Dans le détail d'un dépôt (Dépôts git), on **désigne le spoke référent** du dépôt ; la vue **SPOKES** montre en retour les **dépôts reliés** à chaque spoke. C'est le maillon « dépôt git → spoke » de la chaîne de contexte des retours.
- **Retours en CLI et MCP.** `situlab retours scan | badge | list <slug> | show <id> | chain <slug> | status <id> <statut> | reply <id> "<texte>" [--resolve]` (lectures libres, écritures sous la politique PIN du dépôt). En MCP : `retours_scan`, `retours_list`, `retours_thread`, `retours_badge`, `retours_chain`, `retours_status`, `retours_reply`. La carte (`situlab map`) et `docs/AGENTS.md` expliquent le flux, la chaîne et la boucle retour → correction → réponse.

### Modifié

- **Écriture des retours = politique PIN du dépôt WebDAV.** Répondre à un retour et changer son statut réutilisent la politique PIN de la connexion (sans PIN autonome | PIN | interdiction), comme le dépôt et la publication de version. Aucune suppression distante côté agent.

## [1.22.15] — 2026-12-10

Cycle **1.22**. Correctif de mise à jour. L'installateur **ferme l'utilitaire résident en cours** avant de réécrire le binaire, puis le **relance** une fois l'installation terminée. Sans cela, le `.exe` verrouillé par le processus résident n'était pas remplacé et le picto continuait d'afficher la version précédente.

### Corrigé

- **Mise à jour propre de l'utilitaire résident.** L'installateur Windows ferme toute instance de SituLab en cours (fermeture douce puis forcée) avant d'écrire le nouveau binaire, ce qui évite le verrou de fichier qui laissait la version périmée en mémoire. Une fois l'installation faite, il relance l'utilitaire en tant qu'utilisateur (dés-élevé via le shell), pour que le picto reflète aussitôt la nouvelle version. En mode silencieux, la relance a lieu sans interaction.

## [1.22.14] — 2026-12-10

Cycle **1.22**. SituLab suit les **versions de maquette** d'un projet git-lié : chaque version publiée est déposée dans un sous-dossier caché du dépôt WebDAV (`.versions/<ref>/`) puis enregistrée auprès de lab.apcom, qui en gère l'affichage et la bascule. La vue git montre désormais les **chemins et URL** des dépôts, copiables. Et chaque dépôt WebDAV porte sa propre **politique PIN** : l'utilisateur décide ce qui exige un PIN.

### Ajouté

- **Versions de maquette (WebDAV, lab.apcom).** Pour une version publiée d'un projet git-lié, SituLab dépose l'arborescence du commit dans `<projet>/.versions/<ref>/` (le `<ref>` est le SHA court sur 12, ou le nom du tag normalisé) puis l'enregistre auprès de lab (`POST /api/espace/version`, idempotent sur le couple projet + réf). La réconciliation lit l'index des versions connues. Surface complète : fenêtre, CLI `situlab sftp version` et `situlab sftp versions`, agent IA (`sftp_publish_version`, `sftp_plan_version`, `sftp_versions`).
- **Politique PIN par dépôt WebDAV.** Comme pour git et cloud, chaque connexion WebDAV choisit, par action (publication, suppression), le niveau sans PIN, PIN requis ou interdiction. Le défaut reste le PIN partout (publier met des fichiers en ligne) ; l'utilisateur peut passer la publication en autonomie pour son agent. La politique est signée (intégrité) et se règle dans la fenêtre, via le lien PIN des connexions WebDAV.
- **Chemins et URL des dépôts dans la vue git.** Le panneau git affiche, par colonne, le chemin du clone local (onglet Local) et les URL du dépôt (page et clone, onglets Atelier et Vitrine), chacun avec un bouton copier.

### Modifié

- **Dépôt WebDAV : le PIN suit la politique.** Le dépôt de fichiers et la mise à jour depuis git n'exigent plus systématiquement le PIN : ils suivent la politique de la connexion (défaut inchangé : PIN requis).

## [1.22.13] — 2026-12-10

Cycle **1.22** : SituLab devient un **utilitaire résident** de la zone de notification (barre système Windows, barre de menus macOS, zone de notification Linux). Son picto reste à portée : grisé quand la session est verrouillée, allumé et scintillant quand elle est ouverte. Un clic ouvre un petit popover pour saisir le PIN, puis un **mini tableau de bord** ; de là on agrandit vers la fenêtre complète, ou on replie l'outil dans la zone de notification plutôt que dans la barre des tâches. Plus de raccourci à lancer : SituLab est présent en permanence.

### Ajouté

- **Picto résident, trois systèmes.** SituLab s'installe dans la zone de notification et pilote son picto selon l'état de session : grisé quand c'est verrouillé, allumé quand c'est ouvert, avec un léger scintillement pour signaler la session active. Clic gauche sur le picto pour ouvrir l'utilitaire, menu au clic droit (ouvrir la fenêtre, déverrouiller, quitter).
- **Popover de déverrouillage.** Le clic sur le picto grisé ouvre une petite fenêtre collée en bas à droite, au-dessus du picto, pour saisir le PIN. Le PIN ne quitte jamais la fenêtre locale. Une fois ouvert, on enchaîne sur le mini tableau de bord sans passer par la grande fenêtre.
- **Mini tableau de bord.** Les statuts de connexion Git, Cloud et WebDAV ; les raccourcis vers les dépôts ouverts (un clic agrandit directement sur le dépôt) ; des cartes Dépôt git, Dépôt WebDAV et Backup ; des pictos KERNEL, Spokes, CORPUS et Réglages ; un bouton Agent IA qui ouvre « Dire bonjour à mon agent » dans l'utilitaire même, sans agrandir. Un pied de page affiche la version courante et le statut « Actions à jour ».
- **Invitation quand des actions requises restent.** Si la mise en route n'est pas terminée, le mini tableau de bord invite à finir dans la fenêtre complète et ouvre la vue des actions d'un clic. Il n'exécute jamais ces actions lui-même.
- **Barre de titre maison.** La fenêtre passe sans cadre système : elle porte son logo, son titre, le contrôle verrouiller/déverrouiller, un bouton Agrandir (en mode mini) et une mise en tiroir qui replie l'outil dans la zone de notification au lieu de la barre des tâches.
- **Préférences de l'utilitaire.** Lancement à l'ouverture de session, démarrage replié en tiroir, scintillement du picto et désactivation complète du picto, avec l'enregistrement du démarrage automatique par système (registre Windows, LaunchAgent macOS, autostart XDG Linux).

### Modifié

- **Une seule fenêtre, deux formes.** La même fenêtre prend le visage « mini » (popover compact) ou « complète » (la fenêtre d'avant), et se replie en tiroir ; son placement est calé au pixel en bas à droite de la zone de travail, mise à l'échelle comprise.

## [1.22.12] — 2026-12-06

Cycle **1.22** : SituLab publie et gère des **dépôts de fichiers en ligne** (WebDAV sur HTTPS/443, VPN-friendly, aucun port à ouvrir), reliés ou non à un dépôt git, sur les trois accès — fenêtre, CLI `situlab sftp`, agent IA (MCP `sftp_*`). On y dépose des arborescences (une maquette HTML autonome, un dossier d'assets, ou l'arbre d'un dépôt git, dépôts privés compris) et on les tient à jour. La vue dédiée est **orientée métier** : une carte par dossier-projet lab.apcom, et la boucle **git ↔ dépôt en ligne** se parcourt dans les deux sens.

### Ajouté

- **Dépôt de fichiers en ligne (WebDAV, HTTPS/443).** On connecte un dépôt (URL WebDAV, identifiant, mot de passe chiffré par le PIN), on **parcourt** son arborescence, on y **dépose** des fichiers. Deux sources : un dossier local, ou **l'arbre d'un dépôt git** (branche, tag ou commit d'un clone local ou d'une URL ; seuls les fichiers suivis, jamais `.git`). Publier même derrière un VPN restrictif, sans ouvrir de port. Surface complète fenêtre + CLI + MCP.
- **Lien dossier ↔ dépôt git, par dossier, source de vérité lab.apcom.** SituLab lit le mapping « dossiers ↔ dépôts git » exposé par le serveur de dépôt (lab.apcom ≥ 0.3) et l'affiche **par dossier** : un accès « tout l'espace » voit, pour chacun de ses dossiers, le dépôt git lié et sa réf. Les dépôts privés d'une instance git connue restent publiables grâce à leur jeton (clone local transitoire, jamais remis au serveur de destination).
- **Boucle git ↔ dépôt en ligne, dans les deux sens.** Sur la page Dépôts git, un **badge « en ligne »** (cliquable) mène au bon dossier du dépôt en ligne ; depuis la vue dépôt, « Ouvrir le dépôt » ramène à la fiche projet git. La **carte agent** (`situlab map`, MCP) gagne un champ `webdav` par projet, et la CLI `situlab sftp links` donne l'index inverse « dépôt git → où il est publié ».
- **Vue « Dépôt WebDAV » orientée métier.** Fin de l'arbre de fichiers brut : **une carte par dossier-projet lab.apcom** (relié à git ou libre), groupée par accès, avec désignation, dépôt git lié, dernière publication et visibilité. Hiérarchie d'actions claire — la **carte et le titre** ouvrent le détail (Consulter), **Déposer** et **Sync git** sont des boutons, **Ouvrir le dépôt** et **Liaison git** des liens. La **page détail** d'un dossier montre son contenu dans l'explorateur unique du produit, avec dépôt, sync git et **suppression par élément**.
- **Suivi visuel d'une publication.** Un panneau montre chaque étape (préparation de la source, connexion, puis fichier par fichier : créés, écrasés, ignorés) et le bilan final : succès, ou **échec avec sa raison**. Fini le « ça tourne sans rien dire ».
- **Date de dernière publication par dossier** (« publié il y a 3 h », « jamais publié »), locale au poste et purement informative.
- **Gestion de l'existant + prévisualisation.** Avant toute écriture, un plan (`sftp plan` / `--dry-run`) annonce les fichiers créés, écrasés et ignorés avec leurs dates. Stratégie au choix : déposer si la source est plus récente (défaut), écraser systématiquement, ou ne jamais écraser. Un dépôt ne supprime jamais les fichiers distants absents de la source.

### Modifié

- **WebDAV, transport unique de dépôt.** Les connexions deviennent WebDAV-only (URL + identifiant + mot de passe) ; toute l'interface et les descriptions lues par l'agent parlent de « WebDAV » (HTTPS/443). Les identifiants techniques (outils MCP `sftp_*`, commande CLI, code) restent inchangés : aucune configuration d'agent déjà branchée n'est cassée. Les connexions SFTP héritées restent lisibles et se migrent en collant une URL WebDAV.

### Corrigé

- **Publication depuis git des gros arbres.** Une publication pouvait tourner dans le vide puis échouer (« exit status 1 ») sur les dépôts volumineux : le flux tar de `git archive` n'était pas drainé jusqu'au bout (EPIPE après ≈ 60 s) alors que l'archive extraite était complète. Le flux est désormais vidé jusqu'à EOF ; en cas d'échec, la vraie raison de git remonte au lieu d'un code opaque.
- **Mot de passe WebDAV collé avec une espace ou un retour final** (fréquent à la copie) ne déclenche plus un refus 401 : le secret est trimmé à la connexion et à l'édition.
- **Finitions Windows et affichage.** Plus de fenêtre console grise à la publication depuis git ; plus de port `:22` fictif affiché sur une connexion WebDAV.

### Sécurité

- **Déposer ou supprimer en ligne, c'est écrire → PIN de l'humain, toujours.** L'agent (CLI/MCP) prépare, l'humain débloque par son PIN dans la fenêtre ; le PIN ne transite jamais par le socket. L'hôte de destination et l'empreinte de sa clé entrent dans la signature d'intégrité de la politique (anti-redirection du secret, anti-MITM silencieux).
- **Suppression distante explicite.** Retrait d'un fichier ou d'un dossier en ligne : geste volontaire **sous PIN**, **WebDAV uniquement**, **racine protégée**, exposé **en fenêtre seulement** (ni CLI ni MCP : un agent ne supprime pas ce qui est déjà publié). À l'opposé du dépôt, qui reste strictement additif. Aucun jeton remis au client, clé de session zéroïsée après usage.
- **Socle de dépendances.** Toolchain Go 1.27.4 et `golang.org/x/crypto` relevés dans le cycle (soldes `GO-2026-6859`, `GO-2026-6354`, `GO-2026-6355`) : govulncheck repasse à « 0 vulnérabilité appelée ».

## [1.21.3] — 2026-11-12

Version de correction : lisibilité et découvrabilité de la liste des cibles dans « Dire bonjour à mon agent ».

### Ajouté

- **Lier un fichier de lancement directement depuis « Dire bonjour ».** Une cible sans fichier de
  lancement reste non sélectionnable, mais au lieu d'être simplement grisée elle indique pourquoi
  (« Aucun fichier de lancement ») et propose « en lier un » : un clic ouvre le sélecteur de fichier
  pour ce dépôt, et une fois lié la cible devient ouvrable, sans passer par KERNEL/SPOKES ▸ Modifier.

### Corrigé

- **Les dernières cibles ne sont plus masquées sous le pli dans « Dire bonjour ».** Quand on a beaucoup
  de KERNEL et de spokes, la grille des cibles à ouvrir était plafonnée et le dernier élément pouvait
  rester caché derrière une barre de défilement peu visible : un spoke bien présent semblait alors
  absent. La liste indique désormais son nombre total de cibles, un dégradé apparaît en bas tant qu'il
  reste des cibles plus bas, et la zone affiche davantage de lignes avant de devoir défiler.
- **Noms de dépôts entièrement lisibles dans « Dire bonjour ».** Les cibles sont présentées une par
  ligne sur toute la largeur, au lieu de deux colonnes étroites qui tronquaient les noms
  (« spoke-lab… », « KERNEL-… »).
- **La promotion n'est plus bloquée par un travail en cours sans rapport.** Promouvoir publie l'arbre
  d'une version taguée, indépendant de l'état du clone local ; la vérification « cette version est bien
  publiée sur l'atelier » reste en place. Un clone partagé qui porte des modifications non enregistrées
  (par exemple un chantier parallèle) n'empêche donc plus de promouvoir une version prête.

### Sécurité

- **Toolchain Go 1.27.3 → 1.27.4.** Solde `GO-2026-6859` (plantage d'un serveur HTTP/1 par une course sur
  l'en-tête `MaxBytesReader` dans `net/http`), signalé par la porte govulncheck de l'intégration continue.

## [1.21.2] — 2026-11-11

Version de correction : fiabilité du verrouillage automatique, lisibilité de la mise en route de l'agent
et de la mémoire situative.

### Corrigé

- **Le verrouillage automatique se déclenche à nouveau.** Les sondes d'arrière-plan de la fenêtre
  (récupération périodique des nouveautés en ligne, sonde « en ligne ») prolongeaient la session à chaque
  passage : avec un délai de verrouillage supérieur à leur intervalle (par exemple « après 10 minutes »),
  la session ne se verrouillait jamais tant que la fenêtre restait ouverte. Ces sondes automatiques ne
  repoussent plus l'échéance d'inactivité ; seul un vrai travail (humain ou agent) la prolonge. La session
  se verrouille donc bien après le délai réglé, y compris en restant sur une vue connectée.
- **Un spoke sans fichier d'ouverture n'est plus invisible dans « Dire bonjour ».** Les KERNEL et spokes
  rattachés s'affichent tous dans les cibles à ouvrir ; ceux sans fichier d'ouverture apparaissent grisés,
  avec l'indication qu'il reste à en définir un (KERNEL/SPOKES ▸ Modifier), au lieu de disparaître sans
  explication.

### Modifié

- **Mémoire situative : chemin racine des dossiers reliés.** Dans « CORPUS relié », chaque dossier affiche
  désormais, en petit sous son nom, son emplacement dans le cloud — pour situer d'où il vient sans avoir
  à l'ouvrir.

## [1.21.1] — 2026-11-05

Version de maintenance centrée sur la mise en route de l'agent IA et le suivi des versions.

### Ajouté

- **Raccourci « Dire bonjour à mon agent »** dans la barre de navigation, à côté d'Agent IA : un message
  de présentation est accessible sans ouvrir la page.
- **Choix du message au moment de dire bonjour** : un prompt global (l'agent lit la fiche, liste les
  KERNEL et spokes et propose quoi ouvrir), ou une ouverture ciblée qui lance directement un ou plusieurs
  KERNEL/spokes disposant d'un fichier de lancement. Le message est adapté au type d'agent (terminal ou MCP).
- **Vérification des versions** active : SituLab compare la version installée à la dernière Release
  publiée et signale si une mise à jour est disponible, depuis la pastille de version et depuis
  Réglages › À propos. Quand une mise à jour existe, elle peut être téléchargée et lancée depuis l'application.

### Modifié

- **Code de conduite** réécrit : une contribution est du travail livré (code ou module) ; un désaccord
  prend la forme d'une contre-proposition. Voir `CODE_OF_CONDUCT.md`.

## [1.21.0] — 2026-11-03

Première version publique de SituLab. Cette entrée présente le logiciel dans son état 1.21 : ses
fonctions, ses modules et ses principes de sécurité.

### Ce qu'est SituLab

L'utilitaire git et mémoire pour tous : une application de bureau multiplateforme qui rend lisible ce
que vous avez en ligne et en local, sans navigateur ni maîtrise fine de git, et qui tient votre mémoire
de travail en ordre, pour vous comme pour vos agents IA. Le principe : un agent prépare, l'humain
débloque par son PIN.

### Trois accès, un seul noyau

- Fenêtre graphique (humain) : application de bureau native.
- Ligne de commande `situlab` (agents en shell).
- Serveur MCP `situlab mcp` (agents sans terminal, comme Cursor ou Claude Desktop).

Un seul binaire : sans argument il ouvre la fenêtre, avec une commande il agit en mode agent. Parité
entre les trois accès, même point de consentement par PIN. Le classement et la désignation (projets,
KERNEL, spokes, tags, droits) restent réservés à la fenêtre.

### Les modules

- **Dépôts git** : appariement du clone local, de l'atelier et de la vitrine ; état « poste, atelier,
  production » en un coup d'œil ; classement par tags ; scan d'un dossier pour suivre vos dépôts en lot.
- **KERNEL** : le dépôt qui porte votre mémoire, désigné, lisible, synchronisé en deux gestes.
- **SPOKES** : les projections de mission rattachées à un KERNEL.
- **CORPUS** : vos clouds souverains (Nextcloud, kDrive), avec un accès IA borné dossier par dossier.
- **BACKUP** : vos sauvegardes des dépôts vers un cloud, sans PIN, à l'ouverture, à la fermeture ou à la
  demande.
- **Agent IA** : brancher un assistant (terminal ou MCP) sur une fiche de collaboration, sous votre PIN.

### Confort et exploitation

- **Rafraîchissement automatique de l'état** : après une opération git (en ligne de commande, par un
  agent ou dans la fenêtre), la vue se met à jour d'elle-même, sans attendre la récupération périodique ;
  une icône de rafraîchissement manuel complète le détail d'un projet.
- **Journal local des opérations** : une trace locale (qui reste sur le poste, n'est jamais envoyée et ne
  contient aucun secret) de ce que fait SituLab : surface, succès ou échec, erreur, durée. Consultable
  dans **Réglages → Journaux**, en ligne de commande (`situlab journal tail|level|clear`) et par un agent
  via l'outil MCP `journal_read` (lecture seule). Trois niveaux : désactivé, échecs seulement, tout.

### Git

Opérations locales en git natif (statut, branches, commits, merge, rebase, cherry-pick, stash,
worktrees). Tout échange réseau (clone, fetch, pull, push, synchronisation) passe par le démon, sous PIN
selon le rôle de la connexion. Promotion d'une version validée de l'atelier vers la production, toujours
sous PIN, jamais par un push direct.

### Fournisseurs

Forgejo, Gitea et GitHub. Pour Forgejo, la première connexion crée elle-même un jeton à partir de vos
identifiants, ou vous collez le jeton que vous avez créé ; pour GitHub, vous collez un jeton d'accès
personnel. Administration, statistiques et gestion de jetons sont propres à Forgejo.

### Sécurité (principes)

- Jetons chiffrés au repos : trousseau local, clé dérivée du PIN (Argon2id puis AES-256-GCM). Le PIN
  n'est stocké nulle part ; il est la clé.
- Le PIN ne transite jamais par le socket ni par l'agent : il se saisit dans une fenêtre sur le poste.
- Le jeton n'est jamais remis au client : c'est le démon qui appelle l'API.
- git durci : hooks, assistant d'identifiants, transports ext et file, invites neutralisés ; une URL en
  `http://` est refusée pour un hôte public.
- Droits cloud par chemin, fermés par défaut : l'agent ne voit que ce qui est autorisé.
- Mode lecture seule et verrou après écriture.
- Export de configuration chiffré (`.slbak`), sans aucun secret en clair.
- Signature « SituLab approved » : attestation d'origine des commits, vérifiable localement.

Modèle de sécurité complet et limites assumées : `SECURITY.md`.

### Qualité (pour les contributeurs)

Intégration continue sur une matrice de trois systèmes (Linux, Windows, macOS). Portes bloquantes :
format (`gofmt`), analyse statique (`go vet`), style (`golangci-lint`, jeu standard), tests avec
détecteur de courses (`go test -race`), vulnérabilités des dépendances (`govulncheck`), et style du
frontend (ESLint). Code organisé par domaine (fichiers courts). Décisions d'architecture tracées dans
`docs/DECISIONS/`. Flux de contribution et portes de qualité : `CONTRIBUTING.md`.
