// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

package config

import (
	"path"
	"strings"
)

// --- Dépôts SFTP (v1.22) --------------------------------------------------------------------
// SituLab se branche à des serveurs SFTP (SSH File Transfer) pour DÉPOSER des arborescences de
// fichiers — typiquement des maquettes HTML autonomes (ou les fichiers d'un spoke) — et les rendre
// disponibles en ligne. À la différence des clouds CORPUS (contenu dense lu à la demande), un dépôt
// SFTP est une CIBLE DE PUBLICATION : on y envoie des fichiers.
//
// Doctrine : SFTP SEUL (jamais de FTP en clair — identifiants et données passeraient en clair, contre
// la souveraineté). La clé d'hôte est VÉRIFIÉE (empreinte SHA256 mémorisée à la première connexion,
// « trust on first use » — équivalent known_hosts) : une clé d'hôte qui change coupe la connexion
// (anti-MITM). Aucun secret ici : le mot de passe (ou la clé privée + sa phrase) est chiffré au
// trousseau sous l'id « sftp/<Name> », comme un jeton git. Le dépôt (écriture) passe TOUJOURS par le
// PIN de l'humain (publication en ligne = geste sensible), jamais contournable par l'agent.

// Méthodes d'authentification SFTP reconnues.
const (
	SFTPAuthPassword = "password" // mot de passe du compte SSH (défaut)
	SFTPAuthKey      = "key"      // clé privée SSH (PEM), éventuellement protégée par une phrase
)

// SFTPDefaultPort est le port SSH par défaut.
const SFTPDefaultPort = 22

// SFTPConn décrit une connexion à un serveur SFTP. Aucun secret : le mot de passe ou la clé privée
// vit, chiffré, au trousseau (id « sftp/<Name> »).
type SFTPConn struct {
	Name    string `json:"name"`
	Host    string `json:"host"`           // SFTP : hôte ; WebDAV : URL de base (https://…/dav/)
	Port    int    `json:"port,omitempty"` // SFTP : défaut 22 (ignoré en WebDAV)
	User    string `json:"user"`
	Auth    string `json:"auth,omitempty"`     // "password" (défaut) | "key" (SFTP seul)
	RootDir string `json:"root_dir,omitempty"` // dossier racine distant (préfixe) ; défaut "/" (WebDAV : relatif à l'URL)
	HostKey string `json:"host_key,omitempty"` // SFTP : empreinte SHA256 TOFU (vide en WebDAV)
	Proto   string `json:"proto,omitempty"`    // "" | "sftp" (défaut) | "webdav"
	GitURL  string `json:"git_url,omitempty"`  // dépôt git LIÉ : mise à jour en 1 clic depuis sa branche (privé OK via les jetons d'instance SituLab)
	GitRef  string `json:"git_ref,omitempty"`  // réf du dépôt lié (branche/tag/commit) ; défaut « main »
	// GitSync : date (RFC3339) de la DERNIÈRE publication git réussie, PAR DOSSIER (clé = dossier
	// relatif du projet, ex. « resor »). Alimenté après chaque « Mettre à jour (git) » ; affiché
	// dans le mapping. Purement informatif (jamais un secret).
	GitSync   map[string]string `json:"git_sync,omitempty"`
	Default   bool              `json:"default,omitempty"`
	PINPolicy *SFTPPINPolicy    `json:"pin_policy,omitempty"` // PIN par action (dépôt / suppression) ; nil = défauts
}

// SFTPAction : classe d'action WebDAV soumise à la politique PIN par connexion (1.22.14).
type SFTPAction string

const (
	SFTPRead   SFTPAction = "read"   // lecture/inspection (GET fichier, manifeste, mapping, versions, scan retours)
	SFTPWrite  SFTPAction = "write"  // dépôt/upload (y compris publication d'une version de maquette, PUT fichier)
	SFTPMove   SFTPAction = "move"   // réorganisation : déplacer/renommer (POST deplacer), fichier ou dossier
	SFTPDelete SFTPAction = "delete" // suppression distante (geste destructif)
)

