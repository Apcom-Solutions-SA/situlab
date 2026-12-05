// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

package core

import "testing"

// TestAttachWebDAVPublications vérifie l'appariement projet (atelier) ↔ lien WebDAV inverse :
//   - match par owner/repo quand l'instance connue coïncide (ou est absente) ;
//   - PAS de match quand l'instance connue du lien diffère de celle de l'atelier (homonymes sur
//     deux hôtes) ;
//   - plusieurs publications possibles pour un même projet.
func TestAttachWebDAVPublications(t *testing.T) {
	rows := []ProjectLightView{
		{Name: "MybmApp", Atelier: RepoLine{Instance: "apcom", Owner: "apcom", Repo: "lab-mybmapp"}},
		{Name: "RESOR", Atelier: RepoLine{Instance: "apcom", Owner: "apcom", Repo: "RESOR"}},
		{Name: "Autre", Atelier: RepoLine{Instance: "apcom", Owner: "apcom", Repo: "sans-webdav"}},
		{Name: "Homonyme", Atelier: RepoLine{Instance: "autre-inst", Owner: "apcom", Repo: "lab-mybmapp"}},
	}
	links := []SFTPGitLink{
		{Conn: "lab", Dir: "mybmapp-ch", GitURL: "https://git.apcom.app/apcom/lab-mybmapp.git",
			NormURL: "git.apcom.app/apcom/lab-mybmapp", OwnerRepo: "apcom/lab-mybmapp",
			GitRef: "main", KnownInstance: "apcom", LastGitSync: "2026-12-05T21:57:00Z", Published: true},
		{Conn: "lab", Dir: "resor", GitURL: "https://git.apcom.app/apcom/RESOR.git",
			NormURL: "git.apcom.app/apcom/resor", OwnerRepo: "apcom/resor",
			GitRef: "main", KnownInstance: "apcom", Published: false},
	}

	AttachWebDAVPublications(rows, links)

	// MybmApp : une publication, instance connue coïncide, publiée.
	if n := len(rows[0].WebDAV); n != 1 {
		t.Fatalf("MybmApp : %d publication(s), attendu 1", n)
	}
	if w := rows[0].WebDAV[0]; w.Conn != "lab" || w.Dir != "mybmapp-ch" || !w.Published {
		t.Errorf("MybmApp publication inattendue : %+v", w)
	}
	// RESOR : appariement insensible à la casse (RESOR vs resor), non publiée.
	if n := len(rows[1].WebDAV); n != 1 {
		t.Fatalf("RESOR : %d publication(s), attendu 1", n)
	}
	if rows[1].WebDAV[0].Published {
		t.Errorf("RESOR ne devrait pas être marquée publiée")
	}
	// Autre : aucun lien.
	if n := len(rows[2].WebDAV); n != 0 {
		t.Errorf("Autre : %d publication(s), attendu 0", n)
	}
	// Homonyme : même owner/repo mais AUTRE instance connue → pas d'appariement (anti-collision d'hôtes).
	if n := len(rows[3].WebDAV); n != 0 {
		t.Errorf("Homonyme : %d publication(s), attendu 0 (instance connue différente)", n)
	}
}

// TestAttachWebDAVPublicationsEmpty : robustesse sur entrées vides (aucun panic, aucune mutation).
func TestAttachWebDAVPublicationsEmpty(t *testing.T) {
	AttachWebDAVPublications(nil, nil)
	rows := []ProjectLightView{{Name: "X", Atelier: RepoLine{Owner: "a", Repo: "b"}}}
	AttachWebDAVPublications(rows, nil)
	if len(rows[0].WebDAV) != 0 {
		t.Errorf("aucun lien → aucune publication attendue")
	}
}
