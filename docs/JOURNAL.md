# Journal local des opérations

SituLab tient un **journal local** des opérations : quoi, quand, par quelle surface,
succès ou échec, erreur épurée et durée. Il répond à deux besoins :

- **Comprendre ce qu'un agent a fait** (gestes CLI/MCP), dans l'esprit « l'humain au-dessus de ses IA ».
- **Voir les échecs silencieux** des gestes faits au mieux (sauvegarde automatique, attestation…) qui,
  sinon, ne disent rien.

## Principes

- **Local, jamais envoyé.** Le journal vit dans un fichier sur le poste. Ce n'est **pas** de la
  télémétrie : rien ne quitte la machine.
- **Sans secret.** Le PIN et les jetons n'atteignent pas cette couche ; un filet de sécurité masque en
  plus toute URL contenant un identifiant (`https://***@…`).
- **Au mieux.** Écrire au journal n'échoue jamais une opération et ne bloque jamais.

## Emplacement et rotation

- Dossier : `%APPDATA%\SituLab\journal\` (Windows) — `journal.log` + archives `journal.1.log`…
- Format : **JSONL** (une entrée JSON par ligne).
- Rotation automatique (~1 Mio par fichier, 3 archives conservées) : le journal ne grossit pas sans fin.

Chaque entrée : `t` (horodatage), `actor` (`fenetre` | `cli` | `mcp` | `auto` | `navigateur`), `op`, `target` (dépôt/chemin),
`ok`, `err` (épurée), `ms` (durée), `intent` (le « pourquoi » libre d'un agent, s'il l'a fourni),
`status` (`partial` : faite mais incomplète ; `missed` : prévue, non réalisée), `detail` (compte rendu,
une ligne par élément traité).

## Niveaux

| Niveau | Ce qui est retenu |
|---|---|
| `off` | rien |
| `errors` | **défaut** — seulement les échecs (faible bruit) |
| `all` | toutes les opérations (pour diagnostiquer) |

Les **purges de données d'agents IA** (`agent.purge`) sont retenues dès le niveau `errors`, réussies ou
non : une suppression définitive doit pouvoir être relue. Chaque entrée donne le déclencheur (manuelle,
automatique, rattrapée), les fichiers supprimés et le volume libéré par agent, et ce qui a été épargné.
Seuls les passages « toutes les 30 min » qui n'ont rien trouvé à effacer ne laissent pas de ligne.

Les échanges avec le **navigateur** (1.26) sont retenus dès le niveau `errors` eux aussi : `nav.page` (demande
d'un agent), `nav.share` (page envoyée par l'utilisateur, ou lue par un agent), `nav.pair`, `nav.revoke` et
`nav.policy`. La cible est l'hôte et le chemin, sans paramètres ; le détail dit ce qui a été transmis et le
nombre d'éléments masqués. Le contenu des pages n'y figure jamais.

Les **mises à jour de la fiche AGENTS.md** (`agents.doc`, 1.26) aussi : une ligne quand la fiche change, avec ce qui
a changé, ou quand l'écriture échoue. Les vérifications sans changement ne laissent pas de ligne.

## Consulter / régler

Trois surfaces, même journal :

- **Fenêtre** : Réglages → **Journaux** (niveau, liste des dernières entrées, effacement).
- **CLI** :
  - `situlab journal tail [--limit N] [--errors]` — dernières entrées (récentes d'abord) ;
  - `situlab journal level [off|errors|all]` — afficher ou changer le niveau ;
  - `situlab journal clear` — effacer.
- **MCP** : outil `journal_read` (lecture seule ; `limit`, `errors_only`). Un agent **voit** le journal,
  il ne le purge pas.

Le changement de niveau et l'effacement passent par le démon résident, pour que l'enregistrement en
cours reflète aussitôt le réglage.
