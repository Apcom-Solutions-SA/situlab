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

// TestValidLabdataColl : un nom de collection est [A-Za-z0-9_], 1..64.
func TestValidLabdataColl(t *testing.T) {
	for _, ok := range []string{"tasks", "Clients_2026", "a", "x_y_z"} {
		if !validLabdataColl(ok) {
			t.Fatalf("%q devrait être valide", ok)
		}
	}
	long := make([]byte, 65)
	for i := range long {
		long[i] = 'a'
	}
	for _, ko := range []string{"", "a-b", "has space", "coll/evil", "accentué", "a.b", string(long)} {
		if validLabdataColl(ko) {
			t.Fatalf("%q ne devrait PAS être valide", ko)
		}
	}
}

// TestValidLabdataID : un identifiant d'enregistrement est [A-Za-z0-9_-], 1..255.
func TestValidLabdataID(t *testing.T) {
	for _, ok := range []string{"RECORD000000001", "a", "abc-123_DEF"} {
		if !validLabdataID(ok) {
			t.Fatalf("%q devrait être valide", ok)
		}
	}
	long := make([]byte, 256)
	for i := range long {
		long[i] = 'a'
	}
	for _, ko := range []string{"", "a/b", "../etc", "a b", string(long)} {
		if validLabdataID(ko) {
			t.Fatalf("%q ne devrait PAS être valide", ko)
		}
	}
}

// TestLabdataJSONObject : seul un OBJET JSON passe ; tableau/scalaire/vide sont refusés ; la sortie est
// ré-encodée (compacte, clés préservées).
func TestLabdataJSONObject(t *testing.T) {
	b, err := labdataJSONObject(`{"title":"x","done":false,"n":3}`)
	if err != nil {
		t.Fatalf("objet valide refusé : %v", err)
	}
	var m map[string]any
	if json.Unmarshal(b, &m) != nil || m["title"] != "x" || m["done"] != false {
		t.Fatalf("ré-encodage incorrect : %s", b)
	}
	for _, ko := range []string{"", "   ", "[1,2,3]", `"str"`, "42", "true", "{bad", "null"} {
		if _, err := labdataJSONObject(ko); err == nil {
			t.Fatalf("%q devrait être refusé", ko)
		}
	}
}

// TestLabdataAppBase : le slug est échappé dans le chemin (segment d'URL).
func TestLabdataAppBase(t *testing.T) {
	if got := labdataAppBase("concordance"); got != "/api/espace/app/concordance" {
		t.Fatalf("base = %q", got)
	}
	if got := labdataAppBase("a b/c"); got != "/api/espace/app/a%20b%2Fc" {
		t.Fatalf("slug non échappé : %q", got)
	}
}

// TestLabdataRecordID : extraction best-effort du champ id (absent → "").
func TestLabdataRecordID(t *testing.T) {
	if id := labdataRecordID(json.RawMessage(`{"id":"R1","title":"x"}`)); id != "R1" {
		t.Fatalf("id = %q", id)
	}
	if id := labdataRecordID(json.RawMessage(`{"title":"x"}`)); id != "" {
		t.Fatalf("id attendu vide, obtenu %q", id)
	}
	if id := labdataRecordID(json.RawMessage(`pas du json`)); id != "" {
		t.Fatalf("json invalide devrait donner \"\" : %q", id)
	}
}

