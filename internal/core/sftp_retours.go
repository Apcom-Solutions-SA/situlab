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

// Retours clients de maquette (lab.apcom 1.0.0, contrat 1.22.16) : réseau. Chaque client qui consulte une
// maquette en ligne (lab.apcom) peut déposer des RETOURS, en fil de discussion, attachés à la granularité
// fine maquette → page → version de page. SituLab lit ce flux via l'accès de dépôt (Basic auth = les mêmes
// identifiants que WebDAV/mapping/version) et offre à l'humain comme à l'agent : consulter et filtrer les
// retours par projet, PRENDRE EN CHARGE (statut), RÉPONDRE (commentaire dev), CLORE. Les mutations suivent
// la POLITIQUE PIN de la connexion (même porte que le dépôt WebDAV) : la boucle « retour → correction de
// maquette → réponse + statut » se referme ainsi de bout en bout.
//
// Endpoints (base = mappingBaseURL, auth Basic) :
//   GET  /api/espace/retours                         → digest : projets + compteurs par statut
//   GET  /api/espace/retours?slug=&status=&since=    → fils complets d'un projet
//   GET  /api/espace/retours/<id>                    → un fil
//   GET  /api/espace/retours/img/<message_id>        → octets d'une capture (png/jpg/gif/webp)
//   POST /api/espace/retours/<id>/statut   {status,author?}          → {ok, thread}
//   POST /api/espace/retours/<id>/message  {body,author?,status?}    → {ok, message_id, thread}

// flexStr décode un identifiant indifféremment d'une chaîne JSON ("abc") ou d'un nombre (42) : le serveur
// peut porter l'un ou l'autre selon le projet. Sérialisé en chaîne vers l'UI (type sous-jacent string).
type flexStr string

func (f *flexStr) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) == 0 || string(b) == "null" {
		*f = ""
		return nil
	}
	if b[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		*f = flexStr(s)
		return nil
	}
	*f = flexStr(strings.Trim(string(b), `"`)) // nombre/booléen : tel quel
	return nil
}

// RetoursCounts : compteurs d'un projet par statut (digest). Ouverts = nouveau + en_cours.
type RetoursCounts struct {
	Total     int `json:"total"`
	Nouveau   int `json:"nouveau"`
	EnCours   int `json:"en_cours"`
	EnAttente int `json:"en_attente"` // statut ouvert (1.22.18) : compté dans Ouverts, pas dans les clos
	Resolu    int `json:"resolu"`
	Abandonne int `json:"abandonne"`
	Ouverts   int `json:"ouverts"`
}

// RetoursProject : un projet du digest — son slug, son nom, sa version courante et ses compteurs.
type RetoursProject struct {
	Slug         string        `json:"slug"`
	Name         string        `json:"name"`
	CurrentRef   string        `json:"current_ref,omitempty"`
	Counts       RetoursCounts `json:"counts"`
	LastActivity string        `json:"last_activity,omitempty"`
	RetoursURL   string        `json:"retours_url,omitempty"`
}

// RetoursDigest : vue d'ensemble des retours accessibles par une connexion WebDAV (quels projets scanner).
type RetoursDigest struct {
	Conn      string           `json:"conn"`
	Supported bool             `json:"supported"`
	Projects  []RetoursProject `json:"projects"`
	Note      string           `json:"note,omitempty"` // explication quand Supported=false
}

// RetourMessage : un message d'un fil (texte + capture éventuelle).
type RetourMessage struct {
	ID         flexStr `json:"id"`
	AuthorName string  `json:"author_name,omitempty"`
	AuthorKind string  `json:"author_kind,omitempty"` // guest | member | agent
	Body       string  `json:"body"`
	CreatedAt  string  `json:"created_at,omitempty"`
	Image      string  `json:"image,omitempty"`       // URL de la capture (ou vide)
	VersionRef string  `json:"version_ref,omitempty"` // version sur laquelle ce message a été traité (1.22.18 ; null = création)
	VersionTag string  `json:"version_tag,omitempty"` // tag lisible de cette version (1.22.18)
}

