# Journal des modifications — SituLab

Format : [Keep a Changelog](https://keepachangelog.com/fr/). Versions : [SemVer](https://semver.org/lang/fr/).

## [1.22.11] — 2026-12-05

Republication **propre** de 1.22.10 (boucle git ↔ WebDAV + carte agent). La promotion vitrine de
1.22.10 restait bloquée sur l'étape **Format (gofmt)** de la CI : trois fichiers n'étaient pas
formatés (alignement des commentaires de champs dans `internal/core/sftp.go`, `sftp_mapping.go`,
`projectboard.go`). 1.22.11 intègre ce correctif de formatage ; aucune modification fonctionnelle par
rapport à 1.22.10. Tout le dépôt passe `gofmt` et `go vet`, suite de tests verte.

## [1.22.10] — 2026-12-05

Version de **production**. La boucle d'interaction **git ↔ WebDAV** se referme dans les deux sens,
dans l'interface comme pour les agents IA, avec parité CLI ↔ fenêtre.

### Ajouté

- **Badge « en ligne » sur la page Dépôts git.** Un projet dont l'atelier est publié vers un dépôt
  WebDAV (ex. lab.apcom) l'affiche sur sa carte : vert « en ligne » s'il a déjà été publié, « relié »
  sinon. Le badge est cliquable et **ouvre le dépôt WebDAV au bon dossier** (surligné + centré).
- **Ouverture croisée depuis la cartographie WebDAV.** Chaque carte de la *Cartographie des dépôts*
  porte un bouton **« Ouvrir le dépôt »** qui ouvre le **dépôt git correspondant dans SituLab** (fiche
  projet). La boucle se parcourt donc dans les deux sens.
- **Carte agent enrichie (`situlab map`, MCP `situlab_map`).** Nouveau champ `webdav` par projet : où
  son atelier est publié en ligne (connexion, dossier, dernière publication). Au « dire bonjour »,
  l'agent cerne désormais kernel, spokes, CORPUS **et** WebDAV, et tous les mappings de projet.
- **CLI : `situlab sftp links`** — index inverse « dépôt git → dépôt WebDAV où il est publié »,
  agrégé sur toutes les connexions (texte + `--output json`). Nouvel endpoint cœur `SFTPGitLinks`
  (op démon `sftp.links`), exposé fenêtre, CLI et MCP.

### Corrigé

- **CLI `sftp list` : plus de `:22` fictif sur une connexion WebDAV.** La liste affichait un port SSH
  et une racine qui n'ont aucun sens en HTTPS/443. Elle montre maintenant `identifiant@URL [WebDAV]`,
  alignée sur la fenêtre (déjà corrigée en 1.22.6).

### Carte agent

- `docs/AGENTS.md` : WebDAV ajouté aux univers (publication en ligne, PIN requis, mapping), nouvelles
  entrées de la table « où est quoi » (`map` champ `webdav`, `sftp links`, `sftp mapping`), version
  portée à 1.22.10.

## [1.22.9] — 2026-12-05

Deux apports sur la **publication depuis git** : un correctif de blocage et une visibilité complète.

### Corrigé

- **Plus de « publication depuis git » qui tourne dans le vide puis échoue « exit status 1 ».**
  `git archive` complète son flux tar par du padding de bloc APRÈS le marqueur de fin ; `tar.Reader`
  s'arrêtait à ce marqueur sans vider le reste. Dès que l'arbre dépassait le tampon d'un pipe de l'OS
  (cas des dépôts volumineux, ex. la maquette lab.mybmapp avec son gros `instance-bm.html`), git
  restait bloqué sur l'écriture résiduelle jusqu'au délai interne (≈60 s), se prenait un EPIPE, puis
  sortait en erreur alors que l'archive extraite était pourtant COMPLÈTE. `internal/gitx/export.go`
  draine désormais le flux jusqu'à EOF avant d'attendre la fin de git. Test de non-régression ajouté
  (`TestExportRefLargeFile` : un fichier de 2 Mio s'exporte en < 1 s au lieu de bloquer puis échouer).
- **Échec d'export enfin PARLANT.** En cas d'erreur, `git archive` ne renvoyait qu'un opaque
  « exit status 1 ». La stderr de git est maintenant capturée et sa dernière ligne remonte la vraie
  raison (ex. « fatal: not a valid object name »).

### Ajouté

- **Suivi visuel d'une publication (comme l'arrêt et les sauvegardes).** Un panneau montre CHAQUE
  étape d'un dépôt WebDAV/SFTP — préparation de la source (clonage puis extraction de l'arbre git),
  connexion, puis fichier par fichier (créés / écrasés / ignorés) — et le bilan final : succès, ou
  **échec AVEC SA RAISON**. Nouveau flux d'événements cœur→UI « sftp:progress »
  (`SFTPProgress`, `SetSFTPProgress`), câblé dans la fenêtre. Fini le « ça tourne sans rien dire ».

