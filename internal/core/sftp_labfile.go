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
	"os"
	"path"
	"strings"
	"time"

	"situlab/internal/config"
)

// Surface FICHIER du companion lab (lab.apcom 2.1, contrat SituLab 1.24.3). Elle expose, À TRAVERS SituLab
// et avec la MÊME clé nominative WebDAV que mapping/version/retours/diffusion/données (aucun nouveau secret),
// un accès de haut niveau à l'arborescence servie d'un projet : lire un fichier, dresser le manifeste d'un
// dossier (empreintes), publier un fichier, réorganiser (déplacer/renommer) et supprimer. L'agent de
// l'employé n'a JAMAIS d'accès direct ni d'identifiant : il passe par SituLab, qui injecte la clé.
//
// Politique PIN (classes de config_sftp.go) : la LECTURE (GET fichier, manifeste) suit la classe Lecture
// (sans PIN par défaut — c'est l'intérêt du manifeste : vérifier la dérive en autonomie, sans état) ; la
// PUBLICATION (PUT fichier) suit Publication ; la RÉORGANISATION (POST deplacer) suit Réorganisation ; la
// SUPPRESSION (DELETE) suit Suppression. Chaque classe peut être durcie (PIN) ou murée (Interdiction) en
// fenêtre, fail-closed.
//
// Plafond de corps : 25 Mio (contrat lab). Les chemins .versions/ sont refusés en écriture/réorganisation
// (ils sont gérés par le flux de versions dédié). La suppression distante reste réservée au propriétaire
// du dépôt côté lab (403 sinon).

const labFileMaxBytes = 25 << 20 // 25 Mio : plafond de corps de l'API fichier (contrat lab 2.1)

// LabFile : résultat d'une lecture de fichier servi. Content ne porte le texte QUE si aucune destination
// disque n'a été demandée (sinon SavedTo) ; NotModified reflète un 304 (If-None-Match) — l'appelant garde
// sa copie en cache.
type LabFile struct {
	Conn        string `json:"conn"`
	Slug        string `json:"slug"`
	Path        string `json:"path"`
	Size        int64  `json:"size"`
	ETag        string `json:"etag,omitempty"`
	Mime        string `json:"mime,omitempty"`
	ModifiedAt  string `json:"modified_at,omitempty"`
	Content     string `json:"content,omitempty"`
	SavedTo     string `json:"saved_to,omitempty"`
	NotModified bool   `json:"not_modified,omitempty"`
}

// LabManifestEntry : une entrée du manifeste d'un dossier servi (fichier).
type LabManifestEntry struct {
	Path       string `json:"path"`
	Size       int64  `json:"size"`
	ModifiedAt string `json:"modified_at,omitempty"`
	ETag       string `json:"etag,omitempty"`
	Mime       string `json:"mime,omitempty"`
	SHA256     string `json:"sha256,omitempty"`
}

// LabManifest : inventaire d'un dossier servi (empreintes), pour comparer l'état publié à l'attendu sans
// rapatrier les octets. NotModified reflète un 304.
type LabManifest struct {
	Conn        string             `json:"conn"`
	Slug        string             `json:"slug"`
	Path        string             `json:"path"`
	GeneratedAt string             `json:"generated_at,omitempty"`
	Count       int                `json:"count"`
	TotalBytes  int64              `json:"total_bytes"`
	Truncated   bool               `json:"truncated,omitempty"`
	ETag        string             `json:"etag,omitempty"`
	NotModified bool               `json:"not_modified,omitempty"`
	Entries     []LabManifestEntry `json:"entries"`
}

// LabFileWrite : résultat d'une publication de fichier. Created distingue la création (201) de la mise à
// jour (200) ; Skipped reflète on_exist=skip (cible conservée, rien d'écrit).
type LabFileWrite struct {
	Conn       string `json:"conn"`
	Slug       string `json:"slug"`
	Path       string `json:"path"`
	Size       int64  `json:"size"`
	ETag       string `json:"etag,omitempty"`
	ModifiedAt string `json:"modified_at,omitempty"`
	Created    bool   `json:"created,omitempty"`
	Skipped    bool   `json:"skipped,omitempty"`
}