// Stroke : un trait du tracé (lab.apcom 1.1.2) — sa COULEUR propre et ses points. La couleur est portée par
// trait (plus de couleur globale sur l'annotation).
type Stroke struct {
	C string       `json:"c"` // couleur du trait, hex #rrggbb
	P [][2]float64 `json:"p"` // points [x,y] normalisés [0,1]
}

// Annotation : tracé vectoriel à main levée porté par un FIL de retour (lab.apcom 1.1.2). Une annotation par
// fil, figée à la création. Coordonnées normalisées [0,1], origine coin HAUT-GAUCHE du document (dimensions
// W×H px au moment du tracé ; x_px = x·W, y_px = y·H). Chaque trait (Stroke) a sa propre couleur. Passthrough :
// SituLab ne dessine rien, il transmet le tracé à l'agent, qui en dérive une zone (BBox) si besoin. Le « où »
// sémantique vient du fil : PagePath + VersionRef/VersionTag. Ce N'EST PAS une image (les captures collées
// restent sur les messages, champ Image).
type Annotation struct {
	W       int      `json:"w"`       // largeur du document au tracé (px)
	H       int      `json:"h"`       // hauteur du document au tracé (px)
	Strokes []Stroke `json:"strokes"` // traits ouverts ; chacun { couleur, points [x,y] normalisés [0,1] }
}

// Points compte le total de points du tracé (tous traits confondus).
func (a *Annotation) Points() int {
	if a == nil {
		return 0
	}
	n := 0
	for _, st := range a.Strokes {
		n += len(st.P)
	}
	return n
}

