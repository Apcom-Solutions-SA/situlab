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
	"path"
	"strings"
	"time"

	"situlab/internal/config"
	"situlab/internal/webdav"
)

// Passerelle DONNÉES médiée (lab.apcom 2.0, contrat 1.24) : réseau. Un projet de type « logiciel » reçoit
// côté lab un backend dédié (une instance par projet, en loopback du serveur lab, JAMAIS exposée au web)
// derrière lab. L'agent de l'employé n'a JAMAIS d'accès direct ni d'identifiant backend : il lit/écrit ses
// données À TRAVERS SituLab, qui porte la MÊME clé nominative WebDAV que mapping/version/retours/diffusion
// (aucun nouveau secret, aucune rotation parallèle, attribution par membre conservée). SituLab relaie les
// appels CRUD vers lab en injectant la clé ; l'agent ne la voit jamais. Les écritures (create/update/delete)
// suivent la POLITIQUE PIN de la connexion (même porte que le dépôt WebDAV) — comme les retours.
//
// Endpoints (base = mappingBaseURL, auth Basic = clé nominative) :
//   GET    {base}/api/espace/app/<slug>/collections/<coll>/records        → liste PocketBase {page,…,items[]}
//   POST   {base}/api/espace/app/<slug>/collections/<coll>/records        → crée un enregistrement
//   GET    {base}/api/espace/app/<slug>/collections/<coll>/records/<id>   → un enregistrement
//   PATCH  {base}/api/espace/app/<slug>/collections/<coll>/records/<id>   → met à jour un enregistrement
//   DELETE {base}/api/espace/app/<slug>/collections/<coll>/records/<id>   → supprime un enregistrement
//   GET    {base}/api/espace/app/<slug>/health                           → sonde du backend
//
// Codes du contrat : 200 ok · 201 créé · 401 clé invalide · 403 hors périmètre · 404 introuvable ·
// 409 projet non-logiciel · 503 backend indisponible (lab le démarre à la volée).
//
// agent.md (par projet, servi à la racine du dépôt WebDAV : <dir>/agent.md) est la SOURCE DE VÉRITÉ de
// l'agent (META/TRANSPORT/STACK/DATA_API/FIELD_TYPES/ACCESS_RULES/DATA_MODEL/METHOD). lab le régénère à
// chaque provision / changement de collection. Rôle de SituLab : le SERVIR tel quel (ne jamais le réécrire).

// LabdataRecordList : page de résultats PocketBase pour une collection. Items bruts (champs arbitraires
// du modèle du projet, préservés tels quels) — SituLab ne connaît pas le schéma, géré côté lab.
type LabdataRecordList struct {
	Conn       string            `json:"conn"`
	Slug       string            `json:"slug"`
	Collection string            `json:"collection"`
	Page       int               `json:"page"`
	PerPage    int               `json:"perPage"`
	TotalItems int               `json:"totalItems"`
	TotalPages int               `json:"totalPages"`
	Items      []json.RawMessage `json:"items"`
}

// LabdataRecord : un enregistrement unique. Record porte les champs bruts PocketBase (préservés), ID en
// est extrait pour les surfaces (CLI/fenêtre) sans imposer de schéma.
type LabdataRecord struct {
	Conn       string          `json:"conn"`
	Slug       string          `json:"slug"`
	Collection string          `json:"collection"`
	ID         string          `json:"id,omitempty"`
	Record     json.RawMessage `json:"record"`
}

// LabdataDelete : accusé de suppression d'un enregistrement.
type LabdataDelete struct {
	Conn       string `json:"conn"`
	Slug       string `json:"slug"`
	Collection string `json:"collection"`
	ID         string `json:"id"`
	Deleted    bool   `json:"deleted"`
}

// LabdataHealth : sonde de disponibilité du backend de données d'un projet logiciel. OK=false peut vouloir
// dire « en cours de démarrage » (lab démarre l'instance à la volée) : réessayer.
type LabdataHealth struct {
	Conn   string          `json:"conn"`
	Slug   string          `json:"slug"`
	OK     bool            `json:"ok"`
	Status string          `json:"status,omitempty"` // libellé renvoyé par lab (ex. « ok », « starting »)
	Raw    json.RawMessage `json:"raw,omitempty"`    // réponse brute de la sonde (diagnostic)
}

