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
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"situlab/internal/config"
)

// Companion de la passerelle DONNÉES (lab 2.1 ↔ SituLab 1.24.1). Étend le contrat 1.24 avec ce dont a
// besoin un agent pour CADRER puis construire une app auto-hébergée, toujours À TRAVERS SituLab (clé
// nominative jamais remise à l'agent, écritures sous la politique PIN du dépôt) :
//
//   - capabilities : GET {base}/api/espace/app/<slug>/capabilities → manifeste (collections, tiers d'accès,
//     auth_user, runtime front, limites, types de champs, forme d'erreurs). L'agent cerne le périmètre en
//     UNE lecture ; lab en fait LA source et régénère agent.md à partir d'elle.
//   - demande de schéma : POST {base}.../schema/requests → file de revue côté lab. L'agent PROPOSE un
//     changement (create_collection|add_field|set_access|enable_auth_user) ; un HUMAIN approuve côté lab
//     (garde-fou : l'agent n'écrit jamais le schéma). schema-status suit l'avancement.
//   - fichiers : create/update acceptent des parts FICHIER (multipart/form-data) ; `file` récupère un
//     fichier (GET .../files/<coll>/<id>/<filename>) selon le tier de la collection.
//   - erreurs : l'enveloppe {error:{code,message,target,fields}} est remontée (target distingue
//     projet/collection/enregistrement sur 404 ; fields porte les erreurs de validation par champ).
//
// NB CONTRAT : les chemins capabilities / schema/requests / files/… suivent le contrat lab 2.1 CONVENU et
// sont confirmés/ajustés avec la session lab. Les corps riches (manifeste, demande de schéma) transitent en
// RAW pour rester robustes à l'évolution de forme côté lab : SituLab relaie, lab reste maître du schéma.

// --- Types ------------------------------------------------------------------------------------------

// LabdataCapabilities : manifeste de capacités d'un projet logiciel. Raw = JSON intégral (source de vérité
// côté lab, forme susceptible d'évoluer) ; quelques clés de tête sont extraites pour les surfaces.
type LabdataCapabilities struct {
	Conn      string          `json:"conn"`
	Slug      string          `json:"slug"`
	Contract  string          `json:"contract,omitempty"`
	Type      string          `json:"type,omitempty"`
	SchemaRev string          `json:"schema_rev,omitempty"`
	Generated string          `json:"generated,omitempty"`
	Raw       json.RawMessage `json:"raw"`
}

// LabdataSchemaRequest : accusé d'une demande de changement de schéma (boucle agent→humain). L'agent
// PROPOSE ; lab enregistre la demande en file de revue ; un humain APPROUVE côté lab. ID/Status suivent.
type LabdataSchemaRequest struct {
	Conn   string          `json:"conn"`
	Slug   string          `json:"slug"`
	ID     string          `json:"id,omitempty"`
	Status string          `json:"status,omitempty"` // pending | applied | rejected | error (pas d'« approved » : l'approbation humaine applique directement)
	Raw    json.RawMessage `json:"raw"`
}

// LabdataFile : un fichier récupéré depuis un champ fichier d'un enregistrement. Si SavedTo != "" les octets
// ont été écrits sur disque (Content laissé vide) ; sinon Content porte les octets bruts.
type LabdataFile struct {
	Conn        string `json:"conn"`
	Slug        string `json:"slug"`
	Collection  string `json:"collection"`
	ID          string `json:"id"`
	Filename    string `json:"filename"`
	ContentType string `json:"content_type,omitempty"`
	Bytes       int    `json:"bytes"`
	SavedTo     string `json:"saved_to,omitempty"`
	Content     []byte `json:"-"` // binaire : jamais sérialisé en JSON ; les surfaces décident de l'usage
}

// LabdataFileArg : une part fichier à téléverser (champ du modèle → chemin LOCAL lu par SituLab). Le contenu
// n'est jamais « remis » à l'agent : c'est son propre fichier, SituLab le streame vers lab avec la clé.
type LabdataFileArg struct {
	Field string
	Path  string
}

// --- Couche réseau partagée (JSON + multipart + binaire) --------------------------------------------