## [1.22.8] — 2026-12-05

Correction d'un bug de **connexion d'un dépôt WebDAV de publication** : coller un mot de passe
(app-password lab.apcom) avec une espace ou un retour-ligne final — fréquent à la copie — provoquait
un échec « identifiant ou mot de passe refusé par le cloud », alors que les identifiants étaient bons.

### Corrigé

- **Mot de passe WebDAV trimmé à la connexion et à l'édition d'un dépôt de publication.**
  `internal/core/sftp.go` applique `strings.TrimSpace` au secret dans les branches WebDAV (création
  et mise à jour), comme le faisait déjà le backup cloud (`internal/core/cloud.go`). Un app-password
  WebDAV n'a jamais d'espace signifiante aux extrémités ; l'espace/retour parasite d'un collage ne
  déclenche plus un 401. Les mots de passe **SFTP** restent intacts (non trimmés, par prudence).

## [1.22.7] — 2026-12-05

Correction d'un bug Windows : lors d'une **publication depuis git**, une fenêtre console grise
(`git.exe`) apparaissait brièvement. L'export de l'arbre d'un ref (`git archive`, via `ExportRef`)
était le seul appel git à ne pas masquer sa console, contrairement à tous les autres.

### Corrigé

- **Plus de fenêtre console à la publication depuis git.** `internal/gitx/export.go` applique
  désormais la même garde `hideProcess` (`CREATE_NO_WINDOW`) que le reste de `gitx` : le sous-processus
  `git archive` n'alloue plus de console sur Windows. Aucun changement de comportement ailleurs.

## [1.22.6] — 2026-12-05

Cohérence de vocabulaire : puisque le transport de dépôt est désormais **WebDAV** (HTTPS/443), toute
l'interface — et les descriptions lues par l'**agent IA** — parlent de **« WebDAV »** et non plus de
« SFTP ». Patch cosmétique : les identifiants techniques (outils MCP `sftp_*`, commande CLI, code Go)
restent inchangés, donc **aucune configuration d'agent déjà branchée n'est cassée**.

### Modifié

- **« Dépôt WebDAV » partout dans la fenêtre.** Libellé de menu, titre et sous-titre du panneau,
  section et bouton des Réglages, pastille de santé (« WebDAV ✓ / ⏳ »), états vides et info-bulles :
  « SFTP » et « jamais de FTP en clair » laissent place au vocabulaire WebDAV (HTTPS/443, VPN-friendly).
- **Descriptions d'outils MCP.** Les outils que lit l'agent (`sftp_connections`, `sftp_mapping`,
  `sftp_ls`, `sftp_plan`, `sftp_deposit`) décrivent désormais des **dépôts WebDAV** (leurs **noms**
  restent préfixés `sftp_` pour la compatibilité). Le mapping et le circuit publier-depuis-git sont
  inchangés sur le fond.

### Corrigé

- **Affichage `:22` sur le bandeau du Dépôt.** Une connexion WebDAV s'affichait avec un port SFTP
  fictif (`identifiant@https://…/dav/:22`). Le bandeau principal adopte la présentation WebDAV déjà en
  place dans les Réglages (URL + identifiant, sans port).

## [1.22.5] — 2026-12-05

SituLab assume le **WebDAV comme unique transport de dépôt** (HTTPS/443, VPN-friendly, aucun port à
ouvrir) : la gestion des connexions devient WebDAV-only, et la cartographie des dépôts gagne une
présentation **futuriste** qui distingue les dossiers reliés à un dépôt git de ceux encore libres, et
affiche la **date de dernière publication git** de chaque dossier.

### Modifié

