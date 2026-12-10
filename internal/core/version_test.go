// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

package core

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestVersionRef : le <ref> du contrat T5 = SHA court 12 pour un commit, nom de tag sluggifié pour un
// tag, toujours conforme au motif [A-Za-z0-9._-]{1,64}.
func TestVersionRef(t *testing.T) {
	// Commit : SHA court ramené en minuscules.
	if got, err := versionRef("", "A1B2C3D4E5F6"); err != nil || got != "a1b2c3d4e5f6" {
		t.Fatalf("versionRef(commit) = %q, %v", got, err)
	}
	// Tag propre : conservé tel quel.
	if got, err := versionRef("v1.2.3", "deadbeef0000"); err != nil || got != "v1.2.3" {
		t.Fatalf("versionRef(tag) = %q, %v", got, err)
	}
	// Tag avec caractères interdits : sluggifié, bords nettoyés.
	if got, err := versionRef("release/2026 final!", ""); err != nil || got != "release-2026-final" {
		t.Fatalf("versionRef(tag sale) = %q, %v", got, err)
	}
	// Tirets de bord supprimés.
	if got, _ := versionRef("--weird--", ""); got != "weird" {
		t.Fatalf("bords non nettoyés : %q", got)
	}
	// Tag vide de sens : erreur.
	if _, err := versionRef("***", ""); err == nil {
		t.Fatal("un tag non convertible devrait échouer")
	}
	// Ni tag ni SHA : erreur.
	if _, err := versionRef("", ""); err == nil {
		t.Fatal("sans tag ni SHA court devrait échouer")
	}
	// Troncature à 64.
	long := strings.Repeat("a", 80)
	if got, _ := versionRef(long, ""); len(got) != 64 {
		t.Fatalf("un tag trop long devrait être tronqué à 64, len = %d", len(got))
	}
}

// TestBuildVersionPayload : slug + ref + is_current toujours présents ; le reste omis quand vide.
func TestBuildVersionPayload(t *testing.T) {
	p := buildVersionPayload("concordance", "v1.2.3", "", "", "", true)
	if p["slug"] != "concordance" || p["ref"] != "v1.2.3" || p["is_current"] != true {
		t.Fatalf("champs requis manquants : %v", p)
	}
	if _, ok := p["label"]; ok {
		t.Fatal("label vide ne devrait pas être envoyé")
	}
	if _, ok := p["author"]; ok {
		t.Fatal("author vide ne devrait pas être envoyé")
	}
	full := buildVersionPayload("c", "r", "ma version", "T", "2026-12-10T10:00:00Z", false)
	if full["label"] != "ma version" || full["author"] != "T" || full["committed_at"] != "2026-12-10T10:00:00Z" {
		t.Fatalf("champs optionnels non transmis : %v", full)
	}
	if full["is_current"] != false {
		t.Fatalf("is_current devrait valoir false : %v", full)
	}
}

// TestPostVersion : mapping des codes du contrat (200/201/401/403/404/422), transmission correcte
// (méthode, chemin, auth Basic, corps JSON) et idempotence (ré-enregistrer (slug,ref) reste 200).
func TestPostVersion(t *testing.T) {
	var gotAuth bool
	var gotBody map[string]any
	status := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/espace/version" {
			w.WriteHeader(http.StatusTeapot)
			return
		}
		u, p, ok := r.BasicAuth()
		gotAuth = ok && u == "cle" && p == "secret"
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotBody)
		if status == http.StatusUnprocessableEntity {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"message":"ref déjà utilisée par un autre commit"}`))
			return
		}
		w.WriteHeader(status)
	}))
	defer srv.Close()

	payload := buildVersionPayload("concordance", "v1.2.3", "note", "T", "2026-12-10T10:00:00Z", true)

	// 200 : succès + vérification de la transmission.
	if err := postVersion(srv.URL, "cle", "secret", payload); err != nil {
		t.Fatalf("200 devrait réussir : %v", err)
	}
	if !gotAuth {
		t.Fatal("auth Basic non transmise correctement")
	}
	if gotBody["slug"] != "concordance" || gotBody["ref"] != "v1.2.3" {
		t.Fatalf("corps JSON incorrect : %v", gotBody)
	}
	// Idempotence : même (slug,ref) renvoyé 200 → toujours nil.
	if err := postVersion(srv.URL, "cle", "secret", payload); err != nil {
		t.Fatalf("ré-enregistrement idempotent devrait réussir : %v", err)
	}
	// 201 : créé → nil.
	status = http.StatusCreated
	if err := postVersion(srv.URL, "cle", "secret", payload); err != nil {
		t.Fatalf("201 devrait réussir : %v", err)
	}
	// Codes d'erreur : message clair, non vide.
	for _, code := range []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusUnprocessableEntity} {
		status = code
		err := postVersion(srv.URL, "cle", "secret", payload)
		if err == nil {
			t.Fatalf("HTTP %d devrait échouer", code)
		}
		if code == http.StatusUnprocessableEntity && !strings.Contains(err.Error(), "ref déjà utilisée") {
			t.Fatalf("422 devrait relayer le message serveur : %v", err)
		}
	}
}

// TestGetVersionIndex : parse de l'index (slug, current_ref, versions) et code 404.
func TestGetVersionIndex(t *testing.T) {
	ok := true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.URL.Query().Get("slug") != "concordance" {
			w.WriteHeader(http.StatusUnprocessableEntity)
			return
		}
		_, _ = w.Write([]byte(`{"slug":"concordance","current_ref":"a1b2c3d4e5f6","versions":[
			{"ref":"a1b2c3d4e5f6","label":"init","is_current":true},
			{"ref":"v1.0.0","label":"release"}]}`))
	}))
	defer srv.Close()

	idx, err := getVersionIndex(srv.URL, "cle", "secret", "concordance")
	if err != nil {
		t.Fatalf("index : %v", err)
	}
	if idx.Slug != "concordance" || idx.CurrentRef != "a1b2c3d4e5f6" {
		t.Fatalf("index mal parsé : %+v", idx)
	}
	if len(idx.Versions) != 2 || idx.Versions[0].Ref != "a1b2c3d4e5f6" || !idx.Versions[0].IsCurrent {
		t.Fatalf("versions mal parsées : %+v", idx.Versions)
	}
	ok = false
	if _, err := getVersionIndex(srv.URL, "cle", "secret", "concordance"); err == nil {
		t.Fatal("404 devrait échouer")
	}
}