// SFTPOpLevel : niveau tri-état d'une action WebDAV pour l'agent. "" = hérite du défaut. Même langage
// que la politique cloud : sans PIN | PIN | interdiction (fail-closed : l'agent est refusé avant toute
// fenêtre PIN). L'humain en fenêtre reste l'autorité.
type SFTPOpLevel string

const (
	SFTPLevelInherit SFTPOpLevel = ""
	SFTPLevelNone    SFTPOpLevel = "none"   // sans PIN (autonome)
	SFTPLevelPIN     SFTPOpLevel = "pin"    // PIN requis
	SFTPLevelForbid  SFTPOpLevel = "forbid" // interdit à l'agent
)

// SFTPPINPolicy : politique PIN d'une connexion WebDAV, par CLASSE d'action (lecture / publication /
// réorganisation / suppression). Réglée en fenêtre, comme les politiques git et cloud. Un niveau vide
// hérite du défaut (voir defaultSFTPLevel). Les champs lecture et réorganisation sont arrivés en 1.24.3
// avec la surface fichier du companion lab (GET fichier/manifeste, POST deplacer).
type SFTPPINPolicy struct {
	ReadLevel   SFTPOpLevel `json:"read_level,omitempty"`
	WriteLevel  SFTPOpLevel `json:"write_level,omitempty"`
	MoveLevel   SFTPOpLevel `json:"move_level,omitempty"`
	DeleteLevel SFTPOpLevel `json:"delete_level,omitempty"`
}

// defaultSFTPLevel : niveau par défaut d'une classe d'action quand rien n'est choisi. La LECTURE est
// « sans PIN » par défaut (c'est tout l'intérêt économique du manifeste : vérifier la dérive en autonomie,
// sans état). Tout le reste met des fichiers EN LIGNE ou les réorganise/supprime (gestes visibles) → PIN
// par défaut, aucun relâchement silencieux. L'utilisateur peut durcir ou assouplir chaque classe en fenêtre.
func defaultSFTPLevel(a SFTPAction) SFTPOpLevel {
	if a == SFTPRead {
		return SFTPLevelNone
	}
	return SFTPLevelPIN
}

// LevelFor renvoie le niveau effectif d'une classe d'action pour cette connexion (politique explicite,
// sinon défaut).
func (c SFTPConn) LevelFor(a SFTPAction) SFTPOpLevel {
	if c.PINPolicy != nil {
		var lv SFTPOpLevel
		switch a {
		case SFTPRead:
			lv = c.PINPolicy.ReadLevel
		case SFTPWrite:
			lv = c.PINPolicy.WriteLevel
		case SFTPMove:
			lv = c.PINPolicy.MoveLevel
		case SFTPDelete:
			lv = c.PINPolicy.DeleteLevel
		}
		if lv != SFTPLevelInherit {
			return lv
		}
	}
	return defaultSFTPLevel(a)
}

// RequiresPINSFTP : l'action exige-t-elle le PIN pour cette connexion ?
func (c SFTPConn) RequiresPINSFTP(a SFTPAction) bool { return c.LevelFor(a) == SFTPLevelPIN }

// ForbidsSFTP : l'action est-elle interdite à l'agent pour cette connexion ?
func (c SFTPConn) ForbidsSFTP(a SFTPAction) bool { return c.LevelFor(a) == SFTPLevelForbid }

// IsWebDAV : connexion de dépôt via WebDAV/HTTPS (alternative au SFTP qui passe les VPN
// restrictifs). Reconnue par le champ Proto ou par une URL http(s) dans Host.
func (c SFTPConn) IsWebDAV() bool {
	return c.Proto == "webdav" ||
		strings.HasPrefix(strings.ToLower(c.Host), "http://") ||
		strings.HasPrefix(strings.ToLower(c.Host), "https://")
}