- **Connexions WebDAV-only.** Le formulaire « Connecter un dépôt » ne demande plus qu'une **URL
  WebDAV**, un **identifiant** et un **mot de passe** (le secret reste chiffré par le PIN). Les champs
  propres au SFTP (hôte/port, dossier racine, méthode d'authentification, clé privée SSH) disparaissent
  de l'interface. Les connexions SFTP héritées restent lisibles et se migrent en collant une URL WebDAV.
- **Cartographie des dépôts (présentation futuriste).** Le panneau « Dépôts git liés » devient une
  **grille de cartes** : en haut, les dossiers **reliés** à un dépôt git (projet + source git + instance
  connue + bouton « Publier depuis git ») ; en dessous, les dossiers **libres** (sans dépôt lié, à
  relier sur lab.apcom), listés sobrement.

### Ajouté

- **Date de dernière publication git, par dossier.** Après chaque publication git réussie vers un
  dossier, SituLab mémorise la date (localement, sur ce poste) et l'affiche sur la carte du dossier
  (« publié il y a 3 h », « jamais publié »). Purement informatif, jamais un secret.

## [1.22.4] — 2026-12-05

Le lien « dossier de dépôt ↔ dépôt git » passe à la bonne altitude. La **source de vérité** devient le
**serveur de dépôt** (lab.apcom ≥ 0.3), **par projet** : SituLab lit ce mapping via l'accès de dépôt et
l'affiche **par dossier**. Un accès « tout l'espace » voit ainsi, pour chacun de ses dossiers, le dépôt
git lié — ce qu'un lien unique au niveau de la connexion (1.22.2) ne pouvait pas décrire.

### Ajouté

- **Mapping « dossiers ↔ dépôts git ».** Pour une connexion de dépôt, SituLab liste les dossiers que
  l'accès autorise et, pour chacun, le dépôt git lié (URL + réf). Lu depuis `GET /api/espace/mapping`
  du serveur (auth HTTP Basic = les identifiants de l'accès ; la **portée** de l'accès — tout l'espace
  ou un projet — borne exactement ce qui est renvoyé). Surface complète : **fenêtre** (panneau « Dépôts
  git liés » dans la vue Dépôt SFTP), **CLI** `situlab sftp mapping`, **MCP** `sftp_mapping`.
- **Croisement avec les instances git.** Chaque dépôt git du mapping est croisé avec les instances git
  connues de SituLab : s'il appartient à l'une d'elles, il reste clonable **même privé** via son jeton
  (champ `known_instance`). Le mapping « cerne l'environnement de travail » pour l'humain **et** l'agent.
- **Mise à jour git PAR DOSSIER.** Chaque dossier lié affiche son dépôt git et un bouton « Mettre à jour
  (git) » (prévisualisation puis dépôt sous PIN) qui publie la branche vers **ce** dossier — réutilise le
  moteur de dépôt existant (source = git).

### Changé

- **Le lien git n'est plus porté par la connexion.** Les champs « dépôt git lié » du formulaire de
  connexion (1.22.2) sont retirés : le lien se pose désormais sur le **projet**, dans l'interface
  lab.apcom, et SituLab l'expose par dossier. Un serveur de dépôt générique sans endpoint de mapping
  reste pleinement utilisable (dépôt de fichiers ou `sftp deposit --from-git <url>`).

## [1.22.3] — 2026-12-04

Correctif d'intégration continue : **aucun changement fonctionnel de l'application** (code, interface et
CLI identiques à la 1.22.2). Durcit la chaîne de publication macOS pour qu'un aléa des runners ne bloque
plus une release saine.

### Corrigé

- **Empaquetage macOS (.dmg) résilient.** `hdiutil create` tombait par intermittence sur « Resource busy »
  sur les runners macOS de la forge (le `.app` fraîchement écrit est encore indexé par Spotlight/mds, ou le
  volume n'est pas détaché), faisant échouer le job `build-installers / macos` d'une release par ailleurs
  verte. L'étape force désormais un `sync` puis réessaie l'image disque jusqu'à cinq fois avec une pause :
  un flake d'infrastructure ne fait plus rougir la publication.

## [1.22.2] — 2026-12-04

Version mineure : **publication de fichiers par SFTP**, avec **dépôt WebDAV sur HTTPS** (publier même
derrière un VPN restrictif) et **lien vers un dépôt git** (mise à jour de la publication en un clic,
dépôts privés compris). SituLab se branche à des serveurs SFTP/WebDAV pour y déposer des arborescences
de fichiers (une maquette HTML autonome, un dossier avec assets, ou l'arbre d'un dépôt git) et les rendre
disponibles en ligne, sans exiger qu'un dépôt git existe. (Les 1.22.0 et 1.22.1 n'ont pas été diffusées :
soldées par les portes de qualité de la CI avant publication.)

### Ajouté

- **Dépôts SFTP.** Nouvelle entrée de menu « Dépôt SFTP » (entre « Dépôts git » et « Réglages ») et même
  surface sur les trois accès (fenêtre, CLI `situlab sftp`, MCP `sftp_*`). On connecte un serveur, on
  **parcourt** son arborescence (taille et date de chaque fichier côté serveur), et on **dépose** des
  fichiers. SFTP seul : jamais de FTP en clair (souveraineté). La clé d'hôte est vérifiée (empreinte
  mémorisée à la première connexion, refus si elle change ensuite). Le secret (mot de passe ou clé privée
  SSH) est chiffré au trousseau par le PIN, comme un jeton git.