// LabdataAgentDoc : le fichier agent.md du projet — la SOURCE DE VÉRITÉ de l'agent, servie TELLE QUELLE.
type LabdataAgentDoc struct {
	Conn    string `json:"conn"`
	Slug    string `json:"slug"`
	Path    string `json:"path"`  // chemin WebDAV servi (<dir>/agent.md)
	Found   bool   `json:"found"` // false = aucun agent.md à la racine du projet
	Bytes   int    `json:"bytes,omitempty"`
	Content string `json:"content,omitempty"`
}

// --- Couche réseau (isolée pour être testable en httptest) ------------------------------------------

// labdataHTTPError mappe un code HTTP du contrat DONNÉES en message clair (partagé lecture/écriture).
func labdataHTTPError(resp *http.Response) error {
	message, target, fields := labdataErrBody(resp) // enveloppe lab 2.1 {error:{code,message,target,fields}}
	switch resp.StatusCode {
	case http.StatusUnauthorized:
		return errors.New("clé d'accès refusée par le backend de données (401)")
	case http.StatusForbidden:
		return errors.New("accès refusé : projet ou collection hors du périmètre de votre clé (403)")
	case http.StatusNotFound:
		if target != "" { // 2.1 : la cible distingue projet / collection / enregistrement
			return fmt.Errorf("introuvable : %s inconnu (404)", labdataTargetFr(target))
		}
		return errors.New("introuvable : projet, collection ou enregistrement inconnu (404)")
	case http.StatusConflict:
		return errors.New("ce projet n'est pas de type « logiciel » : pas de backend de données (409)")
	case http.StatusServiceUnavailable:
		return errors.New("backend de données indisponible ou en cours de démarrage — réessayez (503)")
	case http.StatusTooManyRequests:
		return errors.New("trop de requêtes vers le backend de données — réessayez plus tard (429)")
	case http.StatusUnprocessableEntity, http.StatusBadRequest:
		if d := labdataFieldsFr(fields); d != "" { // erreurs de validation par champ
			return fmt.Errorf("données refusées par le backend : %s (%d)", d, resp.StatusCode)
		}
		if message != "" {
			return fmt.Errorf("données refusées par le backend : %s (%d)", message, resp.StatusCode)
		}
		return fmt.Errorf("données refusées par le backend (%d)", resp.StatusCode)
	default:
		if message != "" {
			return fmt.Errorf("backend de données : %s (HTTP %d)", message, resp.StatusCode)
		}
		return fmt.Errorf("backend de données indisponible (HTTP %d)", resp.StatusCode)
	}
}