// labdataRequest : exécution HTTP authentifiée (Basic = clé nominative) avec content-type arbitraire. Cœur
// partagé par labdataDo (JSON) et l'upload multipart. body/contentType nil/"" pour GET/DELETE. Timeout élargi
// pour tolérer l'upload de fichiers.
func labdataRequest(method, base, user, pass, pathAndQuery, contentType string, body []byte, out any) (notFound bool, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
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
	if body != nil && contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := (&http.Client{Timeout: 70 * time.Second}).Do(req)
	if err != nil {
		return false, fmt.Errorf("backend de données injoignable : %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusNotFound {
		return true, labdataHTTPError(resp)
	}
	// 202 Accepted : lab 2.1 accuse une demande de schéma (revue humaine) sans l'appliquer encore.
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated &&
		resp.StatusCode != http.StatusAccepted && resp.StatusCode != http.StatusNoContent {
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

// labdataGetBinary : GET authentifié renvoyant des OCTETS BRUTS (téléchargement de fichier). notFound isole
// le 404 comme labdataDo.
func labdataGetBinary(base, user, pass, pathAndQuery string) (data []byte, contentType string, notFound bool, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(base, "/")+pathAndQuery, nil)
	if err != nil {
		return nil, "", false, err
	}
	req.SetBasicAuth(user, pass)
	req.Header.Set("User-Agent", "situlab")
	resp, err := (&http.Client{Timeout: 70 * time.Second}).Do(req)
	if err != nil {
		return nil, "", false, fmt.Errorf("backend de données injoignable : %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusNotFound {
		return nil, "", true, labdataHTTPError(resp)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, "", false, labdataHTTPError(resp)
	}
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	return b, resp.Header.Get("Content-Type"), false, nil
}

// labdataBuildMultipart construit un corps multipart/form-data : chaque champ de l'objet `data` devient un
// champ de formulaire (texte brut si chaîne, sinon JSON compact) et chaque LabdataFileArg une part fichier.
func labdataBuildMultipart(data string, files []LabdataFileArg) (body []byte, contentType string, err error) {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	if strings.TrimSpace(data) != "" {
		var obj map[string]json.RawMessage
		if e := json.Unmarshal([]byte(data), &obj); e != nil || obj == nil {
			return nil, "", errors.New("données invalides : attendu un objet JSON { \"champ\": valeur, … }")
		}
		for k, v := range obj {
			var sv string
			if json.Unmarshal(v, &sv) != nil { // pas une chaîne → JSON compact (nombre, booléen, objet…)
				sv = string(v)
			}
			if e := mw.WriteField(k, sv); e != nil {
				return nil, "", e
			}
		}
	}
	for _, f := range files {
		if strings.TrimSpace(f.Field) == "" || strings.TrimSpace(f.Path) == "" {
			return nil, "", errors.New("part fichier invalide : champ et chemin requis (champ=@/chemin)")
		}
		fh, e := os.Open(f.Path)
		if e != nil {
			return nil, "", fmt.Errorf("fichier illisible pour le champ %q : %w", f.Field, e)
		}
		fw, e := mw.CreateFormFile(f.Field, filepath.Base(f.Path))
		if e != nil {
			_ = fh.Close()
			return nil, "", e
		}
		if _, e := io.Copy(fw, io.LimitReader(fh, 32<<20)); e != nil {
			_ = fh.Close()
			return nil, "", fmt.Errorf("lecture du fichier %q : %w", f.Field, e)
		}
		_ = fh.Close()
	}
	if e := mw.Close(); e != nil {
		return nil, "", e
	}
	return buf.Bytes(), mw.FormDataContentType(), nil
}

// --- Parsing d'erreur enrichi (enveloppe lab 2.1) ---------------------------------------------------

// labdataErrBody lit le corps d'une réponse d'erreur UNE fois et en extrait le meilleur message, la cible
// (target) et les erreurs par champ (fields). Comprend l'enveloppe 2.1 {error:{…}}, le repli plat
// {message:…} et la forme {data:{champ:{message}}}.
func labdataErrBody(resp *http.Response) (message, target string, fields map[string]string) {
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return parseLabErrBody(raw)
}

// parseLabErrBody interprète un corps d'erreur lab DÉJÀ LU (enveloppe 2.1 {error:{…}}, repli plat
// {message:…}, {data:{champ:{message}}}, ou forme héritée {error:"texte"}). Partagé par la surface DONNÉES
// (labdataErrBody, qui lit depuis resp.Body) et la surface FICHIER (qui a déjà les octets en main).
func parseLabErrBody(raw []byte) (message, target string, fields map[string]string) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return "", "", nil
	}
	var env struct {
		Error struct {
			Code    string            `json:"code"`
			Message string            `json:"message"`
			Target  string            `json:"target"`
			Fields  map[string]string `json:"fields"`
		} `json:"error"`
		Message string `json:"message"`
		Data    map[string]struct {
			Message string `json:"message"`
		} `json:"data"`
	}
	if json.Unmarshal(raw, &env) == nil {
		if env.Error.Message != "" || env.Error.Target != "" || len(env.Error.Fields) > 0 {
			return env.Error.Message, env.Error.Target, env.Error.Fields
		}
		if len(env.Data) > 0 {
			f := make(map[string]string, len(env.Data))
			for k, v := range env.Data {
				f[k] = v.Message
			}
			return env.Message, "", f
		}
		if env.Message != "" {
			return env.Message, "", nil
		}
	}
	// Forme héritée {error:"texte"} (ex. challenge anti-bruteforce de la clé Basic sur 401/429, hors enveloppe
	// 2.1) : error est une CHAÎNE, pas un objet — l'unmarshal ci-dessus a échoué. On en tire le texte.
	var alt struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(raw, &alt) == nil && strings.TrimSpace(alt.Error) != "" {
		return strings.TrimSpace(alt.Error), "", nil
	}
	s := strings.TrimSpace(string(raw))
	if len(s) > 300 {
		s = s[:300]
	}
	return s, "", nil
}

// labdataTargetFr francise la cible d'un 404.
func labdataTargetFr(target string) string {
	switch strings.ToLower(strings.TrimSpace(target)) {
	case "project", "projet":
		return "projet"
	case "collection":
		return "collection"
	case "record", "enregistrement":
		return "enregistrement"
	case "field", "champ":
		return "champ"
	default:
		return target
	}
}

// labdataFieldsFr résume les erreurs de validation par champ, triées (déterministe).
func labdataFieldsFr(fields map[string]string) string {
	if len(fields) == 0 {
		return ""
	}
	keys := make([]string, 0, len(fields))
	for k := range fields {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		if v := strings.TrimSpace(fields[k]); v != "" {
			parts = append(parts, k+" : "+v)
		} else {
			parts = append(parts, k)
		}
	}
	return strings.Join(parts, " ; ")
}

// validLabdataFilename borne un nom de fichier servi (segment d'URL) : ni séparateur ni remontée.
func validLabdataFilename(s string) bool {
	if s == "" || len(s) > 255 || strings.Contains(s, "/") || strings.Contains(s, "\\") || strings.Contains(s, "..") {
		return false
	}
	return true
}

// --- Service : lecture (cadrage) --------------------------------------------------------------------

// LabdataCapabilities lit le manifeste de capacités d'un projet logiciel : l'agent y découvre collections,
// champs, tiers d'accès, auth_user, runtime front, limites et types — le PÉRIMÈTRE du possible en une
// lecture. Lecture seule.
func (s *Service) LabdataCapabilities(name, slug string) (*LabdataCapabilities, error) {
	slug = strings.TrimSpace(slug)
	if slug == "" {
		return nil, errors.New("identifiant de projet (slug) requis")
	}
	sc, base, user, pass, err := s.labdataConnBase(name)
	if err != nil {
		return nil, err
	}
	var raw json.RawMessage
	if _, err := labdataDo(http.MethodGet, base, user, pass, labdataAppBase(slug)+"/capabilities", nil, &raw); err != nil {
		return nil, err
	}
	out := &LabdataCapabilities{Conn: sc.Name, Slug: slug, Raw: raw}
	var head struct {
		Contract  string `json:"contract"`
		Type      string `json:"type"`
		SchemaRev string `json:"schema_rev"`
		Generated string `json:"generated"`
	}
	if json.Unmarshal(raw, &head) == nil {
		out.Contract, out.Type, out.SchemaRev, out.Generated = head.Contract, head.Type, head.SchemaRev, head.Generated
	}
	return out, nil
}

// LabdataSchemaStatus suit l'avancement d'une demande de changement de schéma (pending/applied/rejected/
// error ; l'approbation humaine applique directement, sans état « approved » intermédiaire). Lecture seule.
func (s *Service) LabdataSchemaStatus(name, slug, id string) (*LabdataSchemaRequest, error) {
	slug = strings.TrimSpace(slug)
	if slug == "" {
		return nil, errors.New("identifiant de projet (slug) requis")
	}
	if !validLabdataID(id) {
		return nil, errors.New("identifiant de demande invalide ([A-Za-z0-9_-], 255 max)")
	}
	sc, base, user, pass, err := s.labdataConnBase(name)
	if err != nil {
		return nil, err
	}
	var raw json.RawMessage
	if _, err := labdataDo(http.MethodGet, base, user, pass, labdataAppBase(slug)+"/schema/requests/"+url.PathEscape(id), nil, &raw); err != nil {
		return nil, err
	}
	out := &LabdataSchemaRequest{Conn: sc.Name, Slug: slug, ID: id, Raw: raw}
	var head struct {
		Status string `json:"status"`
	}
	if json.Unmarshal(raw, &head) == nil {
		out.Status = head.Status
	}
	return out, nil
}

// LabdataFileGet récupère un fichier d'un champ fichier (GET .../files/<coll>/<id>/<filename>). Le nom de
// fichier se lit dans l'enregistrement (champ fichier). outPath != "" écrit sur disque ; sinon Content porte
// les octets. Lecture seule (l'accès suit le tier `view` de la collection, côté lab).
func (s *Service) LabdataFileGet(name, slug, coll, id, filename, outPath string) (*LabdataFile, error) {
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
	if !validLabdataFilename(filename) {
		return nil, errors.New("nom de fichier invalide (segment simple, sans « / » ni « .. »)")
	}
	sc, base, user, pass, err := s.labdataConnBase(name)
	if err != nil {
		return nil, err
	}
	p := labdataAppBase(slug) + "/files/" + url.PathEscape(coll) + "/" + url.PathEscape(id) + "/" + url.PathEscape(filename)
	data, ct, _, err := labdataGetBinary(base, user, pass, p)
	if err != nil {
		return nil, err
	}
	out := &LabdataFile{Conn: sc.Name, Slug: slug, Collection: coll, ID: id, Filename: filename, ContentType: ct, Bytes: len(data)}
	if op := strings.TrimSpace(outPath); op != "" {
		if err := os.WriteFile(op, data, 0o644); err != nil {
			return nil, fmt.Errorf("écriture locale impossible : %w", err)
		}
		out.SavedTo = op
		return out, nil
	}
	out.Content = data
	return out, nil
}

// --- Service : écriture (politique PIN du dépôt) ----------------------------------------------------

// LabdataSchemaRequest soumet une DEMANDE de changement de schéma à la file de revue de lab. L'agent
// PROPOSE (objet JSON { changes:[…] }) ; un HUMAIN approuve côté lab. Écriture en ligne → politique PIN de la
// connexion. Garde-fou fondamental : l'agent n'écrit JAMAIS le schéma lui-même.
func (s *Service) LabdataSchemaRequest(name, slug, data, pin string) (*LabdataSchemaRequest, error) {
	slug = strings.TrimSpace(slug)
	if slug == "" {
		return nil, errors.New("identifiant de projet (slug) requis")
	}
	body, err := labdataJSONObject(data)
	if err != nil {
		return nil, errors.New("demande de schéma invalide : attendu un objet JSON { \"changes\": [ … ] }")
	}
	if err := s.authorizeSFTPAction(name, config.SFTPWrite, pin); err != nil {
		return nil, err
	}
	sc, base, user, pass, err := s.labdataConnBase(name)
	if err != nil {
		return nil, err
	}
	var raw json.RawMessage
	if _, err := labdataDo(http.MethodPost, base, user, pass, labdataAppBase(slug)+"/schema/requests", body, &raw); err != nil {
		return nil, err
	}
	out := &LabdataSchemaRequest{Conn: sc.Name, Slug: slug, Raw: raw}
	var head struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	}
	if json.Unmarshal(raw, &head) == nil {
		out.ID, out.Status = head.ID, head.Status
	}
	return out, nil
}