- **Deux sources de dépôt.** Des **fichiers physiques** (un dossier local), ou **depuis un dépôt git** :
  l'arbre d'un ref (branche, tag, commit) d'un dépôt local déjà cloné, ou d'une URL publique. Seuls les
  fichiers suivis sont déposés (jamais `.git`, jamais un fichier ignoré).
- **Gestion de l'existant + prévisualisation.** À chaque dépôt, choix de la stratégie si le fichier
  distant existe déjà : déposer si la source est plus récente (défaut), écraser systématiquement, ou ne
  jamais écraser. Une prévisualisation (plan, `sftp plan` / `--dry-run`) annonce les fichiers créés,
  écrasés et ignorés **avec les dates** avant toute écriture. Un dépôt ne supprime jamais les fichiers
  distants absents de la source.
- **Dépôt lié à un dépôt git + mise à jour en 1 clic.** Une connexion peut pointer un dépôt git (URL +
  réf, « main » par défaut) : bouton **« Mettre à jour (git) »** (vue Dépôt SFTP et Réglages ▸ Connexions
  SFTP) et `situlab sftp deposit --from-link`, qui publient l'arbre de la branche après prévisualisation
  et PIN. Un dépôt **privé** hébergé sur une instance connue de SituLab est publiable grâce à **son**
  jeton — le jeton ne sert qu'au clone local transitoire, jamais exposé au serveur de destination
  (`--from-git <url>` accepte désormais aussi une URL privée d'une instance connue).
- **WebDAV sur HTTPS.** Un type de connexion « WebDAV » (en plus de SFTP) pour publier à travers les
  VPN/pare-feu restrictifs (ex. ProtonVPN) via le port 443, sans ouvrir de port SFTP.
- **Module « Dépôt SFTP ».** Le menu SFTP s'active/se désactive dans Réglages ▸ Modules (activé par
  défaut), au même titre que CORPUS, SPOKES ou BACKUP.

### Sécurité

- **Le dépôt est une écriture → PIN de l'humain, toujours.** Publier des fichiers en ligne est un geste
  sensible : l'agent (CLI/MCP) prépare un dépôt, l'humain le débloque par son PIN dans la fenêtre. Le PIN
  ne transite jamais par le socket. L'empreinte de la clé d'hôte et l'hôte de destination entrent dans la
  signature d'intégrité de la politique (anti-redirection du secret, anti-MITM silencieux).

### Chantier interne

- **Toolchain Go 1.27.4** reportée dans le cycle 1.22 (solde `GO-2026-6859`, porte govulncheck) :
  `go.mod`, `ci.yml` et `release.yml` alignés.
- **Dépendances.** `golang.org/x/crypto` relevé en v0.56.0 (solde `GO-2026-6354` et `GO-2026-6355` :
  DoS sur `golang.org/x/crypto/ssh`, appelé par le client SFTP) ; govulncheck repasse à « 0 vulnérabilité
  appelée ».
- Correction d'une fuite de dossier temporaire au clone d'une source git (variable locale masquée qui
  empêchait le nettoyage).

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
