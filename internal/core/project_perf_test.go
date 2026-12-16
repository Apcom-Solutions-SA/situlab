// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

package core

import (
	"testing"

	"situlab/internal/config"
	"situlab/internal/gitx"
)

// TestLocalRemoteIndex : l'index remote->chemin recense chaque clone local suivi en UN seul balayage
// (remplace la boucle O(projets × depots) de localCloneFor dans ProjectBoards).
func TestLocalRemoteIndex(t *testing.T) {
	if !gitx.Available() {
		t.Skip("git indisponible")
	}
	s := newInTemp(t)
	a := t.TempDir()
	gitRun(t, a, "init")
	gitRun(t, a, "remote", "add", "origin", "https://forge.example/o/a.git")
	b := t.TempDir()
	gitRun(t, b, "init")
	gitRun(t, b, "remote", "add", "origin", "https://forge.example/o/b.git")

	cfg, _ := config.Load()
	cfg.LocalRepos = []string{a, b}
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}

	idx := s.localRemoteIndex()
	if got := idx[normURL("https://forge.example/o/a.git")]; got != a {
		t.Errorf("clone a non indexe : got=%q idx=%v", got, idx)
	}
	if got := idx[normURL("https://forge.example/o/b.git")]; got != b {
		t.Errorf("clone b non indexe : got=%q idx=%v", got, idx)
	}
	// Un remote inconnu n'a pas d'entree.
	if got := idx[normURL("https://forge.example/o/zzz.git")]; got != "" {
		t.Errorf("remote inconnu ne devrait pas etre indexe : %q", got)
	}
}

// TestLocalCloneForRefOffline : la resolution du clone local se fait SANS reseau (repli par suffixe
// owner/repo quand l'instance n'est pas configuree) — socle de la page d'accueil instantanee.
func TestLocalCloneForRefOffline(t *testing.T) {
	if !gitx.Available() {
		t.Skip("git indisponible")
	}
	s := newInTemp(t)
	a := t.TempDir()
	gitRun(t, a, "init")
	gitRun(t, a, "remote", "add", "origin", "https://forge.example/acme/widget.git")
	cfg, _ := config.Load()
	cfg.LocalRepos = []string{a}
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	idx := s.localRemoteIndex()
	if got := s.localCloneForRefOffline(config.RepoRef{Instance: "forge", Owner: "acme", Repo: "widget"}, idx); got != a {
		t.Errorf("resolution hors-ligne : got %q, want %q", got, a)
	}
	if got := s.localCloneForRefOffline(config.RepoRef{Owner: "acme", Repo: "autre"}, idx); got != "" {
		t.Errorf("depot inconnu ne devrait pas resoudre : %q", got)
	}
}

// TestProjectsLight : l'accueil leger renvoie identite + nombre de vitrines, sans reseau.
func TestProjectsLight(t *testing.T) {
	s := newInTemp(t)
	cfg, _ := config.Load()
	cfg.Projects = []config.Project{{
		Name:        "P1",
		Atelier:     config.RepoRef{Instance: "x", Owner: "o", Repo: "r"},
		Productions: []config.RepoRef{{Instance: "x", Owner: "o", Repo: "prod"}},
	}}
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	light := s.ProjectsLight()
	if len(light) != 1 || light[0].Name != "P1" || light[0].Vitrines != 1 || light[0].Atelier.Repo != "r" {
		t.Errorf("ProjectsLight inattendu : %+v", light)
	}
}

// TestProjectsLightRelations : les interrelations dépôt ↔ spoke ↔ KERNEL (1.24.2) sont résolues dans
// les deux sens — sur un KERNEL : spokes[] ; sur un spoke : spoke_kernel + referenced_by[] ; sur un
// dépôt : spoke_ref + spoke_ref_kernel (chaîne dépôt→spoke→KERNEL).
func TestProjectsLightRelations(t *testing.T) {
	if !gitx.Available() {
		t.Skip("git indisponible")
	}
	s := newInTemp(t)
	mk := func(remote string) string {
		d := t.TempDir()
		gitRun(t, d, "init")
		gitRun(t, d, "remote", "add", "origin", remote)
		return d
	}
	kDir := mk("https://forge.example/o/kern.git")
	sDir := mk("https://forge.example/o/spk.git")
	rDir := mk("https://forge.example/o/repo1.git")

	cfg, _ := config.Load()
	cfg.LocalRepos = []string{kDir, sDir, rDir}
	cfg.Projects = []config.Project{
		{Name: "kern", Atelier: config.RepoRef{Owner: "o", Repo: "kern"}},
		{Name: "spk", Atelier: config.RepoRef{Owner: "o", Repo: "spk"}},
		{Name: "repo1", Atelier: config.RepoRef{Owner: "o", Repo: "repo1"}, SpokeRef: "spk"},
	}
	cfg.Kernels = []config.Kernel{{Name: "kern", LocalPath: kDir}}
	cfg.Spokes = []config.Spoke{{Name: "spk", LocalPath: sDir, Kernel: "kern"}}
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}

	byName := map[string]ProjectLightView{}
	for _, v := range s.ProjectsLight() {
		byName[v.Name] = v
	}
	if k := byName["kern"]; !k.Kernel || len(k.Spokes) != 1 || k.Spokes[0] != "spk" {
		t.Errorf("KERNEL kern : spokes attendus [spk], got kernel=%v spokes=%v", k.Kernel, k.Spokes)
	}
	if sp := byName["spk"]; !sp.Spoke || sp.SpokeKernel != "kern" || len(sp.ReferencedBy) != 1 || sp.ReferencedBy[0] != "repo1" {
		t.Errorf("spoke spk : attendu spoke_kernel=kern referenced_by=[repo1], got spoke=%v kernel=%q ref=%v", sp.Spoke, sp.SpokeKernel, sp.ReferencedBy)
	}
	if r := byName["repo1"]; r.SpokeRef != "spk" || r.SpokeRefKernel != "kern" {
		t.Errorf("dépôt repo1 : attendu spoke_ref=spk spoke_ref_kernel=kern, got ref=%q refKernel=%q", r.SpokeRef, r.SpokeRefKernel)
	}
}

// TestWebDAVChainLabAgentDoc : la chaîne de contexte dérive le guide agent de la plateforme lab (1.24.2)
// de l'ORIGINE de la connexion WebDAV (multi-tenant) → <origine>/docs/agent.md, sans réseau.
func TestWebDAVChainLabAgentDoc(t *testing.T) {
	s := newInTemp(t)
	cfg, _ := config.Load()
	cfg.SFTPConns = []config.SFTPConn{{Name: "lab", Host: "https://lab.example.test/dav/", Proto: "webdav"}}
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	ch, err := s.WebDAVChain("lab", "slug-x")
	if err != nil {
		t.Fatal(err)
	}
	if ch.LabAgentDoc != "https://lab.example.test/docs/agent.md" {
		t.Errorf("lab_agent_doc attendu https://lab.example.test/docs/agent.md, got %q", ch.LabAgentDoc)
	}
}
