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
	"strings"
	"time"

	"situlab/internal/config"
	"situlab/internal/gitx"
	"situlab/internal/keyring"
)

// Versions de maquette (contrat T5, 1.22.14) : réseau. Pour une version publiée d'un projet git-lié,
// SituLab dépose l'arborescence du commit dans <Dir>/.versions/<ref>/ (sur le dépôt WebDAV) puis
// l'enregistre auprès de lab.apcom par POST /api/espace/version (auth Basic = l'accès WebDAV, la même
// que le mapping). lab gère ensuite l'UI, la bascule et le viewer. Idempotent sur (slug, ref).

// SFTPVersionResult : issue d'une publication de version (dépôt + enregistrement).
type SFTPVersionResult struct {
	Conn       string `json:"conn"`
	Slug       string `json:"slug"`
	Ref        string `json:"ref"`        // <ref> du contrat (dossier) : SHA court 12 ou tag sluggifié
	SourceRef  string `json:"source_ref"` // la réf demandée (tag/branche/commit)
	SHA        string `json:"sha"`        // SHA complet du commit publié
	RemoteDir  string `json:"remote_dir"` // chemin distant du dépôt de version
	Deposited  int    `json:"deposited"`  // fichiers déposés (ou simulés)
	Registered bool   `json:"registered"` // enregistrement auprès de lab réussi
	IsCurrent  bool   `json:"is_current"` // la réf pointe sur HEAD (= version courante)
	DryRun     bool   `json:"dry_run"`
	Note       string `json:"note,omitempty"`
}

// SFTPVersionEntry : une version connue de lab pour un projet (réconciliation).
type SFTPVersionEntry struct {
	Ref         string `json:"ref"`
	Label       string `json:"label,omitempty"`
	Author      string `json:"author,omitempty"`
	CommittedAt string `json:"committed_at,omitempty"`
	CreatedAt   string `json:"created_at,omitempty"`
	IsCurrent   bool   `json:"is_current,omitempty"`
}

// SFTPVersionIndex : index des versions d'un projet, tel que lab le renvoie.
type SFTPVersionIndex struct {
	Conn       string             `json:"conn"`
	Slug       string             `json:"slug"`
	CurrentRef string             `json:"current_ref,omitempty"`
	Versions   []SFTPVersionEntry `json:"versions"`
}

// sftpSecret lit le secret (mot de passe/clé d'app) de l'accès WebDAV depuis le trousseau (session
// déverrouillée). Mêmes identifiants que WebDAV/SFTP et que le mapping.
func (s *Service) sftpSecret(name string) (string, error) {
	dek, err := s.sessionDEK()
	if err != nil {
		return "", err
	}
	defer zero(dek)
	kr, err := keyring.Load()
	if err != nil {
		return "", err
	}
	return kr.GetToken(dek, sftpKeyID(name))
}

// resolveRefMeta résout une réf (tag/branche/commit) du dépôt git du projet en métadonnées. Le dépôt
// peut être local (résolution directe) ou une URL (clone transitoire, authentifié par le jeton de
// l'instance si connue, puis effacé). Le clone de résolution est distinct du clone de dépôt : la
// publication de version est rare (déclenchée sur un tag), ce léger surcoût est acceptable.
func (s *Service) resolveRefMeta(gitURL, ref string) (gitx.RefMeta, func(), error) {
	cleanup := func() {}
	repoDir := strings.TrimSpace(gitURL)
	if repoDir == "" {
		return gitx.RefMeta{}, cleanup, errors.New("aucun dépôt git pour ce projet")
	}
	if !isLocalGitRepo(repoDir) {
		dir, err := os.MkdirTemp("", "situlab-ver-resolve-")
		if err != nil {
			return gitx.RefMeta{}, cleanup, err
		}
		token, github, baseURL := s.gitAuthForURL(repoDir)
		if _, err := gitx.Clone(repoDir, dir, token, github, baseURL); err != nil {
			_ = os.RemoveAll(dir)
			return gitx.RefMeta{}, cleanup, fmt.Errorf("clone de %s impossible : %w", gitURL, err)
		}
		repoDir = dir
		cleanup = func() { _ = os.RemoveAll(dir) }
	}
	m, err := gitx.RefInfo(repoDir, ref)
	if err != nil {
		cleanup()
		return gitx.RefMeta{}, func() {}, err
	}
	return m, cleanup, nil
}