// EffectivePort renvoie le port effectif (22 par défaut).
func (c SFTPConn) EffectivePort() int {
	if c.Port <= 0 || c.Port > 65535 {
		return SFTPDefaultPort
	}
	return c.Port
}

// AuthMethod renvoie la méthode d'auth effective (password par défaut).
func (c SFTPConn) AuthMethod() string {
	if c.Auth == SFTPAuthKey {
		return SFTPAuthKey
	}
	return SFTPAuthPassword
}

// EffectiveRoot renvoie le dossier racine normalisé (POSIX, slash initial, « / » par défaut).
func (c SFTPConn) EffectiveRoot() string {
	r := strings.TrimSpace(c.RootDir)
	if r == "" {
		return "/"
	}
	return SFTPCleanPath(r)
}

// EffectiveGitRef renvoie la réf du dépôt git lié (branche/tag/commit), « main » par défaut.
func (c SFTPConn) EffectiveGitRef() string {
	r := strings.TrimSpace(c.GitRef)
	if r == "" {
		return "main"
	}
	return r
}

// HasGitLink dit si un dépôt git est lié à cette connexion (mise à jour en 1 clic possible).
func (c SFTPConn) HasGitLink() bool {
	return strings.TrimSpace(c.GitURL) != ""
}

// ResolveRemote compose un chemin distant ABSOLU à partir du dossier racine de la connexion et d'un
// chemin fourni par l'appelant. Un chemin ABSOLU est pris tel quel (ancré à la racine du serveur :
// c'est l'humain qui le choisit explicitement). Un chemin RELATIF est EMPRISONNÉ sous RootDir : tout
// « .. » qui tenterait de remonter au-dessus de la racine est neutralisé avant la jonction — un agent
// ne peut pas déposer hors du dossier racine en glissant des « ../ ».
func (c SFTPConn) ResolveRemote(p string) string {
	p = strings.ReplaceAll(strings.TrimSpace(p), "\\", "/")
	if strings.HasPrefix(p, "/") {
		return SFTPCleanPath(p)
	}
	jailed := path.Clean("/" + p) // "/../../x" → "/x" : neutralise la remontée
	return SFTPCleanPath(path.Join(c.EffectiveRoot(), jailed))
}

// SFTPCleanPath normalise un chemin distant : POSIX, slash initial, sans slash final, « .. » résolu.
func SFTPCleanPath(p string) string {
	p = strings.ReplaceAll(strings.TrimSpace(p), "\\", "/")
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	p = path.Clean(p)
	if p != "/" {
		p = strings.TrimRight(p, "/")
	}
	return p
}

// FindSFTP renvoie la connexion SFTP par nom (insensible à la casse), ou nil.
func (c *Config) FindSFTP(name string) *SFTPConn {
	for i := range c.SFTPConns {
		if eqName(c.SFTPConns[i].Name, name) {
			return &c.SFTPConns[i]
		}
	}
	return nil
}

// DefaultSFTP renvoie la connexion SFTP par défaut (ou la première, ou nil).
func (c *Config) DefaultSFTP() *SFTPConn {
	for i := range c.SFTPConns {
		if c.SFTPConns[i].Default {
			return &c.SFTPConns[i]
		}
	}
	if len(c.SFTPConns) > 0 {
		return &c.SFTPConns[0]
	}
	return nil
}

// ResolveSFTP sélectionne une connexion SFTP par nom ; nom vide => connexion par défaut.
func (c *Config) ResolveSFTP(name string) *SFTPConn {
	if name == "" {
		return c.DefaultSFTP()
	}
	return c.FindSFTP(name)
}

// SetDefaultSFTP marque une connexion SFTP comme défaut (et démarque les autres).
func (c *Config) SetDefaultSFTP(name string) bool {
	found := false
	for i := range c.SFTPConns {
		if eqName(c.SFTPConns[i].Name, name) {
			c.SFTPConns[i].Default = true
			found = true
		} else {
			c.SFTPConns[i].Default = false
		}
	}
	return found
}