// LabdataCreateWithFiles crée un enregistrement AVEC d'éventuelles parts fichier (multipart). Sans fichier,
// délègue au chemin JSON 1.24 (LabdataCreate). Avec fichier(s), `data` (objet JSON des champs texte) est
// optionnel. Écriture en ligne → politique PIN de la connexion.
func (s *Service) LabdataCreateWithFiles(name, slug, coll, data string, files []LabdataFileArg, pin string) (*LabdataRecord, error) {
	if len(files) == 0 {
		return s.LabdataCreate(name, slug, coll, data, pin)
	}
	slug = strings.TrimSpace(slug)
	if slug == "" {
		return nil, errors.New("identifiant de projet (slug) requis")
	}
	if !validLabdataColl(coll) {
		return nil, errors.New("nom de collection invalide (lettres, chiffres, « _ », 64 max)")
	}
	body, ct, err := labdataBuildMultipart(data, files)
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
	if _, err := labdataRequest(http.MethodPost, base, user, pass, p, ct, body, &raw); err != nil {
		return nil, err
	}
	return &LabdataRecord{Conn: sc.Name, Slug: slug, Collection: coll, ID: labdataRecordID(raw), Record: raw}, nil
}

// LabdataUpdateWithFiles met à jour un enregistrement AVEC d'éventuelles parts fichier (multipart). Sans
// fichier, délègue au chemin JSON 1.24 (LabdataUpdate). Écriture en ligne → politique PIN de la connexion.
func (s *Service) LabdataUpdateWithFiles(name, slug, coll, id, data string, files []LabdataFileArg, pin string) (*LabdataRecord, error) {
	if len(files) == 0 {
		return s.LabdataUpdate(name, slug, coll, id, data, pin)
	}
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
	body, ct, err := labdataBuildMultipart(data, files)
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
	if _, err := labdataRequest(http.MethodPatch, base, user, pass, p, ct, body, &raw); err != nil {
		return nil, err
	}
	return &LabdataRecord{Conn: sc.Name, Slug: slug, Collection: coll, ID: labdataRecordID(raw), Record: raw}, nil
}
