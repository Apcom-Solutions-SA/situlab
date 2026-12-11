// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

package core

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestFlexStr : un identifiant se décode indifféremment d'une chaîne ou d'un nombre JSON.
func TestFlexStr(t *testing.T) {
	var s struct {
		ID flexStr `json:"id"`
	}
	if err := json.Unmarshal([]byte(`{"id":"ab12"}`), &s); err != nil || s.ID != "ab12" {
		t.Fatalf("chaîne : %v / %q", err, s.ID)
	}
	if err := json.Unmarshal([]byte(`{"id":42}`), &s); err != nil || s.ID != "42" {
		t.Fatalf("nombre : %v / %q", err, s.ID)
	}
	if err := json.Unmarshal([]byte(`{"id":null}`), &s); err != nil || s.ID != "" {
		t.Fatalf("null : %v / %q", err, s.ID)
	}
	// Sérialisé en chaîne vers l'UI.
	if b, _ := json.Marshal(flexStr("x9")); string(b) != `"x9"` {
		t.Fatalf("marshal flexStr = %s", b)
	}
}

// TestRetoursStatusAllowed : seuls les statuts du contrat passent.
func TestRetoursStatusAllowed(t *testing.T) {
	for _, ok := range []string{"nouveau", "en_cours", "resolu", "abandonne"} {
		if !retoursStatusAllowed(ok) {
			t.Fatalf("%q devrait être autorisé", ok)
		}
	}
	for _, ko := range []string{"", "resolue", "closed", "NOUVEAU"} {
		if retoursStatusAllowed(ko) {
			t.Fatalf("%q ne devrait PAS être autorisé", ko)
		}
	}
}

// TestOwnerRepoOfURL : extraction owner/repo (minuscules) de diverses formes d'URL.
func TestOwnerRepoOfURL(t *testing.T) {
	cases := map[string]string{
		"https://git.apcom.app/apcom/concordance-front.git": "apcom/concordance-front",
		"https://github.com/Apcom-Solutions-SA/situlab":     "apcom-solutions-sa/situlab",
		"git@git.apcom.app:apcom/vigidata.git":              "apcom/vigidata",
	}
	for in, want := range cases {
		if got := ownerRepoOfURL(in); got != want {
			t.Errorf("ownerRepoOfURL(%q) = %q, attendu %q", in, got, want)
		}
	}
}

// TestRetoursGetDigest : décodage du digest + transmission (auth Basic, chemin) + 404 → notFound.
func TestRetoursGetDigest(t *testing.T) {
	var gotAuth bool
	code := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/espace/retours" {
			w.WriteHeader(http.StatusTeapot)
			return
		}
		u, p, ok := r.BasicAuth()
		gotAuth = ok && u == "cle" && p == "secret"
		if code != http.StatusOK {
			w.WriteHeader(code)
			return
		}
		_, _ = io.WriteString(w, `{"projects":[{"slug":"concordance","name":"Concordance","counts":{"total":5,"nouveau":5,"ouverts":5}}]}`)
	}))
	defer srv.Close()

	var raw struct {
		Projects []RetoursProject `json:"projects"`
	}
	nf, err := retoursGet(srv.URL, "cle", "secret", "/api/espace/retours", &raw)
	if err != nil || nf {
		t.Fatalf("200 : err=%v nf=%v", err, nf)
	}
	if !gotAuth {
		t.Fatal("auth Basic non transmise")
	}
	if len(raw.Projects) != 1 || raw.Projects[0].Slug != "concordance" || raw.Projects[0].Counts.Nouveau != 5 {
		t.Fatalf("digest mal décodé : %+v", raw.Projects)
	}

	code = http.StatusNotFound
	nf, err = retoursGet(srv.URL, "cle", "secret", "/api/espace/retours", &raw)
	if err != nil || !nf {
		t.Fatalf("404 doit donner notFound sans erreur : err=%v nf=%v", err, nf)
	}
}

// TestRetoursPostStatus : transmission (méthode, chemin, auth, corps) + mapping des codes d'erreur.
func TestRetoursPostStatus(t *testing.T) {
	var gotBody map[string]any
	code := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusTeapot)
			return
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotBody)
		if code == http.StatusUnprocessableEntity {
			w.WriteHeader(code)
			_, _ = io.WriteString(w, `{"message":"statut inconnu"}`)
			return
		}
		if code != http.StatusOK {
			w.WriteHeader(code)
			return
		}
		_, _ = io.WriteString(w, `{"ok":true,"thread":{"id":7,"status":"en_cours","status_label":"En cours"}}`)
	}))
	defer srv.Close()

	var resp struct {
		OK     bool         `json:"ok"`
		Thread RetourThread `json:"thread"`
	}
	payload := map[string]any{"status": "en_cours", "author": "Agent Test"}
	if err := retoursPost(srv.URL, "cle", "secret", "/api/espace/retours/7/statut", payload, &resp); err != nil {
		t.Fatalf("200 devrait réussir : %v", err)
	}
	if gotBody["status"] != "en_cours" || gotBody["author"] != "Agent Test" {
		t.Fatalf("corps JSON incorrect : %v", gotBody)
	}
	if resp.Thread.ID != "7" || resp.Thread.Status != "en_cours" {
		t.Fatalf("thread mal décodé (id numérique → flexStr) : %+v", resp.Thread)
	}

	for _, c := range []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusUnprocessableEntity} {
		code = c
		if err := retoursPost(srv.URL, "cle", "secret", "/api/espace/retours/7/statut", payload, nil); err == nil {
			t.Fatalf("code %d devrait donner une erreur", c)
		}
	}
}