// LabFileMoveResult : résultat d'une réorganisation (déplacement/renommage).
type LabFileMoveResult struct {
	Conn        string `json:"conn"`
	Slug        string `json:"slug"`
	From        string `json:"from"`
	To          string `json:"to"`
	Kind        string `json:"kind,omitempty"` // file | dir
	Overwritten bool   `json:"overwritten,omitempty"`
	Skipped     bool   `json:"skipped,omitempty"`
	ETag        string `json:"etag,omitempty"`
	ModifiedAt  string `json:"modified_at,omitempty"`
}

// LabFileDeleteResult : résultat d'une suppression distante.
type LabFileDeleteResult struct {
	Conn    string `json:"conn"`
	Slug    string `json:"slug"`
	Path    string `json:"path"`
	Kind    string `json:"kind,omitempty"` // file | dir
	Deleted bool   `json:"deleted"`
}

// --- transport bas niveau -----------------------------------------------------------------------------

// labfileDo exécute un appel HTTP authentifié (Basic = clé nominative, jamais remise à l'agent) vers la
// surface FICHIER de lab et lit TOUT le corps en mémoire (plafonné). Renvoie le code, les en-têtes et les
// octets bruts ; l'appelant décide d'y lire des octets (GET fichier) ou du JSON (manifeste, PUT, DELETE,
// deplacer). Le 304 et le 412 sont des codes que l'appelant interprète, pas des erreurs de transport.
func labfileDo(method, base, user, pass, pathAndQuery string, body []byte, headers map[string]string) (status int, hdr http.Header, data []byte, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	var rdr io.Reader
	if body != nil {
		rdr = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(base, "/")+pathAndQuery, rdr)
	if err != nil {
		return 0, nil, nil, err
	}
	req.SetBasicAuth(user, pass)
	req.Header.Set("User-Agent", "situlab")
	for k, v := range headers {
		if v != "" {
			req.Header.Set(k, v)
		}
	}
	resp, err := (&http.Client{Timeout: 130 * time.Second}).Do(req)
	if err != nil {
		return 0, nil, nil, fmt.Errorf("surface fichier du lab injoignable : %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	// Marge au-delà du plafond applicatif pour que le 413 soit LU (et francisé) plutôt que tronqué.
	data, _ = io.ReadAll(io.LimitReader(resp.Body, labFileMaxBytes+(1<<20)))
	return resp.StatusCode, resp.Header, data, nil
}

// labfileHTTPError francise un code d'échec de la surface fichier, en s'appuyant sur l'enveloppe d'erreur
// 2.1 déjà lue (parseLabErrBody). Les codes propres au contrat fichier (412 If-Match, 413 plafond, 409
// conflit) portent un message explicite, actionnable pour un agent.
func labfileHTTPError(status int, data []byte) error {
	msg, target, fields := parseLabErrBody(data)
	switch status {
	case http.StatusUnauthorized:
		return errors.New("clé d'accès refusée par le lab (401)")
	case http.StatusForbidden:
		if msg != "" {
			return fmt.Errorf("accès refusé par le lab : %s (403)", msg)
		}
		return errors.New("accès refusé par le lab : hors périmètre, droit insuffisant, ou chemin .versions protégé (403)")
	case http.StatusNotFound:
		if target != "" {
			return fmt.Errorf("introuvable : %s (404)", labdataTargetFr(target))
		}
		return errors.New("introuvable : projet ou fichier inconnu, ou surface fichier absente (lab ≥ 2.1.6 requis) (404)")
	case http.StatusConflict:
		if msg != "" {
			return fmt.Errorf("conflit : %s (409)", msg)
		}
		return errors.New("conflit : la cible existe déjà (on_exist=fail) (409)")
	case http.StatusPreconditionFailed:
		return errors.New("version modifiée entre-temps (If-Match) : relisez le fichier avant de réécrire (412)")
	case http.StatusRequestEntityTooLarge:
		return errors.New("fichier trop volumineux : plafond 25 Mio pour la surface fichier (413)")
	case http.StatusTooManyRequests:
		return errors.New("trop de requêtes vers le lab — réessayez plus tard (429)")
	case http.StatusBadRequest, http.StatusUnprocessableEntity:
		if d := labdataFieldsFr(fields); d != "" {
			return fmt.Errorf("requête refusée : %s (%d)", d, status)
		}
		if msg != "" {
			return fmt.Errorf("requête refusée : %s (%d)", msg, status)
		}
		return fmt.Errorf("requête refusée par le lab (%d)", status)
	default:
		if msg != "" {
			return fmt.Errorf("lab : %s (HTTP %d)", msg, status)
		}
		return fmt.Errorf("surface fichier du lab indisponible (HTTP %d)", status)
	}
}

// cleanLabRelPath borne et normalise un chemin RELATIF servi : antislashs → slashs, slash de tête retiré,
// remontée « .. » refusée, racine (vide) refusée. Renvoie le chemin propre.
func cleanLabRelPath(p string) (string, error) {
	p = strings.ReplaceAll(strings.TrimSpace(p), "\\", "/")
	p = strings.TrimPrefix(p, "/")
	if p == "" {
		return "", errors.New("chemin requis (la racine du dépôt ne peut pas être visée)")
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == ".." {
			return "", errors.New("chemin invalide : remontée « .. » refusée")
		}
	}
	cleaned := path.Clean(p)
	if cleaned == "." || cleaned == "/" || cleaned == "" {
		return "", errors.New("chemin requis (la racine du dépôt ne peut pas être visée)")
	}
	return cleaned, nil
}

// isVersionsPath vrai si le chemin vise l'espace réservé des versions publiées (.versions/<ref>), que la
// surface fichier n'a pas à muter — le flux de versions dédié s'en charge.
func isVersionsPath(p string) bool {
	return p == ".versions" || strings.HasPrefix(p, ".versions/")
}

// --- Service : lecture ------------------------------------------------------------------------------

// LabManifest dresse l'inventaire d'un dossier servi (fichiers, tailles, empreintes) sans rapatrier les
// octets : l'agent compare l'état PUBLIÉ à l'attendu en une lecture, et peut même l'éviter (304) s'il
// présente l'ETag déjà connu. subpath vide = racine du projet. hash=true demande les sha256 (plus coûteux
// côté lab). LECTURE : suit la classe Lecture de la connexion (sans PIN par défaut).
func (s *Service) LabManifest(name, slug, subpath string, hash bool, ifNoneMatch, pin string) (*LabManifest, error) {
	slug = strings.TrimSpace(slug)
	if slug == "" {
		return nil, errors.New("identifiant de projet (slug) requis")
	}
	sc, base, user, pass, err := s.labdataConnBase(name)
	if err != nil {
		return nil, err
	}
	if err := s.authorizeSFTPRead(sc.Name, pin); err != nil {
		return nil, err
	}
	q := url.Values{}
	q.Set("slug", slug)
	if sp := strings.Trim(strings.ReplaceAll(strings.TrimSpace(subpath), "\\", "/"), "/"); sp != "" {
		if cleaned, e := cleanLabRelPath(sp); e == nil {
			q.Set("path", cleaned)
		} else {
			return nil, e
		}
	}
	if hash {
		q.Set("hash", "sha256")
	}
	var hdrs map[string]string
	if ifNoneMatch = strings.TrimSpace(ifNoneMatch); ifNoneMatch != "" {
		hdrs = map[string]string{"If-None-Match": ifNoneMatch}
	}
	status, rh, data, err := labfileDo(http.MethodGet, base, user, pass, "/api/espace/manifeste?"+q.Encode(), nil, hdrs)
	if err != nil {
		return nil, err
	}
	out := &LabManifest{Conn: sc.Name, Slug: slug, Path: q.Get("path")}
	if status == http.StatusNotModified {
		out.NotModified = true
		out.ETag = ifNoneMatch
		return out, nil
	}
	if status < 200 || status >= 300 {
		return nil, labfileHTTPError(status, data)
	}
	if err := json.Unmarshal(data, out); err != nil {
		return nil, fmt.Errorf("manifeste illisible : %w", err)
	}
	out.Conn, out.Slug = sc.Name, slug
	if out.ETag == "" {
		out.ETag = strings.Trim(rh.Get("ETag"), `"`)
	}
	out.Count = len(out.Entries)
	return out, nil
}

// LabFileRead lit un fichier servi. Si out est fourni, les octets sont écrits SUR DISQUE (ils ne transitent
// pas en texte dans le résultat) et SavedTo porte le chemin ; sinon le texte est renvoyé dans Content (prévu
// pour les fichiers texte servis : HTML/CSS/JS/MD). ifNoneMatch permet un 304 (cache). LECTURE : classe
// Lecture (sans PIN par défaut).
func (s *Service) LabFileRead(name, slug, relPath, ifNoneMatch, out, pin string) (*LabFile, error) {
	slug = strings.TrimSpace(slug)
	if slug == "" {
		return nil, errors.New("identifiant de projet (slug) requis")
	}
	cleaned, err := cleanLabRelPath(relPath)
	if err != nil {
		return nil, err
	}
	sc, base, user, pass, err := s.labdataConnBase(name)
	if err != nil {
		return nil, err
	}
	if err := s.authorizeSFTPRead(sc.Name, pin); err != nil {
		return nil, err
	}
	q := url.Values{}
	q.Set("slug", slug)
	q.Set("path", cleaned)
	var hdrs map[string]string
	if ifNoneMatch = strings.TrimSpace(ifNoneMatch); ifNoneMatch != "" {
		hdrs = map[string]string{"If-None-Match": ifNoneMatch}
	}
	status, rh, data, err := labfileDo(http.MethodGet, base, user, pass, "/api/espace/fichier?"+q.Encode(), nil, hdrs)
	if err != nil {
		return nil, err
	}
	f := &LabFile{Conn: sc.Name, Slug: slug, Path: cleaned}
	if status == http.StatusNotModified {
		f.NotModified = true
		f.ETag = ifNoneMatch
		return f, nil
	}
	if status < 200 || status >= 300 {
		return nil, labfileHTTPError(status, data)
	}
	f.Size = int64(len(data))
	f.ETag = strings.Trim(rh.Get("ETag"), `"`)
	f.Mime = rh.Get("Content-Type")
	f.ModifiedAt = rh.Get("Last-Modified")
	if strings.TrimSpace(out) != "" {
		if err := os.WriteFile(out, data, 0o600); err != nil {
			return nil, fmt.Errorf("écriture locale impossible : %w", err)
		}
		f.SavedTo = out
		return f, nil
	}
	f.Content = string(data)
	return f, nil
}

// --- Service : écriture -----------------------------------------------------------------------------

// LabFilePut publie un fichier servi (création ou mise à jour). Le CONTENU vient d'un fichier LOCAL (lu par
// SituLab, jamais remis à l'agent) : srcLocal est son chemin. ifMatch (ETag) protège contre l'écrasement
// concurrent (412 si la cible a bougé) ; onExist (overwrite|skip|fail) arbitre une cible préexistante.
// PUBLICATION : classe Publication (PIN par défaut). Les chemins .versions/ sont refusés.
func (s *Service) LabFilePut(name, slug, relPath, srcLocal, ifMatch, onExist, pin string) (*LabFileWrite, error) {
	slug = strings.TrimSpace(slug)
	if slug == "" {
		return nil, errors.New("identifiant de projet (slug) requis")
	}
	cleaned, err := cleanLabRelPath(relPath)
	if err != nil {
		return nil, err
	}
	if isVersionsPath(cleaned) {
		return nil, errors.New("écriture refusée dans .versions/ (réservé au flux de versions publiées)")
	}
	srcLocal = strings.TrimSpace(srcLocal)
	if srcLocal == "" {
		return nil, errors.New("fichier source local requis")
	}
	body, err := os.ReadFile(srcLocal)
	if err != nil {
		return nil, fmt.Errorf("lecture du fichier local impossible : %w", err)
	}
	if len(body) > labFileMaxBytes {
		return nil, fmt.Errorf("fichier trop volumineux (%d octets) : plafond 25 Mio pour la surface fichier", len(body))
	}
	sc, base, user, pass, err := s.labdataConnBase(name)
	if err != nil {
		return nil, err
	}
	if err := s.authorizeSFTPAction(sc.Name, config.SFTPWrite, pin); err != nil {
		return nil, err
	}
	q := url.Values{}
	q.Set("slug", slug)
	q.Set("path", cleaned)
	if oe := normalizeOnExist(onExist); oe != "" {
		q.Set("on_exist", oe)
	}
	hdrs := map[string]string{"Content-Type": "application/octet-stream"}
	if ifMatch = strings.TrimSpace(ifMatch); ifMatch != "" {
		hdrs["If-Match"] = ifMatch
	}
	status, rh, data, err := labfileDo(http.MethodPut, base, user, pass, "/api/espace/fichier?"+q.Encode(), body, hdrs)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, labfileHTTPError(status, data)
	}
	w := &LabFileWrite{Conn: sc.Name, Slug: slug, Path: cleaned, Size: int64(len(body)), Created: status == http.StatusCreated}
	// Le corps (facultatif) peut préciser etag/modified_at/skipped ; sinon on retombe sur les en-têtes.
	var echo struct {
		ETag       string `json:"etag"`
		ModifiedAt string `json:"modified_at"`
		Skipped    bool   `json:"skipped"`
		Created    *bool  `json:"created"`
		Size       *int64 `json:"size"`
	}
	if len(bytes.TrimSpace(data)) > 0 && json.Unmarshal(data, &echo) == nil {
		w.ETag, w.ModifiedAt, w.Skipped = echo.ETag, echo.ModifiedAt, echo.Skipped
		if echo.Created != nil {
			w.Created = *echo.Created
		}
		if echo.Size != nil {
			w.Size = *echo.Size
		}
	}
	if w.ETag == "" {
		w.ETag = strings.Trim(rh.Get("ETag"), `"`)
	}
	return w, nil
}

// LabFileMove réorganise : déplace ou renomme un fichier ou un dossier servi. ifMatch protège la source ;
// onExist arbitre une cible préexistante. RÉORGANISATION : classe Réorganisation (PIN par défaut). Les deux
// extrémités sont refusées dans .versions/.
func (s *Service) LabFileMove(name, slug, from, to, ifMatch, onExist, pin string) (*LabFileMoveResult, error) {
	slug = strings.TrimSpace(slug)
	if slug == "" {
		return nil, errors.New("identifiant de projet (slug) requis")
	}
	fromC, err := cleanLabRelPath(from)
	if err != nil {
		return nil, fmt.Errorf("source : %w", err)
	}
	toC, err := cleanLabRelPath(to)
	if err != nil {
		return nil, fmt.Errorf("cible : %w", err)
	}
	if isVersionsPath(fromC) || isVersionsPath(toC) {
		return nil, errors.New("réorganisation refusée dans .versions/ (réservé au flux de versions publiées)")
	}
	if fromC == toC {
		return nil, errors.New("source et cible identiques : rien à déplacer")
	}
	sc, base, user, pass, err := s.labdataConnBase(name)
	if err != nil {
		return nil, err
	}
	if err := s.authorizeSFTPAction(sc.Name, config.SFTPMove, pin); err != nil {
		return nil, err
	}
	q := url.Values{}
	q.Set("slug", slug)
	q.Set("from", fromC)
	q.Set("to", toC)
	if oe := normalizeOnExist(onExist); oe != "" {
		q.Set("on_exist", oe)
	}
	var hdrs map[string]string
	if ifMatch = strings.TrimSpace(ifMatch); ifMatch != "" {
		hdrs = map[string]string{"If-Match": ifMatch}
	}
	status, rh, data, err := labfileDo(http.MethodPost, base, user, pass, "/api/espace/deplacer?"+q.Encode(), nil, hdrs)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, labfileHTTPError(status, data)
	}
	m := &LabFileMoveResult{Conn: sc.Name, Slug: slug, From: fromC, To: toC}
	var echo struct {
		Kind        string `json:"kind"`
		Overwritten bool   `json:"overwritten"`
		Skipped     bool   `json:"skipped"`
		ETag        string `json:"etag"`
		ModifiedAt  string `json:"modified_at"`
	}
	if len(bytes.TrimSpace(data)) > 0 && json.Unmarshal(data, &echo) == nil {
		m.Kind, m.Overwritten, m.Skipped = echo.Kind, echo.Overwritten, echo.Skipped
		m.ETag, m.ModifiedAt = echo.ETag, echo.ModifiedAt
	}
	if m.ETag == "" {
		m.ETag = strings.Trim(rh.Get("ETag"), `"`)
	}
	return m, nil
}