// labdataDo effectue un appel JSON authentifié (Basic = clé nominative) vers l'API DONNÉES et décode la
// réponse dans out (quand out != nil). body nil pour GET/DELETE. notFound=true isole le 404 (laisse
// l'appelant retomber proprement quand c'est pertinent, ex. sonde). Le reste des codes → labdataHTTPError.
func labdataDo(method, base, user, pass, pathAndQuery string, body []byte, out any) (notFound bool, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var rdr io.Reader
	if body != nil {
		rdr = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(base, "/")+pathAndQuery, rdr)
	if err != nil {
		return false, err
	}
	req.SetBasicAuth(user, pass)
	req.Header.Set("User-Agent", "situlab") // lab marque la source = situlab, actor_kind = agent
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := (&http.Client{Timeout: 25 * time.Second}).Do(req)
	if err != nil {
		return false, fmt.Errorf("backend de données injoignable : %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusNotFound {
		return true, labdataHTTPError(resp)
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusNoContent {
		return false, labdataHTTPError(resp)
	}
	if out == nil {
		return false, nil
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if len(bytes.TrimSpace(raw)) == 0 {
		return false, nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return false, errors.New("réponse du backend de données illisible")
	}
	return false, nil
}

// --- Bornes d'entrée (évitent un aller-retour pour un 400/422 et neutralisent l'injection de chemin) --

// validLabdataColl borne un nom de collection au format PocketBase (lettres, chiffres, « _ »), 1 à 64.
// C'est un SEGMENT D'URL : on refuse tout ce qui n'est pas strictement alphanumérique+underscore.
func validLabdataColl(s string) bool {
	if s == "" || len(s) > 64 {
		return false
	}
	for _, r := range s {
		switch {
		case r >= 'A' && r <= 'Z', r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '_':
		default:
			return false
		}
	}
	return true
}

// validLabdataID borne un identifiant d'enregistrement ([A-Za-z0-9_-], 1 à 255) — segment d'URL.
func validLabdataID(s string) bool {
	if s == "" || len(s) > 255 {
		return false
	}
	for _, r := range s {
		switch {
		case r >= 'A' && r <= 'Z', r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '_', r == '-':
		default:
			return false
		}
	}
	return true
}

// labdataJSONObject valide qu'une charge utile est un OBJET JSON (les champs de l'enregistrement) et la
// renvoie ré-encodée (compacte). Refuse un tableau/scalaire/vide : le backend attend un objet de champs.
func labdataJSONObject(data string) ([]byte, error) {
	data = strings.TrimSpace(data)
	if data == "" {
		return nil, errors.New("données requises (objet JSON des champs de l'enregistrement)")
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal([]byte(data), &obj); err != nil || obj == nil {
		// err != nil : pas du JSON, ou un tableau/scalaire. obj == nil : la valeur était « null ».
		return nil, errors.New("données invalides : attendu un objet JSON { \"champ\": valeur, … }")
	}
	return json.Marshal(obj)
}

// labdataConnBase résout l'URL de base + les identifiants Basic (clé NOMINATIVE WebDAV) d'une connexion
// pour l'API DONNÉES — EXACTEMENT la même clé que mapping/version/retours/diffusion (aucun nouveau secret).
// Session déverrouillée requise (le secret vient du trousseau). Délègue au résolveur partagé.
func (s *Service) labdataConnBase(name string) (sc config.SFTPConn, base, user, pass string, err error) {
	return s.retoursConnBase(name)
}

// labdataAppBase construit le préfixe d'endpoint DONNÉES d'un projet : /api/espace/app/<slug>.
func labdataAppBase(slug string) string {
	return "/api/espace/app/" + url.PathEscape(slug)
}

// --- Service : lecture ------------------------------------------------------------------------------

// LabdataHealth interroge la sonde du backend de données d'un projet logiciel. Lecture seule. OK=false
// (ou 503) signifie « indisponible / en cours de démarrage » : l'agent peut réessayer.
func (s *Service) LabdataHealth(name, slug string) (*LabdataHealth, error) {
	slug = strings.TrimSpace(slug)
	if slug == "" {
		return nil, errors.New("identifiant de projet (slug) requis")
	}
	sc, base, user, pass, err := s.labdataConnBase(name)
	if err != nil {
		return nil, err
	}
	out := &LabdataHealth{Conn: sc.Name, Slug: slug}
	var raw json.RawMessage
	nf, err := labdataDo(http.MethodGet, base, user, pass, labdataAppBase(slug)+"/health", nil, &raw)
	if err != nil {
		if nf {
			return nil, err // 404 : projet/backend inconnu → erreur explicite
		}
		// 503 et injoignable : la sonde est « non OK » mais ce n'est pas une erreur de SituLab.
		out.OK = false
		out.Status = err.Error()
		return out, nil
	}
	out.OK = true
	out.Status = "ok"
	out.Raw = raw
	// Si lab porte un champ "status" explicite, on le reflète.
	var probe struct {
		Status string `json:"status"`
		OK     *bool  `json:"ok"`
	}
	if json.Unmarshal(raw, &probe) == nil {
		if strings.TrimSpace(probe.Status) != "" {
			out.Status = probe.Status
		}
		if probe.OK != nil {
			out.OK = *probe.OK
		}
	}
	return out, nil
}

// LabdataList liste les enregistrements d'une collection (page PocketBase). Lecture seule. page/perPage
// optionnels (0 = défauts du serveur) ; filter/sort = requête standard PocketBase (passés tels quels).
func (s *Service) LabdataList(name, slug, coll string, page, perPage int, filter, sort string) (*LabdataRecordList, error) {
	slug = strings.TrimSpace(slug)
	if slug == "" {
		return nil, errors.New("identifiant de projet (slug) requis")
	}
	if !validLabdataColl(coll) {
		return nil, errors.New("nom de collection invalide (lettres, chiffres, « _ », 64 max)")
	}
	sc, base, user, pass, err := s.labdataConnBase(name)
	if err != nil {
		return nil, err
	}
	q := url.Values{}
	if page > 0 {
		q.Set("page", fmt.Sprintf("%d", page))
	}
	if perPage > 0 {
		q.Set("perPage", fmt.Sprintf("%d", perPage))
	}
	if f := strings.TrimSpace(filter); f != "" {
		q.Set("filter", f)
	}
	if so := strings.TrimSpace(sort); so != "" {
		q.Set("sort", so)
	}
	pathAndQuery := labdataAppBase(slug) + "/collections/" + url.PathEscape(coll) + "/records"
	if enc := q.Encode(); enc != "" {
		pathAndQuery += "?" + enc
	}
	out := &LabdataRecordList{Conn: sc.Name, Slug: slug, Collection: coll, Items: []json.RawMessage{}}
	var raw struct {
		Page       int               `json:"page"`
		PerPage    int               `json:"perPage"`
		TotalItems int               `json:"totalItems"`
		TotalPages int               `json:"totalPages"`
		Items      []json.RawMessage `json:"items"`
	}
	if _, err := labdataDo(http.MethodGet, base, user, pass, pathAndQuery, nil, &raw); err != nil {
		return nil, err
	}
	out.Page, out.PerPage, out.TotalItems, out.TotalPages = raw.Page, raw.PerPage, raw.TotalItems, raw.TotalPages
	if raw.Items != nil {
		out.Items = raw.Items
	}
	return out, nil
}

// LabdataGet récupère un enregistrement par identifiant. Lecture seule.
func (s *Service) LabdataGet(name, slug, coll, id string) (*LabdataRecord, error) {
	slug = strings.TrimSpace(slug)
	if slug == "" {
		return nil, errors.New("identifiant de projet (slug) requis")
	}
	if !validLabdataColl(coll) {
		return nil, errors.New("nom de collection invalide (lettres, chiffres, « _ », 64 max)")
	}
	if !validLabdataID(id) {
		return nil, errors.New("identifiant d'enregistrement invalide ([A-Za-z0-9_-], 255 max)")
	}
	sc, base, user, pass, err := s.labdataConnBase(name)
	if err != nil {
		return nil, err
	}
	p := labdataAppBase(slug) + "/collections/" + url.PathEscape(coll) + "/records/" + url.PathEscape(id)
	var raw json.RawMessage
	if _, err := labdataDo(http.MethodGet, base, user, pass, p, nil, &raw); err != nil {
		return nil, err
	}
	return &LabdataRecord{Conn: sc.Name, Slug: slug, Collection: coll, ID: labdataRecordID(raw), Record: raw}, nil
}

// LabdataAgentDoc sert le fichier agent.md du projet (SOURCE DE VÉRITÉ de l'agent), lu TEL QUEL via le
// dépôt WebDAV (<dir>/agent.md), avec la clé nominative. Lecture seule. SituLab ne le réécrit JAMAIS.
func (s *Service) LabdataAgentDoc(name, slug string) (*LabdataAgentDoc, error) {
	slug = strings.TrimSpace(slug)
	if slug == "" {
		return nil, errors.New("identifiant de projet (slug) requis")
	}
	sc, err := s.sftpConnByName(name)
	if err != nil {
		return nil, err
	}
	if !sc.IsWebDAV() {
		return nil, errors.New("agent.md disponible sur un dépôt WebDAV (lab) uniquement")
	}
	// Résoudre le DOSSIER du projet (relatif à la racine de la connexion) via le mapping lab.
	dir, ok := "", false
	if m, mErr := s.SFTPGitMapping(name); mErr == nil && m != nil && m.Supported {
		for _, p := range m.Projects {
			if p.Slug == slug {
				dir, ok = p.Dir, true
				break
			}
		}
	}
	if !ok {
		return nil, errors.New("projet introuvable dans le mapping de ce dépôt : " + slug)
	}
	rel := path.Join(strings.Trim(dir, "/"), "agent.md")
	pass, err := s.sftpSecret(sc.Name)
	if err != nil {
		return nil, err
	}
	out := &LabdataAgentDoc{Conn: sc.Name, Slug: slug, Path: rel}
	ctx, cancel := wdCtx()
	defer cancel()
	data, gerr := webdav.New(sc.Host, sc.User, pass, "situlab").Get(ctx, sc.ResolveRemote(rel))
	if gerr != nil {
		if strings.Contains(gerr.Error(), "introuvable") {
			out.Found = false
			return out, nil // pas d'agent.md à la racine : l'agent le saura (Found=false), pas une erreur dure
		}
		return nil, gerr
	}
	out.Found = true
	out.Bytes = len(data)
	out.Content = string(data)
	return out, nil
}

// --- Service : écriture (politique PIN du dépôt, même porte que le dépôt WebDAV) --------------------

// LabdataCreate crée un enregistrement (POST). data = objet JSON des champs. Écriture en ligne → politique
// PIN de la connexion (sans PIN autonome / PIN / interdiction). L'écriture est attribuée au membre porteur
// de la clé côté lab (source = situlab, actor_kind = agent).
func (s *Service) LabdataCreate(name, slug, coll, data, pin string) (*LabdataRecord, error) {
	slug = strings.TrimSpace(slug)
	if slug == "" {
		return nil, errors.New("identifiant de projet (slug) requis")
	}
	if !validLabdataColl(coll) {
		return nil, errors.New("nom de collection invalide (lettres, chiffres, « _ », 64 max)")
	}
	body, err := labdataJSONObject(data)
	if err != nil {
		return nil, err
	}
	if err := s.authorizeSFTPAction(name, config.SFTPWrite, pin); err != nil {
		return nil, err
	}
	sc, base, user, pass, err := s.labdataConnBase(name)
	if err != nil {
		return nil, err
	}
	p := labdataAppBase(slug) + "/collections/" + url.PathEscape(coll) + "/records"
	var raw json.RawMessage
	if _, err := labdataDo(http.MethodPost, base, user, pass, p, body, &raw); err != nil {
		return nil, err
	}
	return &LabdataRecord{Conn: sc.Name, Slug: slug, Collection: coll, ID: labdataRecordID(raw), Record: raw}, nil
}

// LabdataUpdate met à jour un enregistrement (PATCH). data = objet JSON des champs à modifier. Écriture en
// ligne → politique PIN de la connexion. Attribuée au membre porteur de la clé côté lab.
func (s *Service) LabdataUpdate(name, slug, coll, id, data, pin string) (*LabdataRecord, error) {
	slug = strings.TrimSpace(slug)
	if slug == "" {
		return nil, errors.New("identifiant de projet (slug) requis")
	}
	if !validLabdataColl(coll) {
		return nil, errors.New("nom de collection invalide (lettres, chiffres, « _ », 64 max)")
	}
	if !validLabdataID(id) {
		return nil, errors.New("identifiant d'enregistrement invalide ([A-Za-z0-9_-], 255 max)")
	}
	body, err := labdataJSONObject(data)
	if err != nil {
		return nil, err
	}
	if err := s.authorizeSFTPAction(name, config.SFTPWrite, pin); err != nil {
		return nil, err
	}
	sc, base, user, pass, err := s.labdataConnBase(name)
	if err != nil {
		return nil, err
	}
	p := labdataAppBase(slug) + "/collections/" + url.PathEscape(coll) + "/records/" + url.PathEscape(id)
	var raw json.RawMessage
	if _, err := labdataDo(http.MethodPatch, base, user, pass, p, body, &raw); err != nil {
		return nil, err
	}
	return &LabdataRecord{Conn: sc.Name, Slug: slug, Collection: coll, ID: labdataRecordID(raw), Record: raw}, nil
}

// LabdataDelete supprime un enregistrement (DELETE). Écriture en ligne → politique PIN de la connexion.
// Attribuée au membre porteur de la clé côté lab.
func (s *Service) LabdataDelete(name, slug, coll, id, pin string) (*LabdataDelete, error) {
	slug = strings.TrimSpace(slug)
	if slug == "" {
		return nil, errors.New("identifiant de projet (slug) requis")
	}
	if !validLabdataColl(coll) {
		return nil, errors.New("nom de collection invalide (lettres, chiffres, « _ », 64 max)")
	}
	if !validLabdataID(id) {
		return nil, errors.New("identifiant d'enregistrement invalide ([A-Za-z0-9_-], 255 max)")
	}
	if err := s.authorizeSFTPAction(name, config.SFTPWrite, pin); err != nil {
		return nil, err
	}
	sc, base, user, pass, err := s.labdataConnBase(name)
	if err != nil {
		return nil, err
	}
	p := labdataAppBase(slug) + "/collections/" + url.PathEscape(coll) + "/records/" + url.PathEscape(id)
	if _, err := labdataDo(http.MethodDelete, base, user, pass, p, nil, nil); err != nil {
		return nil, err
	}
	return &LabdataDelete{Conn: sc.Name, Slug: slug, Collection: coll, ID: id, Deleted: true}, nil
}

// labdataRecordID extrait le champ "id" d'un enregistrement brut (best-effort, pour les surfaces).
func labdataRecordID(raw json.RawMessage) string {
	var idOnly struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(raw, &idOnly)
	return idOnly.ID
}
