// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

package daemon

import "situlab/internal/nav"

// Args porte les paramètres de toutes les opérations (seuls les champs utiles sont remplis).
type Args struct {
	Instance    string   `json:"instance,omitempty"`
	Owner       string   `json:"owner,omitempty"`
	Repo        string   `json:"repo,omitempty"`
	Ref         string   `json:"ref,omitempty"`
	Limit       int      `json:"limit,omitempty"`
	Path        string   `json:"path,omitempty"`
	Dir         string   `json:"dir,omitempty"`
	Message     string   `json:"message,omitempty"`
	Name        string   `json:"name,omitempty"`
	URL         string   `json:"url,omitempty"`
	Token       string   `json:"token,omitempty"`
	Desc        string   `json:"desc,omitempty"`
	Private     bool     `json:"private,omitempty"`
	Title       string   `json:"title,omitempty"`
	Body        string   `json:"body,omitempty"`
	State       string   `json:"state,omitempty"`
	User        string   `json:"user,omitempty"`
	Password    string   `json:"password,omitempty"`
	OTP         string   `json:"otp,omitempty"`
	Scopes      []string `json:"scopes,omitempty"`
	Repos       []string `json:"repos,omitempty"`
	ID          int64    `json:"id,omitempty"`
	Email       string   `json:"email,omitempty"`
	Provider    string   `json:"provider,omitempty"` // instance.add : "forgejo" (défaut) | "github"
	Index       int      `json:"index,omitempty"`    // numéro d'issue/PR
	Head        string   `json:"head,omitempty"`     // pull.create : branche source
	Base        string   `json:"base,omitempty"`     // pull.create : branche cible
	Method      string   `json:"method,omitempty"`   // pull.merge : merge|rebase|squash
	Mode        string   `json:"mode,omitempty"`     // project.promote : code|tag|release
	Event       string   `json:"event,omitempty"`    // pull.review : APPROVED|REQUEST_CHANGES|COMMENT
	Tag         string   `json:"tag,omitempty"`      // release/tag
	Target      string   `json:"target,omitempty"`   // release/tag : branche/commit cible
	Draft       bool     `json:"draft,omitempty"`
	Prerelease  bool     `json:"prerelease,omitempty"`
	Archived    bool     `json:"archived,omitempty"`
	Branch      string   `json:"branch,omitempty"`    // repo.default-branch
	Labels      []string `json:"labels,omitempty"`    // issue.labels (noms)
	Assignees   []string `json:"assignees,omitempty"` // issue.assignees (logins)
	MilestoneID int64    `json:"milestone_id,omitempty"`
	File        string   `json:"file,omitempty"`  // git.discard : fichier précis (vide = tout)
	Paths       []string `json:"paths,omitempty"` // git.commit-paths : staging sélectif
	Admin       bool     `json:"admin,omitempty"`
	AdminScope  bool     `json:"admin_scope,omitempty"` // onboarding : demander la portée admin
	Remember    bool     `json:"remember,omitempty"`    // onboarding : mémoriser le mot de passe (chiffré par le PIN)
	Force       bool     `json:"force,omitempty"`       // git.branch-delete / git.worktree-remove : forcer malgré refus git
	Create      bool     `json:"create,omitempty"`      // git.worktree-add : créer une NOUVELLE branche (sinon extraire l'existante)
	Intent      string   `json:"intent,omitempty"`      // Point 4 : phrase libre de l'agent (« pourquoi »), AFFICHÉE telle quelle dans la fenêtre PIN, distincte des actions constatées par SituLab. N'autorise rien.
	// Clouds de fichiers (v1.10)
	Cloud   string `json:"cloud,omitempty"`   // nom de la connexion cloud
	Content string `json:"content,omitempty"` // cloud.write : contenu texte à écrire
	Local   string `json:"local,omitempty"`   // cloud.upload : chemin local source ; cloud.get/download : destination locale
	Dest    string `json:"dest,omitempty"`    // backup.add : dossier cloud de destination
	// Dépôts SFTP (v1.22)
	SFTP       string `json:"sftp,omitempty"`       // nom de la connexion SFTP
	Host       string `json:"host,omitempty"`       // sftp.add : hôte du serveur
	Port       int    `json:"port,omitempty"`       // sftp.add : port (défaut 22)
	Auth       string `json:"auth,omitempty"`       // sftp.add : password | key
	RootDir    string `json:"root_dir,omitempty"`   // sftp.add : dossier racine distant
	Passphrase string `json:"passphrase,omitempty"` // sftp.add (auth=key) : phrase de la clé privée
	SrcKind    string `json:"src_kind,omitempty"`   // sftp.deposit : files | git
	SrcPath    string `json:"src_path,omitempty"`   // sftp.deposit : dossier local, dépôt git local ou URL
	SrcRef     string `json:"src_ref,omitempty"`    // sftp.deposit (git) : branche/tag/commit
	OnExist    string `json:"on_exist,omitempty"`   // sftp.deposit : newer | overwrite | skip
	RemoteDir  string `json:"remote_dir,omitempty"` // sftp.deposit : dossier distant de destination
	Slug       string `json:"slug,omitempty"`       // sftp.version : identifiant du projet (lab.apcom)
	// Diffusion vers domaine externe (1.22.19). Host/Port/Auth/Passphrase sont réutilisés ; voici le reste.
	Domain     string `json:"domain,omitempty"`      // sftp.diffusion-set : domaine cible (sans schéma ni chemin)
	SFTPUser   string `json:"sftp_user,omitempty"`   // sftp.diffusion-set : compte SFTP de déploiement
	RemotePath string `json:"remote_path,omitempty"` // sftp.diffusion-set : docroot distant
	Secret     string `json:"secret,omitempty"`      // sftp.diffusion-set : mot de passe/clé privée ; vide = conserver. JAMAIS journalisé.
	By         string `json:"by,omitempty"`          // sftp.diffusion-publish : libellé de l'auteur du déploiement (optionnel)
	// Retours clients de maquette (1.22.16)
	Thread  string `json:"thread,omitempty"`  // retours.* : identifiant du fil de retour
	Author  string `json:"author,omitempty"`  // retours.status/reply : auteur affiché (optionnel, ex. « Agent Concordance »)
	Since   string `json:"since,omitempty"`   // retours.list : filtre date (ISO 8601)
	Version string `json:"version,omitempty"` // retours.reply : réf de version traitée (optionnel, 1.22.18)
	// Passerelle DONNÉES médiée (lab.apcom 2.0, 1.24). Slug est réutilisé (identifiant du projet).
	Coll    string `json:"coll,omitempty"`     // labdata.* : nom de la collection
	Record  string `json:"record,omitempty"`   // labdata.get/update/delete : identifiant de l'enregistrement
	Data    string `json:"data,omitempty"`     // labdata.create/update : objet JSON des champs
	Filter  string `json:"filter,omitempty"`   // labdata.list : filtre PocketBase (optionnel)
	Sort    string `json:"sort,omitempty"`     // labdata.list : tri PocketBase (optionnel)
	Page    int    `json:"page,omitempty"`     // labdata.list : numéro de page (0 = défaut serveur)
	PerPage int    `json:"per_page,omitempty"` // labdata.list : taille de page (0 = défaut serveur)
	// Companion lab 2.1 (1.24.1).
	Files    []FileArg `json:"files,omitempty"`    // labdata.create/update : parts fichier (multipart)
	Filename string    `json:"filename,omitempty"` // labdata.file : nom du fichier servi
	Out      string    `json:"out,omitempty"`      // labdata.file / lab.file-read : chemin local de sauvegarde (optionnel)
	// Surface FICHIER du companion lab (1.24.3). Path porte le chemin relatif servi ; Local la source
	// locale d'une publication (SituLab lit les octets, jamais l'agent) ; Slug l'identifiant projet.
	From        string `json:"from,omitempty"`          // lab.file-move : chemin source
	To          string `json:"to,omitempty"`            // lab.file-move : chemin cible
	IfMatch     string `json:"if_match,omitempty"`      // lab.file-write/move : ETag attendu (anti-écrasement, 412 sinon)
	IfNoneMatch string `json:"if_none_match,omitempty"` // lab.manifest/file-read : ETag connu (304 = inchangé, cache)
	Hash        bool   `json:"hash,omitempty"`          // lab.manifest : demander les empreintes sha256
	// Dialogue avec le navigateur (1.26).
	Nav *NavArgs `json:"nav,omitempty"`
}