// SetSFTPGitLink attache (gitURL non vide) ou détache (gitURL vide) un dépôt git à une connexion SFTP,
// pour la mise à jour en un clic. N'affecte pas la politique de sécurité (ni secret, ni hôte de
// destination). Renvoie false si la connexion n'existe pas.
func (c *Config) SetSFTPGitLink(name, gitURL, gitRef string) bool {
	sc := c.FindSFTP(name)
	if sc == nil {
		return false
	}
	sc.GitURL = strings.TrimSpace(gitURL)
	sc.GitRef = strings.TrimSpace(gitRef)
	return true
}

// normalizeSFTPLevel valide un niveau de politique ; une valeur inconnue retombe sur « hérite ».
func normalizeSFTPLevel(lv SFTPOpLevel) SFTPOpLevel {
	switch lv {
	case SFTPLevelNone, SFTPLevelPIN, SFTPLevelForbid:
		return lv
	default:
		return SFTPLevelInherit
	}
}

// SetSFTPPINPolicy règle la politique PIN d'une connexion WebDAV par classe (lecture / publication /
// réorganisation / suppression). Un niveau vide (ou « inherit ») rétablit le défaut pour cette classe. Si
// les quatre retombent sur le défaut, la politique est effacée (nil). Renvoie false si la connexion
// n'existe pas. Ne touche ni secret ni hôte.
func (c *Config) SetSFTPPINPolicy(name string, read, write, move, del SFTPOpLevel) bool {
	sc := c.FindSFTP(name)
	if sc == nil {
		return false
	}
	read, write, move, del = normalizeSFTPLevel(read), normalizeSFTPLevel(write), normalizeSFTPLevel(move), normalizeSFTPLevel(del)
	if read == SFTPLevelInherit && write == SFTPLevelInherit && move == SFTPLevelInherit && del == SFTPLevelInherit {
		sc.PINPolicy = nil
		return true
	}
	sc.PINPolicy = &SFTPPINPolicy{ReadLevel: read, WriteLevel: write, MoveLevel: move, DeleteLevel: del}
	return true
}

// SetSFTPGitSync mémorise la date (RFC3339) de la dernière publication git réussie pour un DOSSIER
// (clé = dossier relatif du projet). Purement informatif (affiché dans le mapping). Renvoie false si
// la connexion n'existe pas.
func (c *Config) SetSFTPGitSync(name, dir, ts string) bool {
	sc := c.FindSFTP(name)
	if sc == nil {
		return false
	}
	if sc.GitSync == nil {
		sc.GitSync = map[string]string{}
	}
	sc.GitSync[strings.Trim(strings.ReplaceAll(strings.TrimSpace(dir), "\\", "/"), "/")] = ts
	return true
}

// GitSyncAt renvoie la date de dernière publication git d'un dossier (ou "" si jamais).
func (c SFTPConn) GitSyncAt(dir string) string {
	if c.GitSync == nil {
		return ""
	}
	return c.GitSync[strings.Trim(strings.ReplaceAll(strings.TrimSpace(dir), "\\", "/"), "/")]
}

// RemoveSFTP supprime une connexion SFTP (insensible à la casse). Renvoie le nom réel supprimé (pour
// retirer le secret du trousseau avec la bonne casse) et un booléen de succès.
func (c *Config) RemoveSFTP(name string) (string, bool) {
	out := c.SFTPConns[:0]
	removed, wasDefault := "", false
	for _, sc := range c.SFTPConns {
		if eqName(sc.Name, name) {
			removed, wasDefault = sc.Name, sc.Default
			continue
		}
		out = append(out, sc)
	}
	c.SFTPConns = out
	if removed == "" {
		return "", false
	}
	if wasDefault && len(c.SFTPConns) > 0 {
		c.SFTPConns[0].Default = true
	}
	return removed, true
}