// Colors renvoie les couleurs DISTINCTES du tracé, dans l'ordre de première apparition.
func (a *Annotation) Colors() []string {
	if a == nil {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	for _, st := range a.Strokes {
		if st.C != "" && !seen[st.C] {
			seen[st.C] = true
			out = append(out, st.C)
		}
	}
	return out
}

// BBox dérive la boîte englobante NORMALISÉE [0,1] de tous les points du tracé : (x0,y0) = coin haut-gauche,
// (x1,y1) = coin bas-droit. ok=false s'il n'y a aucun point. Pratique pour situer la zone visée par le client
// sans « voir » les pixels (un agent texte raisonne sur la bbox + PagePath du fil).
func (a *Annotation) BBox() (x0, y0, x1, y1 float64, ok bool) {
	if a == nil {
		return 0, 0, 0, 0, false
	}
	for _, st := range a.Strokes {
		for _, p := range st.P {
			if !ok {
				x0, y0, x1, y1 = p[0], p[1], p[0], p[1]
				ok = true
				continue
			}
			if p[0] < x0 {
				x0 = p[0]
			}
			if p[1] < y0 {
				y0 = p[1]
			}
			if p[0] > x1 {
				x1 = p[0]
			}
			if p[1] > y1 {
				y1 = p[1]
			}
		}
	}
	return x0, y0, x1, y1, ok
}

// ThreadVersion : une version impliquée par un fil de retour (1.22.18). Un retour naît sur une version
// (IsOrigin) mais peut être traité sur d'autres ; le client peut basculer entre elles. Ordre : création
// d'abord, puis les versions des messages, par ordre d'apparition.
type ThreadVersion struct {
	Ref       string `json:"ref"`                  // réf de la version (commit/tag technique)
	Tag       string `json:"tag,omitempty"`        // tag lisible (ex. « 1.2.3 »)
	IsCurrent bool   `json:"is_current,omitempty"` // version courante de la maquette
	IsOrigin  bool   `json:"is_origin,omitempty"`  // version sur laquelle le retour a été créé
}

// RetourThread : un fil de retour, ancré à une page et une version de maquette, avec ses messages.
type RetourThread struct {
	ID             flexStr         `json:"id"`
	ProjectSlug    string          `json:"project_slug,omitempty"`
	Subject        string          `json:"subject,omitempty"`
	Status         string          `json:"status"`
	StatusLabel    string          `json:"status_label,omitempty"`
	IsOpen         bool            `json:"is_open"`
	PagePath       string          `json:"page_path,omitempty"`
	VersionRef     string          `json:"version_ref,omitempty"`
	VersionTag     string          `json:"version_tag,omitempty"`
	VersionCurrent bool            `json:"version_current,omitempty"`
	Versions       []ThreadVersion `json:"versions,omitempty"` // versions impliquées par le fil (1.22.18)
	AuthorName     string          `json:"author_name,omitempty"`
	AuthorKind     string          `json:"author_kind,omitempty"`
	CreatedAt      string          `json:"created_at,omitempty"`
	UpdatedAt      string          `json:"updated_at,omitempty"`
	ResolvedAt     string          `json:"resolved_at,omitempty"`
	ResolvedBy     string          `json:"resolved_by,omitempty"`
	ThreadURL      string          `json:"thread_url,omitempty"`
	ConsoleURL     string          `json:"console_url,omitempty"`
	HasAnnotation  bool            `json:"has_annotation"`       // le client a tracé une zone à main levée sur la maquette
	Annotation     *Annotation     `json:"annotation,omitempty"` // le tracé (null/absent si HasAnnotation=false)
	Messages       []RetourMessage `json:"messages"`
	MessagesCount  int             `json:"messages_count"`
}

// RetoursThreads : les fils d'un projet (réponse de la liste filtrée).
type RetoursThreads struct {
	Conn    string         `json:"conn"`
	Slug    string         `json:"slug"`
	Threads []RetourThread `json:"threads"`
}

// RetoursBadge : total agrégé des retours « nouveau » sur TOUS les dépôts WebDAV actifs — la « charge
// maquette en cours ». Alimente la pastille du picto résident, le mini popover et l'en-tête de la vue.
type RetoursBadge struct {
	Nouveau int                  `json:"nouveau"` // total des retours au statut « nouveau »
	Ouverts int                  `json:"ouverts"` // total des retours ouverts (nouveau + en cours)
	Projets int                  `json:"projets"` // nombre de projets porteurs d'au moins un retour nouveau
	ByConn  []RetoursBadgeByConn `json:"by_conn"` // détail par connexion (best-effort)
}

// RetoursBadgeByConn : la part d'une connexion dans le badge (pour le détail).
type RetoursBadgeByConn struct {
	Conn    string `json:"conn"`
	Nouveau int    `json:"nouveau"`
	Ouverts int    `json:"ouverts"`
}

// --- Couche réseau (isolée du trousseau pour être testable en httptest) ----------------------------

// retoursHTTPError mappe un code HTTP du contrat en message clair (partagé lecture/écriture).
func retoursHTTPError(resp *http.Response) error {
	switch resp.StatusCode {
	case http.StatusUnauthorized:
		return errors.New("identifiants d'accès refusés par le serveur de retours")
	case http.StatusForbidden:
		return errors.New("accès refusé : ce retour est hors du périmètre de votre clé")
	case http.StatusNotFound:
		return errors.New("ce serveur n'expose pas les retours, ou le fil est introuvable")
	case http.StatusUnprocessableEntity:
		return errors.New("retour refusé par le serveur : " + serverMessage(resp))
	default:
		return fmt.Errorf("retours indisponibles (HTTP %d)", resp.StatusCode)
	}
}

// retoursGet effectue un GET JSON authentifié et décode dans out. 404 est signalé par notFound=true
// (laisse l'appelant retomber proprement sur « pas de retours sur ce serveur »).
func retoursGet(base, user, pass, pathAndQuery string, out any) (notFound bool, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(base, "/")+pathAndQuery, nil)
	if err != nil {
		return false, err
	}
	req.SetBasicAuth(user, pass)
	req.Header.Set("User-Agent", "situlab")
	req.Header.Set("Accept", "application/json")

	resp, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
	if err != nil {
		return false, fmt.Errorf("serveur de retours injoignable : %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusNotFound {
		return true, nil
	}
	if resp.StatusCode != http.StatusOK {
		return false, retoursHTTPError(resp)
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err := json.Unmarshal(body, out); err != nil {
		return false, errors.New("réponse de retours illisible")
	}
	return false, nil
}

// retoursPost effectue un POST JSON authentifié et décode la réponse dans out (quand out != nil).
func retoursPost(base, user, pass, path string, payload map[string]any, out any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(base, "/")+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.SetBasicAuth(user, pass)
	req.Header.Set("User-Agent", "situlab")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	resp, err := (&http.Client{Timeout: 20 * time.Second}).Do(req)
	if err != nil {
		return fmt.Errorf("serveur de retours injoignable : %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		return retoursHTTPError(resp)
	}
	if out == nil {
		return nil
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err := json.Unmarshal(raw, out); err != nil {
		return errors.New("réponse de retours illisible")
	}
	return nil
}

// --- Service : lecture ------------------------------------------------------------------------------

// retoursConnBase résout l'URL de base + les identifiants (Basic) d'une connexion WebDAV pour l'API de
// retours. Session déverrouillée requise (le secret vient du trousseau, comme pour le mapping/version).
func (s *Service) retoursConnBase(name string) (sc config.SFTPConn, base, user, pass string, err error) {
	sc, err = s.sftpConnByName(name)
	if err != nil {
		return sc, "", "", "", err
	}
	base = mappingBaseURL(sc)
	if base == "" {
		return sc, "", "", "", errors.New("hôte de connexion illisible")
	}
	pass, err = s.sftpSecret(sc.Name)
	if err != nil {
		return sc, "", "", "", err
	}
	return sc, base, sc.User, pass, nil
}

// RetoursDigest interroge lab pour la liste des projets porteurs de retours et leurs compteurs (quels
// projets scanner). Lecture seule. 404 → Supported=false avec une note (serveur sans module retours).
func (s *Service) RetoursDigest(name string) (*RetoursDigest, error) {
	sc, base, user, pass, err := s.retoursConnBase(name)
	if err != nil {
		return nil, err
	}
	out := &RetoursDigest{Conn: sc.Name, Projects: []RetoursProject{}}
	var raw struct {
		Projects []RetoursProject `json:"projects"`
	}
	nf, err := retoursGet(base, user, pass, "/api/espace/retours", &raw)
	if err != nil {
		return nil, err
	}
	if nf {
		out.Note = "ce serveur n'expose pas de retours clients (module absent)"
		return out, nil
	}
	out.Supported = true
	if raw.Projects != nil {
		out.Projects = raw.Projects
	}
	return out, nil
}

// RetoursThreads interroge lab pour les fils d'un projet, filtrables par statut et par date (since, ISO
// 8601). Lecture seule. slug requis.
func (s *Service) RetoursThreads(name, slug, status, since string) (*RetoursThreads, error) {
	slug = strings.TrimSpace(slug)
	if slug == "" {
		return nil, errors.New("identifiant de projet (slug) requis")
	}
	sc, base, user, pass, err := s.retoursConnBase(name)
	if err != nil {
		return nil, err
	}
	q := url.Values{}
	q.Set("slug", slug)
	if strings.TrimSpace(status) != "" {
		q.Set("status", strings.TrimSpace(status))
	}
	if strings.TrimSpace(since) != "" {
		q.Set("since", strings.TrimSpace(since))
	}
	out := &RetoursThreads{Conn: sc.Name, Slug: slug, Threads: []RetourThread{}}
	var raw struct {
		Threads []RetourThread `json:"threads"`
	}
	nf, err := retoursGet(base, user, pass, "/api/espace/retours?"+q.Encode(), &raw)
	if err != nil {
		return nil, err
	}
	if nf {
		return out, nil // projet sans retours (ou serveur sans module) : liste vide, pas une erreur
	}
	if raw.Threads != nil {
		out.Threads = raw.Threads
	}
	return out, nil
}

// RetourThread interroge lab pour UN fil (par identifiant). Lecture seule.
func (s *Service) RetourThread(name, id string) (*RetourThread, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, errors.New("identifiant de retour requis")
	}
	_, base, user, pass, err := s.retoursConnBase(name)
	if err != nil {
		return nil, err
	}
	out := &RetourThread{Messages: []RetourMessage{}}
	nf, err := retoursGet(base, user, pass, "/api/espace/retours/"+url.PathEscape(id), out)
	if err != nil {
		return nil, err
	}
	if nf {
		return nil, errors.New("fil de retour introuvable : " + id)
	}
	return out, nil
}

// RetourImage télécharge les octets d'une capture d'un message (png/jpg/gif/webp), Basic auth, périmètre
// vérifié côté serveur. Pour l'affichage en fenêtre (l'agent, lui, reçoit l'URL dans le message). Renvoie
// le type MIME et les octets. Lecture seule.
func (s *Service) RetourImage(name, messageID string) (mime string, data []byte, err error) {
	messageID = strings.TrimSpace(messageID)
	if messageID == "" {
		return "", nil, errors.New("identifiant de message requis")
	}
	_, base, user, pass, err := s.retoursConnBase(name)
	if err != nil {
		return "", nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(base, "/")+"/api/espace/retours/img/"+url.PathEscape(messageID), nil)
	if err != nil {
		return "", nil, err
	}
	req.SetBasicAuth(user, pass)
	req.Header.Set("User-Agent", "situlab")
	resp, err := (&http.Client{Timeout: 20 * time.Second}).Do(req)
	if err != nil {
		return "", nil, fmt.Errorf("serveur de retours injoignable : %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", nil, retoursHTTPError(resp)
	}
	data, err = io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return "", nil, err
	}
	return resp.Header.Get("Content-Type"), data, nil
}

// RetoursBadgeAll agrège le total des retours « nouveau » (et ouverts) sur TOUTES les connexions WebDAV —
// la « charge maquette en cours ». Best-effort : une connexion injoignable, verrouillée ou sans module de
// retours est simplement IGNORÉE (le badge reste utile avec les autres). Lecture seule.
func (s *Service) RetoursBadgeAll() (*RetoursBadge, error) {
	badge := &RetoursBadge{ByConn: []RetoursBadgeByConn{}}
	for _, c := range s.SFTPConns() {
		if !c.IsWebDAV() {
			continue
		}
		dig, err := s.RetoursDigest(c.Name)
		if err != nil || dig == nil || !dig.Supported {
			continue
		}
		var n, o int
		for _, p := range dig.Projects {
			n += p.Counts.Nouveau
			o += p.Counts.Ouverts
			if p.Counts.Nouveau > 0 {
				badge.Projets++
			}
		}
		badge.Nouveau += n
		badge.Ouverts += o
		if n > 0 || o > 0 {
			badge.ByConn = append(badge.ByConn, RetoursBadgeByConn{Conn: c.Name, Nouveau: n, Ouverts: o})
		}
	}
	return badge, nil
}

// --- Service : écriture (politique PIN du dépôt, même porte que le dépôt WebDAV) --------------------

// --- Chaîne de contexte « projet WebDAV → dépôt git → spoke référent » (1.22.16) -------------------

// WebDAVChain décrit la CHAÎNE de contexte d'un projet WebDAV : le dossier en ligne → son dépôt git →
// le SPOKE RÉFÉRENT (et sa procédure de lancement). C'est ce que le lanceur d'agent (« Dire bonjour à mon
// agent », onglet WebDAV) et la carte agent remettent : un agent qui travaille sur une maquette sait quel
// dépôt git la porte et quel spoke ouvrir (RunFile) pour se contextualiser. Les champs vides se lisent
// « maillon non renseigné » (ex. dossier sans dépôt git lié, ou dépôt sans spoke référent désigné).
type WebDAVChain struct {
	Conn        string `json:"conn"`
	Slug        string `json:"slug"`
	ProjectDir  string `json:"project_dir,omitempty"`  // dossier du dépôt WebDAV
	ProjectName string `json:"project_name,omitempty"` // désignation de la maquette (lab)
	GitURL      string `json:"git_url,omitempty"`      // dépôt git lié (mapping lab)
	GitRef      string `json:"git_ref,omitempty"`
	Project     string `json:"project,omitempty"`    // nom du Project SituLab qui porte ce dépôt
	Spoke       string `json:"spoke,omitempty"`      // spoke référent désigné pour ce dépôt
	SpokeRun    string `json:"spoke_run,omitempty"`  // fichier de lancement du spoke (chemin relatif)
	SpokePath   string `json:"spoke_path,omitempty"` // clone local du spoke
	// Guide agent de la PLATEFORME lab (1.24.2) : <origine de la connexion>/docs/agent.md — comment le lab
	// fonctionne (BaaS, passerelle, conventions), à lire pour se contextualiser. Dérivé, donc multi-tenant.
	LabAgentDoc string `json:"lab_agent_doc,omitempty"`
}

// WebDAVChain résout la chaîne de contexte d'un projet WebDAV (par slug). Best-effort : chaque maillon
// absent laisse son champ vide sans échouer. Lecture seule.
func (s *Service) WebDAVChain(name, slug string) (*WebDAVChain, error) {
	slug = strings.TrimSpace(slug)
	if slug == "" {
		return nil, errors.New("identifiant de projet (slug) requis")
	}
	sc, err := s.sftpConnByName(name)
	if err != nil {
		return nil, err
	}
	out := &WebDAVChain{Conn: sc.Name, Slug: slug}
	if base := mappingBaseURL(sc); base != "" {
		out.LabAgentDoc = base + "/docs/agent.md"
	}
	if m, mErr := s.SFTPGitMapping(name); mErr == nil && m != nil && m.Supported {
		for _, p := range m.Projects {
			if p.Slug == slug {
				out.ProjectDir, out.ProjectName, out.GitURL, out.GitRef = p.Dir, p.Name, p.GitURL, p.GitRef
				break
			}
		}
	}
	if out.GitURL != "" {
		if proj := s.projectForGitURL(out.GitURL); proj != nil {
			out.Project, out.Spoke = proj.Name, proj.SpokeRef
		}
	}
	if out.Spoke != "" {
		s.mu.Lock()
		s.lockedReload()
		if sp := s.cfg.FindSpoke(out.Spoke); sp != nil {
			out.SpokeRun, out.SpokePath = sp.RunFile, sp.LocalPath
		}
		s.mu.Unlock()
	}
	return out, nil
}

// ownerRepoOfURL extrait « owner/repo » (minuscules) d'une URL de dépôt git, via la normalisation commune.
func ownerRepoOfURL(gitURL string) string {
	nu := normURL(strings.TrimSpace(gitURL))
	if i := strings.IndexByte(nu, '/'); i >= 0 {
		return nu[i+1:]
	}
	return nu
}

// projectForGitURL retrouve le Project dont l'ATELIER correspond (owner/repo) à une URL de dépôt git.
func (s *Service) projectForGitURL(gitURL string) *config.Project {
	want := ownerRepoOfURL(gitURL)
	if want == "" {
		return nil
	}
	projs := s.Projects()
	for i := range projs {
		or := strings.ToLower(projs[i].Atelier.Owner + "/" + projs[i].Atelier.Repo)
		if or == want {
			return &projs[i]
		}
	}
	return nil
}

// retoursStatusAllowed borne le statut aux valeurs du contrat (le serveur renverrait sinon un 422). 5 statuts
// depuis 1.22.18 : en_attente est un statut OUVERT (compté dans Ouverts, pas dans les clos).
func retoursStatusAllowed(status string) bool {
	switch strings.TrimSpace(status) {
	case "nouveau", "en_cours", "en_attente", "resolu", "abandonne":
		return true
	default:
		return false
	}
}

// validVersionRef borne une réf de version au format du contrat lab ([A-Za-z0-9._-], 1 à 64). Vide = non
// renseignée (le serveur retombe sur la version de création). Évite un aller-retour pour un 422.
func validVersionRef(s string) bool {
	if s == "" || len(s) > 64 {
		return false
	}
	for _, r := range s {
		switch {
		case r >= 'A' && r <= 'Z', r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '.', r == '_', r == '-':
		default:
			return false
		}
	}
	return true
}

// RetourSetStatus change le statut d'un fil (prise en charge, résolution, abandon). Écriture en ligne →
// politique PIN de la connexion (sans PIN autonome / PIN / interdiction), comme un dépôt WebDAV.
func (s *Service) RetourSetStatus(name, id, status, author, pin string) (*RetourThread, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, errors.New("identifiant de retour requis")
	}
	if !retoursStatusAllowed(status) {
		return nil, errors.New("statut invalide (nouveau | en_cours | en_attente | resolu | abandonne)")
	}
	if err := s.authorizeSFTPAction(name, config.SFTPWrite, pin); err != nil {
		return nil, err
	}
	_, base, user, pass, err := s.retoursConnBase(name)
	if err != nil {
		return nil, err
	}
	payload := map[string]any{"status": strings.TrimSpace(status)}
	if a := strings.TrimSpace(author); a != "" {
		payload["author"] = a
	}
	var resp struct {
		OK     bool         `json:"ok"`
		Thread RetourThread `json:"thread"`
	}
	if err := retoursPost(base, user, pass, "/api/espace/retours/"+url.PathEscape(id)+"/statut", payload, &resp); err != nil {
		return nil, err
	}
	return &resp.Thread, nil
}

// RetourReply publie une réponse (commentaire dev) sur un fil, enregistrée côté équipe (author_kind=agent,
// traçable à la clé). status optionnel pour clore en répondant (ex. « resolu »). version (1.22.18) optionnel :
// la réf de version SUR LAQUELLE l'agent a traité — elle alimente le tableau versions du fil et permet au
// client de basculer entre versions. Écriture en ligne → politique PIN de la connexion. body ≤ 8000 car.
func (s *Service) RetourReply(name, id, body, status, author, version, pin string) (*RetourThread, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, errors.New("identifiant de retour requis")
	}
	body = strings.TrimSpace(body)
	if body == "" {
		return nil, errors.New("le commentaire ne peut pas être vide")
	}
	if len([]rune(body)) > 8000 {
		return nil, errors.New("commentaire trop long (8000 caractères maximum)")
	}
	if strings.TrimSpace(status) != "" && !retoursStatusAllowed(status) {
		return nil, errors.New("statut invalide (nouveau | en_cours | en_attente | resolu | abandonne)")
	}
	version = strings.TrimSpace(version)
	if version != "" && !validVersionRef(version) {
		return nil, errors.New("réf de version invalide (lettres, chiffres, . _ -, 64 caractères max)")
	}
	if err := s.authorizeSFTPAction(name, config.SFTPWrite, pin); err != nil {
		return nil, err
	}
	_, base, user, pass, err := s.retoursConnBase(name)
	if err != nil {
		return nil, err
	}
	payload := map[string]any{"body": body}
	if a := strings.TrimSpace(author); a != "" {
		payload["author"] = a
	}
	if st := strings.TrimSpace(status); st != "" {
		payload["status"] = st
	}
	if version != "" {
		payload["version"] = version
	}
	var resp struct {
		OK        bool         `json:"ok"`
		MessageID flexStr      `json:"message_id"`
		Thread    RetourThread `json:"thread"`
	}
	if err := retoursPost(base, user, pass, "/api/espace/retours/"+url.PathEscape(id)+"/message", payload, &resp); err != nil {
		return nil, err
	}
	return &resp.Thread, nil
}
