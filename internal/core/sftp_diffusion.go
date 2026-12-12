// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

package core

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"situlab/internal/config"
)

// Diffusion (contrat lab.apcom 1.2.1, 1.22.19) : réseau. lab.apcom peut publier la maquette d'un projet
// vers un DOMAINE EXTERNE par SFTP (ex. situememoring → situememoring.com, compte « situ-deploy »). SituLab
// n'exécute PAS la publication (déclenchée depuis lab ; un POST .../diffusion/publier n'est pas encore
// exposé — prévu en 1.2.2). Ici, SituLab pousse/consulte la CONFIG d'accès : GET digest, GET détail+journal,
// POST (enregistrer/mettre à jour un accès, secret scellé côté serveur). Auth Basic = l'accès WebDAV (la
// même clé de dépôt que mapping/version/retours). Le secret n'est jamais renvoyé par le serveur ni journalisé.

// DiffusionSFTP : coordonnées SFTP d'un accès (jamais le secret).
type DiffusionSFTP struct {
	Host string `json:"host,omitempty"`
	Port int    `json:"port,omitempty"`
	User string `json:"user,omitempty"`
	Auth string `json:"auth,omitempty"` // "password" | "key"
}

// DiffusionPublished : dernière version publiée vers le domaine.
type DiffusionPublished struct {
	Ref string `json:"ref,omitempty"`
	Tag string `json:"tag,omitempty"`
	At  string `json:"at,omitempty"`
	By  string `json:"by,omitempty"`
}

// DiffusionPublication : une entrée du journal des publications (contrat lab 1.2.3). uploaded = fichiers
// envoyés (« env. »), pruned = fichiers élagués (« élag. ») — la publication est un miroir du docroot.
type DiffusionPublication struct {
	Ref      string `json:"ref,omitempty"`
	Tag      string `json:"tag,omitempty"`
	At       string `json:"at,omitempty"`
	By       string `json:"by,omitempty"`
	Status   string `json:"status,omitempty"` // ok | erreur
	Uploaded int    `json:"uploaded,omitempty"`
	Pruned   int    `json:"pruned,omitempty"`
	Message  string `json:"message,omitempty"`
}