// LabFileDelete supprime un fichier ou un dossier servi. SUPPRESSION : classe Suppression (PIN par défaut).
// Côté lab, la suppression reste réservée au propriétaire du dépôt (403 sinon). Les chemins .versions/ sont
// refusés ici.
func (s *Service) LabFileDelete(name, slug, relPath, pin string) (*LabFileDeleteResult, error) {
	slug = strings.TrimSpace(slug)
	if slug == "" {
		return nil, errors.New("identifiant de projet (slug) requis")
	}
	cleaned, err := cleanLabRelPath(relPath)
	if err != nil {
		return nil, err
	}
	if isVersionsPath(cleaned) {
		return nil, errors.New("suppression refusée dans .versions/ (réservé au flux de versions publiées)")
	}
	sc, base, user, pass, err := s.labdataConnBase(name)
	if err != nil {
		return nil, err
	}
	if err := s.authorizeSFTPAction(sc.Name, config.SFTPDelete, pin); err != nil {
		return nil, err
	}
	q := url.Values{}
	q.Set("slug", slug)
	q.Set("path", cleaned)
	status, _, data, err := labfileDo(http.MethodDelete, base, user, pass, "/api/espace/fichier?"+q.Encode(), nil, nil)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, labfileHTTPError(status, data)
	}
	d := &LabFileDeleteResult{Conn: sc.Name, Slug: slug, Path: cleaned, Deleted: true}
	var echo struct {
		Kind    string `json:"kind"`
		Deleted *bool  `json:"deleted"`
	}
	if len(bytes.TrimSpace(data)) > 0 && json.Unmarshal(data, &echo) == nil {
		d.Kind = echo.Kind
		if echo.Deleted != nil {
			d.Deleted = *echo.Deleted
		}
	}
	return d, nil
}

// normalizeOnExist borne la politique de collision : overwrite | skip | fail. Vide/inconnu = vide (défaut
// serveur). Insensible à la casse.
func normalizeOnExist(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "overwrite", "écraser", "ecraser":
		return "overwrite"
	case "skip", "ignorer":
		return "skip"
	case "fail", "refuser", "erreur":
		return "fail"
	default:
		return ""
	}
}