// sftpResolveProject retrouve le projet (slug) et sa connexion. Via le mapping de l'espace quand il
// existe ; sinon, pour un dépôt WebDAV générique, la connexion EST le projet (Dir vide, dépôt git lié).
func (s *Service) sftpResolveProject(name, slug string) (config.SFTPConn, SFTPMappedProject, error) {
	sc, err := s.sftpConnByName(name)
	if err != nil {
		return config.SFTPConn{}, SFTPMappedProject{}, err
	}
	slug = strings.TrimSpace(slug)
	if m, err := s.SFTPGitMapping(name); err == nil && m != nil && m.Supported {
		for _, p := range m.Projects {
			if p.Slug == slug && slug != "" {
				if strings.TrimSpace(p.GitURL) == "" {
					p.GitURL = sc.GitURL
				}
				return sc, p, nil
			}
		}
		if slug != "" {
			return sc, SFTPMappedProject{}, fmt.Errorf("projet « %s » introuvable dans l'espace de cette connexion", slug)
		}
	}
	if slug == "" {
		return sc, SFTPMappedProject{}, errors.New("identifiant de projet (slug) requis")
	}
	if strings.TrimSpace(sc.GitURL) == "" {
		return sc, SFTPMappedProject{}, errors.New("aucun dépôt git lié à cette connexion (renseignez son URL git dans ses réglages)")
	}
	return sc, SFTPMappedProject{Slug: slug, Dir: "", GitURL: sc.GitURL, GitRef: sc.EffectiveGitRef()}, nil
}

// SFTPPlanVersion simule une publication de version (résout la réf, calcule le <ref> et le chemin,
// simule le dépôt — rien n'est écrit, aucun enregistrement). Lecture seule.
func (s *Service) SFTPPlanVersion(name, slug, ref string) (*SFTPVersionResult, error) {
	return s.sftpPublishVersion(name, slug, ref, "", true)
}

// SFTPPublishVersion DÉPOSE l'arborescence d'une version dans <Dir>/.versions/<ref>/ puis l'enregistre
// auprès de lab (écriture → PIN, même porte que le dépôt WebDAV).
func (s *Service) SFTPPublishVersion(name, slug, ref, pin string) (*SFTPVersionResult, error) {
	return s.sftpPublishVersion(name, slug, ref, pin, false)
}

func (s *Service) sftpPublishVersion(name, slug, ref, pin string, dryRun bool) (*SFTPVersionResult, error) {
	sc, proj, err := s.sftpResolveProject(name, slug)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(ref) == "" {
		ref = strings.TrimSpace(proj.GitRef)
	}
	if strings.TrimSpace(ref) == "" {
		ref = "HEAD"
	}

	meta, cleanup, err := s.resolveRefMeta(proj.GitURL, ref)
	if err != nil {
		return nil, err
	}
	defer cleanup()

	verRef, err := versionRef(meta.IsTag, meta.Short12)
	if err != nil {
		return nil, err
	}

	remoteDir := ".versions/" + verRef
	if d := strings.Trim(proj.Dir, "/"); d != "" {
		remoteDir = d + "/.versions/" + verRef
	}

	res := &SFTPVersionResult{
		Conn: sc.Name, Slug: proj.Slug, Ref: verRef, SourceRef: ref,
		SHA: meta.SHA, RemoteDir: remoteDir, IsCurrent: meta.IsHead, DryRun: dryRun,
	}

	// Écriture : selon la politique PIN de la connexion (dépôt « write »).
	if !dryRun {
		if err := s.authorizeSFTPAction(name, config.SFTPWrite, pin); err != nil {
			return nil, err
		}
	}

	src := SFTPSource{Kind: "git", Path: proj.GitURL, Ref: ref}
	rep, err := s.sftpDeposit(name, remoteDir, src, SFTPOnExistOverwrite, dryRun)
	if err != nil {
		return nil, err
	}
	res.Deposited = rep.Created + rep.Overwritten

	if dryRun {
		res.Note = "simulation : aucun fichier écrit, aucune version enregistrée"
		return res, nil
	}

	// Enregistrement auprès de lab. Le dépôt a réussi : si l'enregistrement échoue, on le signale mais la
	// version est bien en ligne (idempotent, réessayable).
	label := meta.Subject
	if meta.IsTag != "" {
		label = meta.IsTag
	}
	if err := s.registerVersion(sc, proj.Slug, verRef, label, meta.Author, meta.CommittedAt, meta.IsHead); err != nil {
		res.Note = "fichiers déposés, mais enregistrement auprès de lab échoué : " + err.Error()
		return res, err
	}
	res.Registered = true
	return res, nil
}