// UnmarshalJSON accepte les noms du contrat 1.2.3 ET les alias historiques conservés par lab
// (files_sent/files_pruned/actor/created_at), pour rester robuste quelle que soit la version du serveur.
func (p *DiffusionPublication) UnmarshalJSON(b []byte) error {
	type alias DiffusionPublication
	var raw struct {
		alias
		FilesSent   *int   `json:"files_sent"`
		FilesPruned *int   `json:"files_pruned"`
		Actor       string `json:"actor"`
		CreatedAt   string `json:"created_at"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	*p = DiffusionPublication(raw.alias)
	if p.At == "" {
		p.At = raw.CreatedAt
	}
	if p.By == "" {
		p.By = raw.Actor
	}
	if p.Uploaded == 0 && raw.FilesSent != nil {
		p.Uploaded = *raw.FilesSent
	}
	if p.Pruned == 0 && raw.FilesPruned != nil {
		p.Pruned = *raw.FilesPruned
	}
	return nil
}

// DiffusionPublishResult : issue d'un déclenchement de publication (contrat lab 1.2.3, SYNCHRONE).
type DiffusionPublishResult struct {
	Conn        string               `json:"conn"`
	OK          bool                 `json:"ok"`
	Slug        string               `json:"slug"`
	Publication DiffusionPublication `json:"publication"`
	Diffusion   *SFTPDiffusion       `json:"diffusion,omitempty"`
}

// SFTPDiffusion : config détaillée de diffusion d'un projet + journal (jamais de secret).
type SFTPDiffusion struct {
	Conn          string                 `json:"conn"`
	Slug          string                 `json:"slug"`
	Domain        string                 `json:"domain,omitempty"`
	SFTP          DiffusionSFTP          `json:"sftp"`
	RemotePath    string                 `json:"remote_path,omitempty"`
	SecretSet     bool                   `json:"secret_set"`
	PassphraseSet bool                   `json:"passphrase_set"`
	Status        string                 `json:"status,omitempty"`       // jamais | a_jour | en_attente
	CurrentRef    string                 `json:"current_ref,omitempty"`  // réf git courante côté lab (à publier)
	Published     *DiffusionPublished    `json:"published,omitempty"`    // dernière publication effective
	LastStatus    string                 `json:"last_status,omitempty"`  // résultat de la dernière tentative
	LastMessage   string                 `json:"last_message,omitempty"` // message serveur de la dernière tentative
	Publications  []DiffusionPublication `json:"publications,omitempty"` // journal
}

// SFTPDiffusionDigestEntry : un projet couvert ayant une diffusion (vue de liste).
type SFTPDiffusionDigestEntry struct {
	Slug       string `json:"slug"`
	Domain     string `json:"domain,omitempty"`
	Status     string `json:"status,omitempty"`
	CurrentRef string `json:"current_ref,omitempty"`
	LastStatus string `json:"last_status,omitempty"`
	SecretSet  bool   `json:"secret_set,omitempty"`
}

// SFTPDiffusionDigest : digest des projets ayant une diffusion sur une connexion.
type SFTPDiffusionDigest struct {
	Conn     string                     `json:"conn"`
	Projects []SFTPDiffusionDigestEntry `json:"projects"`
}

// SFTPDiffusionConfig : paramètres d'un enregistrement/MAJ de diffusion (assemblés par l'appelant). Un
// champ vide est OMIS du POST : mise à jour partielle (ex. ne changer que remote_path en gardant le secret).
// Secret vide = conserver le secret existant côté serveur.
type SFTPDiffusionConfig struct {
	Domain     string
	Host       string
	Port       int
	User       string
	Auth       string // "" (inchangé) | "password" | "key"
	Secret     string // mot de passe ou clé privée ; "" = conserver l'existant. JAMAIS journalisé.
	Passphrase string
	RemotePath string
}

// validDomain : domaine sans schéma ni chemin (miroir léger de safeDomain côté serveur ; le serveur reste
// l'autorité). Rejette scheme, chemin, espace, vide.
func validDomain(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" || len(s) > 253 {
		return false
	}
	if strings.Contains(s, "://") || strings.ContainsAny(s, "/\\ \t@:?#") {
		return false
	}
	return strings.Contains(s, ".")
}

// validRemotePath : chemin distant non vide, pas la racine, sans segment « .. ».
func validRemotePath(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" || s == "/" || s == "." || s == ".." {
		return false
	}
	for _, seg := range strings.FieldsFunc(s, func(r rune) bool { return r == '/' || r == '\\' }) {
		if seg == ".." {
			return false
		}
	}
	return true
}

// validDiffusionAuth : "" (inchangé) | "password" | "key".
func validDiffusionAuth(s string) bool {
	switch strings.TrimSpace(s) {
	case "", "password", "key":
		return true
	default:
		return false
	}
}

// SFTPDiffusionDigest interroge lab pour le digest des diffusions d'une connexion. Lecture seule.
func (s *Service) SFTPDiffusionDigest(name string) (*SFTPDiffusionDigest, error) {
	sc, base, pass, err := s.diffusionDial(name)
	if err != nil {
		return nil, err
	}
	out, err := getDiffusionDigest(base, sc.User, pass)
	if err != nil {
		return nil, err
	}
	out.Conn = sc.Name
	return out, nil
}

// SFTPDiffusionProject interroge lab pour la config détaillée + journal d'un projet. Lecture seule.
func (s *Service) SFTPDiffusionProject(name, slug string) (*SFTPDiffusion, error) {
	slug = strings.TrimSpace(slug)
	if slug == "" {
		return nil, errors.New("identifiant de projet (slug) requis")
	}
	sc, base, pass, err := s.diffusionDial(name)
	if err != nil {
		return nil, err
	}
	out, err := getDiffusion(base, sc.User, pass, slug)
	if err != nil {
		return nil, err
	}
	out.Conn = sc.Name
	return out, nil
}

// SFTPSetDiffusion enregistre/met à jour l'accès de diffusion d'un projet auprès de lab (le secret, s'il est
// fourni, est transmis UNE fois et scellé côté serveur). Écriture → politique PIN de la connexion (même porte
// que le dépôt WebDAV). Après succès, relit le détail pour renvoyer l'état vérifié (secret_set, status).
func (s *Service) SFTPSetDiffusion(name, slug string, cfg SFTPDiffusionConfig, pin string) (*SFTPDiffusion, error) {
	slug = strings.TrimSpace(slug)
	if slug == "" {
		return nil, errors.New("identifiant de projet (slug) requis")
	}
	if cfg.Domain != "" && !validDomain(cfg.Domain) {
		return nil, errors.New("domaine invalide : attendu un nom d'hôte sans schéma ni chemin (ex. exemple.com)")
	}
	if cfg.RemotePath != "" && !validRemotePath(cfg.RemotePath) {
		return nil, errors.New("chemin distant invalide : non vide, pas la racine, sans « .. »")
	}
	if !validDiffusionAuth(cfg.Auth) {
		return nil, errors.New("authentification invalide : « password » ou « key »")
	}
	if cfg.Port < 0 || cfg.Port > 65535 {
		return nil, errors.New("port SFTP invalide")
	}

	sc, base, pass, err := s.diffusionDial(name)
	if err != nil {
		return nil, err
	}

	// Écriture en ligne : selon la politique PIN de la connexion (dépôt « write »).
	if err := s.authorizeSFTPAction(name, config.SFTPWrite, pin); err != nil {
		return nil, err
	}

	if err := postDiffusion(base, sc.User, pass, buildDiffusionPayload(slug, cfg)); err != nil {
		return nil, err
	}

	// Vérification recommandée : relire le détail (round-trip). Best-effort : l'enregistrement a réussi.
	out, err := getDiffusion(base, sc.User, pass, slug)
	if err != nil {
		return &SFTPDiffusion{Conn: sc.Name, Slug: slug, Domain: cfg.Domain, RemotePath: cfg.RemotePath,
			LastMessage: "accès enregistré, relecture impossible : " + err.Error()}, nil
	}
	out.Conn = sc.Name
	return out, nil
}

// SFTPPublishDiffusion DÉCLENCHE une publication de la maquette vers le domaine (lab exécute l'envoi SFTP,
// synchrone). ref optionnel (défaut = version courante / HEAD) ; by optionnel (libellé agent). Écriture →
// politique PIN de la connexion (même porte que le dépôt WebDAV). Renvoie l'entrée de journal résultante.
func (s *Service) SFTPPublishDiffusion(name, slug, ref, by, pin string) (*DiffusionPublishResult, error) {
	slug = strings.TrimSpace(slug)
	if slug == "" {
		return nil, errors.New("identifiant de projet (slug) requis")
	}
	if ref = strings.TrimSpace(ref); ref != "" && !validVersionRef(ref) {
		return nil, errors.New("réf de version invalide")
	}
	sc, base, pass, err := s.diffusionDial(name)
	if err != nil {
		return nil, err
	}
	// Écriture en ligne (publication vers le domaine) : selon la politique PIN de la connexion.
	if err := s.authorizeSFTPAction(name, config.SFTPWrite, pin); err != nil {
		return nil, err
	}
	out, err := postDiffusionPublish(base, sc.User, pass, buildPublishPayload(slug, ref, by))
	if err != nil {
		return nil, err
	}
	out.Conn = sc.Name
	if out.Diffusion != nil {
		out.Diffusion.Conn = sc.Name
	}
	return out, nil
}

// buildPublishPayload : slug requis ; ref et by omis s'ils sont vides (lab retombe sur ses défauts).
func buildPublishPayload(slug, ref, by string) map[string]any {
	p := map[string]any{"slug": slug}
	if strings.TrimSpace(ref) != "" {
		p["ref"] = strings.TrimSpace(ref)
	}
	if strings.TrimSpace(by) != "" {
		p["by"] = strings.TrimSpace(by)
	}
	return p
}

// postDiffusionPublish POSTe le déclenchement et mappe les codes du contrat 1.2.3. Sur 502 (échec SFTP),
// lab renvoie l'entrée de journal en erreur : on relaie son message. Isolé du trousseau pour être testable.
func postDiffusionPublish(base, user, pass string, payload map[string]any) (*DiffusionPublishResult, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second) // envoi SFTP synchrone : marge
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(base, "/")+"/api/espace/diffusion/publier", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.SetBasicAuth(user, pass)
	req.Header.Set("User-Agent", "situlab")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	resp, err := (&http.Client{Timeout: 125 * time.Second}).Do(req)
	if err != nil {
		return nil, fmt.Errorf("serveur d'espace injoignable : %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	switch resp.StatusCode {
	case http.StatusOK:
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		out := &DiffusionPublishResult{}
		if err := json.Unmarshal(raw, out); err != nil {
			return nil, errors.New("réponse de publication illisible")
		}
		return out, nil
	case http.StatusUnauthorized:
		return nil, errors.New("identifiants d'accès refusés par le serveur d'espace")
	case http.StatusForbidden:
		return nil, errors.New("accès refusé : cette clé est hors du périmètre de ce projet")
	case http.StatusNotFound:
		return nil, errors.New("projet inconnu sur ce serveur")
	case http.StatusConflict:
		return nil, errors.New("diffusion non configurée : enregistre d'abord l'accès (sftp diffusion set)")
	case http.StatusUnprocessableEntity:
		return nil, errors.New("publication impossible : " + serverMessage(resp) + " (cible non prête, réf inconnue ou rien à publier)")
	case http.StatusBadGateway:
		return nil, errors.New("échec de l'envoi SFTP vers le domaine : " + serverMessage(resp))
	case http.StatusServiceUnavailable:
		return nil, errors.New("le serveur ne peut pas déchiffrer le secret (clé de chiffrement serveur absente)")
	default:
		return nil, fmt.Errorf("publication indisponible (HTTP %d)", resp.StatusCode)
	}
}

// diffusionDial résout la connexion, son URL de base lab et son secret d'accès WebDAV (session déverrouillée).
func (s *Service) diffusionDial(name string) (config.SFTPConn, string, string, error) {
	sc, err := s.sftpConnByName(name)
	if err != nil {
		return config.SFTPConn{}, "", "", err
	}
	base := mappingBaseURL(sc)
	if base == "" {
		return config.SFTPConn{}, "", "", errors.New("hôte de connexion illisible")
	}
	pass, err := s.sftpSecret(sc.Name)
	if err != nil {
		return config.SFTPConn{}, "", "", err
	}
	return sc, base, pass, nil
}

// buildDiffusionPayload assemble le corps du POST : slug requis ; chaque autre champ est OMIS s'il est vide
// (MAJ partielle). sftp_secret absent ⇒ le serveur conserve le secret existant.
func buildDiffusionPayload(slug string, cfg SFTPDiffusionConfig) map[string]any {
	p := map[string]any{"slug": slug}
	if strings.TrimSpace(cfg.Domain) != "" {
		p["domain"] = strings.TrimSpace(cfg.Domain)
	}
	if strings.TrimSpace(cfg.Host) != "" {
		p["sftp_host"] = strings.TrimSpace(cfg.Host)
	}
	if cfg.Port > 0 {
		p["sftp_port"] = cfg.Port
	}
	if strings.TrimSpace(cfg.User) != "" {
		p["sftp_user"] = strings.TrimSpace(cfg.User)
	}
	if strings.TrimSpace(cfg.Auth) != "" {
		p["sftp_auth"] = strings.TrimSpace(cfg.Auth)
	}
	if cfg.Secret != "" {
		p["sftp_secret"] = cfg.Secret
	}
	if cfg.Passphrase != "" {
		p["sftp_passphrase"] = cfg.Passphrase
	}
	if strings.TrimSpace(cfg.RemotePath) != "" {
		p["remote_path"] = strings.TrimSpace(cfg.RemotePath)
	}
	return p
}

// postDiffusion effectue le POST d'enregistrement et mappe les codes du contrat. Isolé du trousseau pour être
// testable (httptest).
func postDiffusion(base, user, pass string, payload map[string]any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(base, "/")+"/api/espace/diffusion", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.SetBasicAuth(user, pass)
	req.Header.Set("User-Agent", "situlab")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	resp, err := (&http.Client{Timeout: 20 * time.Second}).Do(req)
	if err != nil {
		return fmt.Errorf("serveur d'espace injoignable : %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	switch resp.StatusCode {
	case http.StatusOK, http.StatusCreated:
		return nil
	case http.StatusUnauthorized:
		return errors.New("identifiants d'accès refusés par le serveur d'espace")
	case http.StatusForbidden:
		return errors.New("accès refusé : cette clé est hors du périmètre de ce projet")
	case http.StatusNotFound:
		return errors.New("projet inconnu sur ce serveur, ou diffusion non exposée")
	case http.StatusUnprocessableEntity:
		return errors.New("accès de diffusion refusé par le serveur : " + serverMessage(resp))
	case http.StatusServiceUnavailable:
		return errors.New("le serveur ne peut pas sceller le secret (clé de chiffrement serveur absente)")
	default:
		return fmt.Errorf("enregistrement de diffusion indisponible (HTTP %d)", resp.StatusCode)
	}
}

// getDiffusion effectue le GET du détail + journal d'un projet. Isolé du trousseau pour être testable.
// Tolérant à la forme : lab renvoie la config soit à PLAT, soit IMBRIQUÉE sous une clé `diffusion`
// (comme la réponse de `publier`). On préfère l'enveloppe quand elle porte réellement la config.
func getDiffusion(base, user, pass, slug string) (*SFTPDiffusion, error) {
	u := strings.TrimRight(base, "/") + "/api/espace/diffusion?slug=" + url.QueryEscape(slug)
	raw, err := diffusionGET(u, user, pass)
	if err != nil {
		return nil, err
	}
	return decodeDiffusion(raw, slug)
}

// decodeDiffusion décode une réponse de détail, à plat OU sous enveloppe `diffusion`. Isolé pour test.
func decodeDiffusion(raw []byte, slug string) (*SFTPDiffusion, error) {
	// Enveloppe { slug, diffusion: {...} } : retenue seulement si elle porte vraiment la config.
	var wrap struct {
		Slug      string         `json:"slug"`
		Diffusion *SFTPDiffusion `json:"diffusion"`
	}
	if json.Unmarshal(raw, &wrap) == nil && wrap.Diffusion != nil && diffusionHasData(wrap.Diffusion) {
		out := wrap.Diffusion
		if strings.TrimSpace(out.Slug) == "" {
			out.Slug = firstNonEmpty(wrap.Slug, slug)
		}
		return out, nil
	}
	// Forme à plat.
	out := &SFTPDiffusion{Slug: slug}
	if err := json.Unmarshal(raw, out); err != nil {
		return nil, errors.New("réponse de diffusion illisible")
	}
	if strings.TrimSpace(out.Slug) == "" {
		out.Slug = slug
	}
	return out, nil
}

// diffusionHasData : l'objet porte-t-il une config exploitable (vs un squelette vide) ?
func diffusionHasData(d *SFTPDiffusion) bool {
	return d != nil && (strings.TrimSpace(d.Domain) != "" || strings.TrimSpace(d.SFTP.Host) != "" ||
		strings.TrimSpace(d.RemotePath) != "" || d.SecretSet || strings.TrimSpace(d.Status) != "" ||
		len(d.Publications) > 0)
}

// firstNonEmpty renvoie la première chaîne non vide (après trim).
func firstNonEmpty(xs ...string) string {
	for _, x := range xs {
		if strings.TrimSpace(x) != "" {
			return x
		}
	}
	return ""
}

// getDiffusionDigest effectue le GET du digest. Tolérant à la forme : objet { projects:[…] } /
// { diffusions:[…] } / { items:[…] }, ou tableau nu. Isolé du trousseau pour être testable.
func getDiffusionDigest(base, user, pass string) (*SFTPDiffusionDigest, error) {
	raw, err := diffusionGET(strings.TrimRight(base, "/")+"/api/espace/diffusion", user, pass)
	if err != nil {
		return nil, err
	}
	out := &SFTPDiffusionDigest{Projects: []SFTPDiffusionDigestEntry{}}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) > 0 && trimmed[0] == '[' {
		if err := json.Unmarshal(trimmed, &out.Projects); err != nil {
			return nil, errors.New("digest de diffusion illisible")
		}
		return out, nil
	}
	var obj struct {
		Projects   []SFTPDiffusionDigestEntry `json:"projects"`
		Diffusions []SFTPDiffusionDigestEntry `json:"diffusions"`
		Items      []SFTPDiffusionDigestEntry `json:"items"`
	}
	if err := json.Unmarshal(trimmed, &obj); err != nil {
		return nil, errors.New("digest de diffusion illisible")
	}
	switch {
	case obj.Projects != nil:
		out.Projects = obj.Projects
	case obj.Diffusions != nil:
		out.Projects = obj.Diffusions
	case obj.Items != nil:
		out.Projects = obj.Items
	}
	return out, nil
}

// diffusionGET effectue un GET authentifié et mappe les codes communs, en renvoyant le corps brut (borné).
func diffusionGET(u, user, pass string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.SetBasicAuth(user, pass)
	req.Header.Set("User-Agent", "situlab")
	req.Header.Set("Accept", "application/json")

	resp, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
	if err != nil {
		return nil, fmt.Errorf("serveur d'espace injoignable : %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized:
		return nil, errors.New("identifiants d'accès refusés par le serveur d'espace")
	case http.StatusForbidden:
		return nil, errors.New("accès refusé pour ce projet")
	case http.StatusNotFound:
		return nil, errors.New("ce serveur n'expose pas la diffusion, ou le projet est introuvable")
	default:
		return nil, fmt.Errorf("diffusion indisponible (HTTP %d)", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 1<<20))
}