// TestLabdataDoGet : GET authentifié (Basic), bon chemin/méthode, décodage d'une page PocketBase.
func TestLabdataDoGet(t *testing.T) {
	var gotAuth bool
	var gotPath, gotMethod string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, p, ok := r.BasicAuth()
		gotAuth = ok && u == "cle" && p == "secret"
		gotPath, gotMethod = r.URL.RequestURI(), r.Method
		_, _ = io.WriteString(w, `{"page":1,"perPage":30,"totalItems":2,"totalPages":1,"items":[{"id":"A","t":"x"},{"id":"B"}]}`)
	}))
	defer srv.Close()

	var raw struct {
		Page       int               `json:"page"`
		TotalItems int               `json:"totalItems"`
		Items      []json.RawMessage `json:"items"`
	}
	nf, err := labdataDo(http.MethodGet, srv.URL, "cle", "secret", "/api/espace/app/x/collections/tasks/records?page=1", nil, &raw)
	if err != nil || nf {
		t.Fatalf("200 : err=%v nf=%v", err, nf)
	}
	if !gotAuth {
		t.Fatal("auth Basic non transmise")
	}
	if gotMethod != http.MethodGet || gotPath != "/api/espace/app/x/collections/tasks/records?page=1" {
		t.Fatalf("méthode/chemin inattendus : %s %s", gotMethod, gotPath)
	}
	if raw.Page != 1 || raw.TotalItems != 2 || len(raw.Items) != 2 {
		t.Fatalf("page mal décodée : %+v", raw)
	}
}

// TestLabdataDoWriteBody : POST transmet le corps + Content-Type, et décode l'enregistrement renvoyé.
// 201 Created est accepté au même titre que 200.
func TestLabdataDoWriteBody(t *testing.T) {
	var gotCT string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusTeapot)
			return
		}
		gotCT = r.Header.Get("Content-Type")
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotBody)
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"id":"NEW1","title":"x"}`)
	}))
	defer srv.Close()

	var rec json.RawMessage
	nf, err := labdataDo(http.MethodPost, srv.URL, "cle", "secret", "/api/espace/app/x/collections/tasks/records", []byte(`{"title":"x"}`), &rec)
	if err != nil || nf {
		t.Fatalf("201 : err=%v nf=%v", err, nf)
	}
	if gotCT != "application/json" {
		t.Fatalf("Content-Type = %q", gotCT)
	}
	if gotBody["title"] != "x" {
		t.Fatalf("corps non transmis : %v", gotBody)
	}
	if labdataRecordID(rec) != "NEW1" {
		t.Fatalf("enregistrement mal décodé : %s", rec)
	}
}

// TestLabdataDoDeleteNoBody : DELETE sans corps réussit sur 204 No Content (out nil).
func TestLabdataDoDeleteNoBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete {
			w.WriteHeader(http.StatusTeapot)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	if nf, err := labdataDo(http.MethodDelete, srv.URL, "cle", "secret", "/api/espace/app/x/collections/tasks/records/R1", nil, nil); err != nil || nf {
		t.Fatalf("204 devrait réussir : err=%v nf=%v", err, nf)
	}
}

// TestLabdataDoErrorMapping : chaque code du contrat donne une erreur ; 404 isole notFound=true.
func TestLabdataDoErrorMapping(t *testing.T) {
	code := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if code == http.StatusUnprocessableEntity {
			w.WriteHeader(code)
			_, _ = io.WriteString(w, `{"message":"champ requis manquant"}`)
			return
		}
		w.WriteHeader(code)
	}))
	defer srv.Close()

	for _, c := range []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusConflict, http.StatusServiceUnavailable, http.StatusUnprocessableEntity, http.StatusBadRequest} {
		code = c
		nf, err := labdataDo(http.MethodGet, srv.URL, "cle", "secret", "/x", nil, nil)
		if err == nil {
			t.Fatalf("code %d devrait donner une erreur", c)
		}
		if nf {
			t.Fatalf("code %d ne devrait pas être notFound", c)
		}
	}
	// 404 : notFound=true ET une erreur explicite (l'appelant décide quoi en faire).
	code = http.StatusNotFound
	nf, err := labdataDo(http.MethodGet, srv.URL, "cle", "secret", "/x", nil, nil)
	if !nf || err == nil {
		t.Fatalf("404 doit donner notFound=true et une erreur : nf=%v err=%v", nf, err)
	}
}