// buildVersionPayload assemble le corps du POST : slug + ref requis, le reste optionnel et omis s'il est
// vide (le serveur ne reçoit que ce qui a du sens).
func buildVersionPayload(slug, ref, label, author, committedAt string, isCurrent bool) map[string]any {
	payload := map[string]any{"slug": slug, "ref": ref, "is_current": isCurrent}
	if strings.TrimSpace(label) != "" {
		payload["label"] = label
	}
	if strings.TrimSpace(author) != "" {
		payload["author"] = author
	}
	if strings.TrimSpace(committedAt) != "" {
		payload["committed_at"] = committedAt
	}
	return payload
}

// registerVersion enregistre une version auprès de lab : POST /api/espace/version, auth Basic = l'accès
// WebDAV. Idempotent côté serveur sur (slug, ref).
func (s *Service) registerVersion(sc config.SFTPConn, slug, ref, label, author, committedAt string, isCurrent bool) error {
	base := mappingBaseURL(sc)
	if base == "" {
		return errors.New("hôte de connexion illisible")
	}
	pass, err := s.sftpSecret(sc.Name)
	if err != nil {
		return err
	}
	return postVersion(base, sc.User, pass, buildVersionPayload(slug, ref, label, author, committedAt, isCurrent))
}

// postVersion effectue le POST d'enregistrement et mappe les codes du contrat en messages clairs.
// Isolé du trousseau pour être testable (httptest).
func postVersion(base, user, pass string, payload map[string]any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(base, "/")+"/api/espace/version", bytes.NewReader(body))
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
		return errors.New("accès refusé : cette clé n'a pas le droit d'enregistrer une version pour ce projet")
	case http.StatusNotFound:
		return errors.New("ce serveur n'expose pas l'enregistrement de versions, ou le projet est introuvable")
	case http.StatusUnprocessableEntity:
		return errors.New("version refusée par le serveur : " + serverMessage(resp))
	default:
		return fmt.Errorf("enregistrement indisponible (HTTP %d)", resp.StatusCode)
	}
}

// SFTPVersions interroge lab pour l'index des versions d'un projet (réconciliation). Lecture seule.
func (s *Service) SFTPVersions(name, slug string) (*SFTPVersionIndex, error) {
	sc, err := s.sftpConnByName(name)
	if err != nil {
		return nil, err
	}
	slug = strings.TrimSpace(slug)
	if slug == "" {
		return nil, errors.New("identifiant de projet (slug) requis")
	}
	base := mappingBaseURL(sc)
	if base == "" {
		return nil, errors.New("hôte de connexion illisible")
	}
	pass, err := s.sftpSecret(sc.Name)
	if err != nil {
		return nil, err
	}
	out, err := getVersionIndex(base, sc.User, pass, slug)
	if err != nil {
		return nil, err
	}
	out.Conn = sc.Name
	return out, nil
}

// getVersionIndex effectue le GET de l'index des versions et mappe les codes. Isolé du trousseau pour
// être testable (httptest).
func getVersionIndex(base, user, pass, slug string) (*SFTPVersionIndex, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	u := strings.TrimRight(base, "/") + "/api/espace/versions?slug=" + url.QueryEscape(slug)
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
		return nil, errors.New("ce serveur n'expose pas l'index des versions, ou le projet est introuvable")
	default:
		return nil, fmt.Errorf("index des versions indisponible (HTTP %d)", resp.StatusCode)
	}

	out := &SFTPVersionIndex{Slug: slug, Versions: []SFTPVersionEntry{}}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var parsed struct {
		Slug       string             `json:"slug"`
		CurrentRef string             `json:"current_ref"`
		Versions   []SFTPVersionEntry `json:"versions"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, errors.New("réponse d'index illisible")
	}
	if parsed.Slug != "" {
		out.Slug = parsed.Slug
	}
	out.CurrentRef = parsed.CurrentRef
	if parsed.Versions != nil {
		out.Versions = parsed.Versions
	}
	return out, nil
}

// serverMessage extrait un message d'erreur court du corps d'une réponse (champ "message" ou "error"),
// pour éclairer un 422 sans exposer un corps entier.
func serverMessage(resp *http.Response) string {
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
	var m struct {
		Message string `json:"message"`
		Error   string `json:"error"`
	}
	if json.Unmarshal(raw, &m) == nil {
		if m.Message != "" {
			return m.Message
		}
		if m.Error != "" {
			return m.Error
		}
	}
	return "données de version invalides"
}