// FileArg : une part fichier d'un upload labdata (champ du modèle → chemin LOCAL lu par SituLab). Le contenu
// n'est jamais remis à l'agent ; SituLab le streame vers lab avec la clé nominative.
type FileArg struct {
	Field string `json:"field"`
	Path  string `json:"path"`
}

// NavArgs : une demande d'agent au navigateur. Agent vient du programme qui appelle (CLI) ou
// du nom annoncé par le client MCP ; la raison montrée à l'utilisateur est Args.Intent.
type NavArgs struct {
	nav.PageQuery
	Agent   string `json:"agent,omitempty"`
	Project string `json:"project,omitempty"`
	Share   string `json:"share,omitempty"` // nav.share-read : identifiant, ou « last »
}

// Status est l'état renvoyé par OpStatus.
type Status struct {
	Unlocked  bool `json:"unlocked"`
	PINSet    bool `json:"pin_set"`
	Instances int  `json:"instances"`
}

// PINOutcome décrit le RÉSULTAT d'une demande de PIN, pour que le client (souvent un agent) distingue
// clairement l'état au lieu d'un échec opaque : confirmé / refusé par l'humain / délai écoulé / pas
// d'interface pour demander. L'invariant est préservé : le PIN se saisit dans la fenêtre, jamais ici.
type PINOutcome int

// PINPrompter demande le PIN à l'humain sur le poste. reason décrit l'action à autoriser.
// Renvoie (pin, PINConfirmed) si saisi, ("", …) sinon selon la cause (voir PINOutcome).
type PINPrompter interface {
	// detail porte un aperçu optionnel de l'action (ex. *core.PushPreview pour un envoi) afin
	// d'enrichir le consentement ; nil quand il n'y a rien de plus à montrer que `reason`.
	// action est une CLÉ de classe d'action (push|promote|delete|create|config|issue|admin|unlock)
	// pour que la fenêtre adapte son visuel (couleur/icône) — ce n'est jamais une autorisation en soi.
	// intent est la phrase LIBRE de l'agent (son « pourquoi »), affichée distinctement des actions que
	// SituLab constate ; vide quand l'humain agit directement. N'autorise rien non plus : pur affichage.
	PromptPIN(reason string, detail any, action, intent string) (string, PINOutcome)
}
