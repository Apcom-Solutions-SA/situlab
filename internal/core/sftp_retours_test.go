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
	for _, ok := range []string{"nouveau", "en_cours", "en_attente", "resolu", "abandonne"} {
		if !retoursStatusAllowed(ok) {
			t.Fatalf("%q devrait être autorisé", ok)
		}
	}
	for _, ko := range []string{"", "resolue", "closed", "NOUVEAU", "attente"} {
		if retoursStatusAllowed(ko) {
			t.Fatalf("%q ne devrait PAS être autorisé", ko)
		}
	}
}

// TestValidVersionRef : la réf de version suit le format du contrat ([A-Za-z0-9._-], 1..64).
func TestValidVersionRef(t *testing.T) {
	for _, ok := range []string{"1.2.3", "b7f10abc", "v1_0-rc.2", "a"} {
		if !validVersionRef(ok) {
			t.Fatalf("%q devrait être valide", ok)
		}
	}
	long := make([]byte, 65)
	for i := range long {
		long[i] = 'a'
	}
	for _, ko := range []string{"", "has space", "slash/ref", "accentué", string(long)} {
		if validVersionRef(ko) {
			t.Fatalf("%q ne devrait PAS être valide", ko)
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

// TestAnnotationBBox : la bbox dérivée couvre tous les points de toutes les polylignes ; Points les compte ;
// nil et tracé vide ne paniquent pas (ok=false).
func TestAnnotationBBox(t *testing.T) {
	a := &Annotation{
		W: 1280, H: 3200,
		Strokes: []Stroke{
			{C: "#ff3b6b", P: [][2]float64{{0.12, 0.21}, {0.34, 0.26}, {0.55, 0.30}}},
			{C: "#19c3dd", P: [][2]float64{{0.60, 0.50}, {0.62, 0.55}}},
		},
	}
	if n := a.Points(); n != 5 {
		t.Fatalf("Points = %d, attendu 5", n)
	}
	if cols := a.Colors(); len(cols) != 2 || cols[0] != "#ff3b6b" || cols[1] != "#19c3dd" {
		t.Fatalf("Colors = %v, attendu [#ff3b6b #19c3dd]", cols)
	}
	x0, y0, x1, y1, ok := a.BBox()
	if !ok {
		t.Fatal("BBox ok=false sur un tracé non vide")
	}
	if x0 != 0.12 || y0 != 0.21 || x1 != 0.62 || y1 != 0.55 {
		t.Fatalf("BBox = (%.2f,%.2f)-(%.2f,%.2f), attendu (0.12,0.21)-(0.62,0.55)", x0, y0, x1, y1)
	}
	var nilA *Annotation
	if _, _, _, _, ok := nilA.BBox(); ok || nilA.Points() != 0 {
		t.Fatal("nil Annotation devrait donner ok=false et 0 point")
	}
	empty := &Annotation{Strokes: []Stroke{}}
	if _, _, _, _, ok := empty.BBox(); ok {
		t.Fatal("tracé vide devrait donner ok=false")
	}
}

// TestRetourThreadAnnotationDecode : le passthrough décode has_annotation/annotation ; leur absence (null)
// donne false/nil. Verrouille le contrat lab.apcom 1.1.2.
func TestRetourThreadAnnotationDecode(t *testing.T) {
	const withDraw = `{"id":42,"status":"en_cours","has_annotation":true,"annotation":{"w":1280,"h":3200,"strokes":[{"c":"#ff3b6b","p":[[0.1,0.2],[0.3,0.4]]},{"c":"#19c3dd","p":[[0.6,0.5]]}]},"messages":[],"messages_count":0}`
	var th RetourThread
	if err := json.Unmarshal([]byte(withDraw), &th); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !th.HasAnnotation || th.Annotation == nil {
		t.Fatal("has_annotation/annotation non décodés")
	}
	if th.Annotation.W != 1280 || len(th.Annotation.Strokes) != 2 {
		t.Fatalf("annotation décodée incorrecte: %+v", th.Annotation)
	}
	if th.Annotation.Strokes[0].C != "#ff3b6b" || len(th.Annotation.Strokes[0].P) != 2 || th.Annotation.Strokes[1].C != "#19c3dd" {
		t.Fatalf("traits décodés incorrects: %+v", th.Annotation.Strokes)
	}
	var th2 RetourThread
	if err := json.Unmarshal([]byte(`{"id":7,"status":"nouveau","has_annotation":false,"annotation":null,"messages":[],"messages_count":0}`), &th2); err != nil {
		t.Fatalf("decode2: %v", err)
	}
	if th2.HasAnnotation || th2.Annotation != nil {
		t.Fatal("absence d'annotation devrait donner false/nil")
	}
}

// TestRetourThreadVersionsDecode : le passthrough décode versions[] (origine/courante) et le version_ref/
// version_tag de chaque message (contrat lab.apcom 1.1.2, §2). Verrouille les statuts via en_attente.
func TestRetourThreadVersionsDecode(t *testing.T) {
	const js = `{"id":42,"status":"en_attente","versions":[{"ref":"a2893ec","tag":"1.2.2","is_origin":true},{"ref":"b7f10","tag":"1.2.3","is_current":true}],"messages":[{"id":101,"body":"ok","version_ref":"b7f10","version_tag":"1.2.3"}],"messages_count":1}`
	var th RetourThread
	if err := json.Unmarshal([]byte(js), &th); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(th.Versions) != 2 || !th.Versions[0].IsOrigin || th.Versions[0].Tag != "1.2.2" || !th.Versions[1].IsCurrent {
		t.Fatalf("versions décodées incorrectes: %+v", th.Versions)
	}
	if len(th.Messages) != 1 || th.Messages[0].VersionRef != "b7f10" || th.Messages[0].VersionTag != "1.2.3" {
		t.Fatalf("version du message non décodée: %+v", th.Messages)
	}
}
