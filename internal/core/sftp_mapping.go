// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

package core

import (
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
	"situlab/internal/keyring"
)

// --- Mapping « dossiers de dépôt ↔ dépôts git » (v1.22.4) -----------------------------------------
//
// Le lien git ne vit plus sur la CONNEXION (altitude fausse : un accès « tout l'espace » voit N
// dossiers, un lien unique ne peut pas les décrire). La SOURCE DE VÉRITÉ est le serveur de dépôt
// (lab.apcom) : chaque projet y porte son dépôt git. SituLab lit ce mapping via l'accès de dépôt
// (endpoint GET /api/espace/mapping, auth Basic = mêmes identifiants que WebDAV/SFTP) et l'affiche
// PAR DOSSIER. La portée de l'accès (tout l'espace / un projet) borne exactement ce qui est renvoyé.
//
// SituLab enrichit le mapping : pour chaque dépôt git, il indique s'il appartient à une INSTANCE git
// connue (donc clonable même privé via son jeton) — ce croisement « cerne l'environnement de travail »
// pour l'humain comme pour l'agent.

// SFTPMappedProject : un dossier de dépôt accessible et son dépôt git lié.
type SFTPMappedProject struct {
	Slug          string `json:"slug"`
	Dir           string `json:"dir"` // chemin du dossier RELATIF à la racine de la connexion ("" = la racine EST le projet)
	Name          string `json:"name"`
	Description   string `json:"description,omitempty"`
	Visibility    string `json:"visibility,omitempty"`
	GitURL        string `json:"git_url,omitempty"`
	GitRef        string `json:"git_ref,omitempty"`
	KnownInstance string `json:"known_instance,omitempty"` // instance SituLab hébergeant ce dépôt git (clone privé possible via son jeton), si connue et unique
	LastGitSync   string `json:"last_git_sync,omitempty"`  // date RFC3339 de la dernière publication git réussie vers CE dossier (locale à ce poste)
}

// SFTPMapping : vue « projets accessibles ↔ dépôts git » d'une connexion de dépôt, pour l'humain et
// l'agent. Supported=false quand le serveur n'expose pas de mapping (dépôt SFTP générique).
type SFTPMapping struct {
	Conn      string              `json:"conn"`
	Supported bool                `json:"supported"`
	Service   string              `json:"service,omitempty"`
	Version   string              `json:"version,omitempty"`
	Account   string              `json:"account,omitempty"`
	Scope     string              `json:"scope,omitempty"` // home | project
	Root      string              `json:"root,omitempty"`
	Projects  []SFTPMappedProject `json:"projects"`
	Note      string              `json:"note,omitempty"` // explication quand Supported=false
}

// mappingBaseURL dérive l'URL de base HTTPS du serveur de mapping depuis la connexion.
// WebDAV : https://host/dav/ → https://host. SFTP : host[:port] → https://host.
func mappingBaseURL(sc config.SFTPConn) string {
	h := strings.TrimSpace(sc.Host)
	if sc.IsWebDAV() {
		if u, err := url.Parse(h); err == nil && u.Host != "" {
			return u.Scheme + "://" + u.Host
		}
	}
	host := hostOf(h)
	if host == "" {
		return ""
	}
	return "https://" + host
}

// SFTPGitMapping interroge le serveur de dépôt pour la liste des projets que l'ACCÈS autorise et leur
// dépôt git lié, puis croise chaque dépôt git avec les instances SituLab connues. Lecture seule
// (session déverrouillée : le secret de l'accès vient du trousseau, comme pour WebDAV/SFTP).
func (s *Service) SFTPGitMapping(name string) (*SFTPMapping, error) {
	sc, err := s.sftpConnByName(name)
	if err != nil {
		return nil, err
	}
	out := &SFTPMapping{Conn: sc.Name, Projects: []SFTPMappedProject{}}

	base := mappingBaseURL(sc)
	if base == "" {
		out.Note = "hôte de connexion illisible"
		return out, nil
	}

	// Secret (mot de passe de l'accès de dépôt) depuis le trousseau — mêmes creds que WebDAV/SFTP.
	dek, err := s.sessionDEK()
	if err != nil {
		return nil, err
	}
	defer zero(dek)
	kr, err := keyring.Load()
	if err != nil {
		return nil, err
	}
	pass, err := kr.GetToken(dek, sftpKeyID(sc.Name))
	if err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/api/espace/mapping", nil)
	if err != nil {
		return nil, err
	}
	req.SetBasicAuth(sc.User, pass)
	req.Header.Set("User-Agent", "situlab")
	req.Header.Set("Accept", "application/json")

	resp, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
	if err != nil {
		out.Note = "serveur de mapping injoignable : " + err.Error()
		return out, nil
	}
	defer func() { _ = resp.Body.Close() }()

	switch resp.StatusCode {
	case http.StatusOK:
		// suite
	case http.StatusNotFound:
		out.Note = "ce serveur n'expose pas de mapping git (dépôt SFTP générique)"
		return out, nil
	case http.StatusUnauthorized:
		return nil, errors.New("identifiants d'accès refusés par le serveur de mapping")
	default:
		out.Note = fmt.Sprintf("mapping indisponible (HTTP %d)", resp.StatusCode)
		return out, nil
	}

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var raw struct {
		Service  string `json:"service"`
		Version  string `json:"version"`
		Account  string `json:"account"`
		Scope    string `json:"scope"`
		Root     string `json:"root"`
		Projects []struct {
			Slug        string `json:"slug"`
			Dir         string `json:"dir"`
			Name        string `json:"name"`
			Description string `json:"description"`
			Visibility  string `json:"visibility"`
			GitURL      string `json:"git_url"`
			GitRef      string `json:"git_ref"`
		} `json:"projects"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		out.Note = "réponse de mapping illisible"
		return out, nil
	}

	out.Supported = true
	out.Service, out.Version, out.Account = raw.Service, raw.Version, raw.Account
	out.Scope, out.Root = raw.Scope, raw.Root
	for _, p := range raw.Projects {
		mp := SFTPMappedProject{
			Slug:        p.Slug,
			Dir:         p.Dir,
			Name:        p.Name,
			Description: p.Description,
			Visibility:  p.Visibility,
			GitURL:      strings.TrimSpace(p.GitURL),
			GitRef:      strings.TrimSpace(p.GitRef),
		}
		if mp.GitURL != "" {
			// Ce dépôt git appartient-il à une instance SituLab connue (clone privé via son jeton) ?
			mp.KnownInstance = s.instanceForHost(hostOf(mp.GitURL))
			if mp.GitRef == "" {
				mp.GitRef = "main"
			}
			// Date de la dernière publication git vers ce dossier (mémoire locale de ce poste).
			mp.LastGitSync = sc.GitSyncAt(mp.Dir)
		}
		out.Projects = append(out.Projects, mp)
	}
	return out, nil
}
