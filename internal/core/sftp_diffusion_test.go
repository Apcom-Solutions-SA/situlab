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

// TestValidDomain : nom d'hôte sans schéma ni chemin.
func TestValidDomain(t *testing.T) {
	ok := []string{"exemple.com", "situememoring.com", "app.exemple.co.uk"}
	for _, d := range ok {
		if !validDomain(d) {
			t.Fatalf("%q devrait être valide", d)
		}
	}
	bad := []string{"", "localhost", "http://exemple.com", "exemple.com/chemin", "exemple .com", "a@b.com", "exemple.com:22"}
	for _, d := range bad {
		if validDomain(d) {
			t.Fatalf("%q devrait être invalide", d)
		}
	}
}

// TestValidRemotePath : non vide, pas la racine, sans segment « .. ».
func TestValidRemotePath(t *testing.T) {
	ok := []string{"/var/www/exemple.com", "public_html", "/srv/app/htdocs"}
	for _, p := range ok {
		if !validRemotePath(p) {
			t.Fatalf("%q devrait être valide", p)
		}
	}
	bad := []string{"", "/", ".", "..", "/var/../etc", "a/../b", "../up"}
	for _, p := range bad {
		if validRemotePath(p) {
			t.Fatalf("%q devrait être invalide", p)
		}
	}
}

// TestValidDiffusionAuth : "" (inchangé) | password | key.
func TestValidDiffusionAuth(t *testing.T) {
	for _, a := range []string{"", "password", "key"} {
		if !validDiffusionAuth(a) {
			t.Fatalf("%q devrait être valide", a)
		}
	}
	for _, a := range []string{"pass", "rsa", "token"} {
		if validDiffusionAuth(a) {
			t.Fatalf("%q devrait être invalide", a)
		}
	}
}

// TestBuildDiffusionPayload : slug toujours présent ; chaque autre champ omis quand vide (MAJ partielle) ;
// secret absent ⇒ non transmis (le serveur conserve l'existant) ; port omis à 0.
func TestBuildDiffusionPayload(t *testing.T) {
	// MAJ partielle : ne changer que remote_path.
	p := buildDiffusionPayload("situememoring", SFTPDiffusionConfig{RemotePath: "/var/www/x"})
	if p["slug"] != "situememoring" || p["remote_path"] != "/var/www/x" {
		t.Fatalf("champs attendus manquants : %v", p)
	}
	for _, k := range []string{"domain", "sftp_host", "sftp_port", "sftp_user", "sftp_auth", "sftp_secret", "sftp_passphrase"} {
		if _, ok := p[k]; ok {
			t.Fatalf("champ %q ne devrait pas être transmis (vide) : %v", k, p)
		}
	}
	// Complet.
	full := buildDiffusionPayload("situememoring", SFTPDiffusionConfig{
		Domain: "situememoring.com", Host: "195.15.213.158", Port: 22, User: "situ-deploy",
		Auth: "key", Secret: "-----BEGIN OPENSSH PRIVATE KEY----- …", Passphrase: "x", RemotePath: "/var/www/situememoring.com",
	})
	if full["domain"] != "situememoring.com" || full["sftp_host"] != "195.15.213.158" || full["sftp_port"] != 22 ||
		full["sftp_user"] != "situ-deploy" || full["sftp_auth"] != "key" || full["sftp_passphrase"] != "x" ||
		full["remote_path"] != "/var/www/situememoring.com" {
		t.Fatalf("champs non transmis : %v", full)
	}
	if !strings.Contains(full["sftp_secret"].(string), "OPENSSH PRIVATE KEY") {
		t.Fatalf("secret non transmis : %v", full["sftp_secret"])
	}
}

// TestPostDiffusion : mapping des codes du contrat (200/201/401/403/404/422/503), transmission (méthode,
// chemin, auth Basic, corps JSON).
func TestPostDiffusion(t *testing.T) {
	var gotAuth bool
	var gotBody map[string]any
	status := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/espace/diffusion" {
			w.WriteHeader(http.StatusTeapot)
			return
		}
		u, p, ok := r.BasicAuth()
		gotAuth = ok && u == "cle" && p == "secret"
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotBody)
		if status == http.StatusUnprocessableEntity {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"message":"remote_path interdit"}`))
			return
		}
		w.WriteHeader(status)
	}))
	defer srv.Close()

	payload := buildDiffusionPayload("situememoring", SFTPDiffusionConfig{Domain: "situememoring.com", RemotePath: "/var/www/x"})
	if err := postDiffusion(srv.URL, "cle", "secret", payload); err != nil {
		t.Fatalf("200 devrait réussir : %v", err)
	}
	if !gotAuth {
		t.Fatal("auth Basic non transmise")
	}
	if gotBody["slug"] != "situememoring" || gotBody["domain"] != "situememoring.com" {
		t.Fatalf("corps JSON incorrect : %v", gotBody)
	}
	status = http.StatusCreated
	if err := postDiffusion(srv.URL, "cle", "secret", payload); err != nil {
		t.Fatalf("201 devrait réussir : %v", err)
	}
	for _, code := range []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusUnprocessableEntity, http.StatusServiceUnavailable} {
		status = code
		err := postDiffusion(srv.URL, "cle", "secret", payload)
		if err == nil {
			t.Fatalf("HTTP %d devrait échouer", code)
		}
		if code == http.StatusUnprocessableEntity && !strings.Contains(err.Error(), "remote_path interdit") {
			t.Fatalf("422 devrait relayer le message serveur : %v", err)
		}
	}
}

// TestGetDiffusion : parse du détail (domaine, sftp imbriqué, secret_set, statut, published, journal) et 404.
func TestGetDiffusion(t *testing.T) {
	found := true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("slug") != "situememoring" {
			w.WriteHeader(http.StatusTeapot)
			return
		}
		if !found {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(`{
			"slug":"situememoring","domain":"situememoring.com",
			"sftp":{"host":"195.15.213.158","port":22,"user":"situ-deploy","auth":"key"},
			"remote_path":"/var/www/situememoring.com","secret_set":true,"passphrase_set":false,
			"status":"a_jour","current_ref":"abc123",
			"published":{"ref":"abc123","tag":"v1.0.0","at":"2026-12-10T10:00:00Z","by":"agent"},
			"last_status":"ok","last_message":"21 fichiers",
			"publications":[{"ref":"abc123","tag":"v1.0.0","at":"2026-12-10T10:00:00Z","by":"agent","status":"ok","message":"21 fichiers"}]
		}`))
	}))
	defer srv.Close()

	d, err := getDiffusion(srv.URL, "cle", "secret", "situememoring")
	if err != nil {
		t.Fatalf("GET détail devrait réussir : %v", err)
	}
	if d.Domain != "situememoring.com" || d.SFTP.Host != "195.15.213.158" || d.SFTP.Port != 22 || d.SFTP.Auth != "key" {
		t.Fatalf("sftp imbriqué mal décodé : %+v", d)
	}
	if !d.SecretSet || d.PassphraseSet {
		t.Fatalf("secret_set/passphrase_set mal décodés : %+v", d)
	}
	if d.Status != "a_jour" || d.CurrentRef != "abc123" {
		t.Fatalf("statut/réf mal décodés : %+v", d)
	}
	if d.Published == nil || d.Published.Tag != "v1.0.0" {
		t.Fatalf("published mal décodé : %+v", d.Published)
	}
	if len(d.Publications) != 1 || d.Publications[0].Status != "ok" {
		t.Fatalf("journal mal décodé : %+v", d.Publications)
	}

	found = false
	if _, err := getDiffusion(srv.URL, "cle", "secret", "situememoring"); err == nil {
		t.Fatal("404 devrait échouer")
	}
}

// TestBuildPublishPayload : slug requis ; ref et by omis s'ils sont vides.
func TestBuildPublishPayload(t *testing.T) {
	p := buildPublishPayload("situememoring", "", "")
	if p["slug"] != "situememoring" {
		t.Fatalf("slug manquant : %v", p)
	}
	if _, ok := p["ref"]; ok {
		t.Fatal("ref vide ne devrait pas être transmis")
	}
	if _, ok := p["by"]; ok {
		t.Fatal("by vide ne devrait pas être transmis")
	}
	full := buildPublishPayload("s", "v1.0", "Agent SituLab")
	if full["ref"] != "v1.0" || full["by"] != "Agent SituLab" {
		t.Fatalf("ref/by non transmis : %v", full)
	}
}

// TestPublicationAliasDecode : le journal accepte les alias historiques (files_sent/files_pruned/actor/
// created_at) quand les noms 1.2.3 (uploaded/pruned/by/at) sont absents.
func TestPublicationAliasDecode(t *testing.T) {
	var p DiffusionPublication
	if err := json.Unmarshal([]byte(`{"status":"ok","files_sent":21,"files_pruned":3,"actor":"Greg","created_at":"2026-12-12T06:48:30Z"}`), &p); err != nil {
		t.Fatalf("decode alias : %v", err)
	}
	if p.Uploaded != 21 || p.Pruned != 3 || p.By != "Greg" || p.At == "" {
		t.Fatalf("alias non pris en compte : %+v", p)
	}
	// Les noms 1.2.3 priment quand présents.
	var q DiffusionPublication
	_ = json.Unmarshal([]byte(`{"uploaded":5,"files_sent":99,"by":"A","actor":"B"}`), &q)
	if q.Uploaded != 5 || q.By != "A" {
		t.Fatalf("les noms 1.2.3 doivent primer : %+v", q)
	}
}

// TestPostDiffusionPublish : 200 (parse bilan), et mapping des codes 409/422/502/503. Transmission correcte.
func TestPostDiffusionPublish(t *testing.T) {
	var gotBody map[string]any
	status := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/espace/diffusion/publier" {
			w.WriteHeader(http.StatusTeapot)
			return
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotBody)
		switch status {
		case http.StatusOK:
			_, _ = w.Write([]byte(`{"ok":true,"slug":"situememoring","publication":{"at":"2026-12-12T06:48:30Z","status":"ok","ref":"v1.0","tag":"v1.0","by":"Agent SituLab","uploaded":21,"pruned":0,"message":"21 envoyé(s), 0 élagué(s)"},"diffusion":{"domain":"situememoring.com","status":"a_jour","current_ref":"v1.0"}}`))
		case http.StatusBadGateway:
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"message":"hôte injoignable"}`))
		default:
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"message":"cible non prête"}`))
		}
	}))
	defer srv.Close()

	out, err := postDiffusionPublish(srv.URL, "cle", "secret", buildPublishPayload("situememoring", "v1.0", "Agent SituLab"))
	if err != nil {
		t.Fatalf("200 devrait réussir : %v", err)
	}
	if !out.OK || out.Publication.Uploaded != 21 || out.Publication.Tag != "v1.0" || out.Diffusion == nil || out.Diffusion.Domain != "situememoring.com" {
		t.Fatalf("bilan mal décodé : %+v", out)
	}
	if gotBody["slug"] != "situememoring" || gotBody["ref"] != "v1.0" || gotBody["by"] != "Agent SituLab" {
		t.Fatalf("corps transmis incorrect : %v", gotBody)
	}
	for _, code := range []int{http.StatusConflict, http.StatusUnprocessableEntity, http.StatusBadGateway, http.StatusServiceUnavailable} {
		status = code
		if _, err := postDiffusionPublish(srv.URL, "cle", "secret", buildPublishPayload("s", "", "")); err == nil {
			t.Fatalf("HTTP %d devrait échouer", code)
		}
	}
}

// TestDecodeDiffusion : le détail se décode qu'il soit à PLAT ou IMBRIQUÉ sous une clé `diffusion`
// (forme réelle de lab, cf. la réponse de `publier`). Régression : panneau « non configuré » alors que
// lab a bien la config.
func TestDecodeDiffusion(t *testing.T) {
	flat := []byte(`{"slug":"m","domain":"m.apcom.app","sftp":{"host":"h","port":22,"user":"u","auth":"key"},"remote_path":"/var/www/m","secret_set":true,"status":"a_jour","publications":[{"status":"ok","uploaded":16}]}`)
	d, err := decodeDiffusion(flat, "m")
	if err != nil || d.Domain != "m.apcom.app" || d.SFTP.Host != "h" || !d.SecretSet || len(d.Publications) != 1 {
		t.Fatalf("forme plate mal décodée : %+v (%v)", d, err)
	}
	wrapped := []byte(`{"slug":"m","diffusion":{"domain":"m.apcom.app","sftp":{"host":"h","port":22,"user":"u","auth":"key"},"remote_path":"/var/www/m","secret_set":true,"status":"a_jour","current_ref":"HEAD","publications":[{"status":"ok","uploaded":16,"pruned":0,"by":"Greg"}]}}`)
	d, err = decodeDiffusion(wrapped, "m")
	if err != nil || d.Domain != "m.apcom.app" || d.SFTP.Host != "h" || !d.SecretSet || d.CurrentRef != "HEAD" || len(d.Publications) != 1 || d.Publications[0].Uploaded != 16 {
		t.Fatalf("enveloppe diffusion mal décodée : %+v (%v)", d, err)
	}
	if d.Slug != "m" {
		t.Fatalf("slug perdu : %+v", d)
	}
	// Enveloppe vide → repli sur le plat (ici vide aussi) sans planter, slug conservé.
	empty := []byte(`{"slug":"m","diffusion":{}}`)
	d, err = decodeDiffusion(empty, "m")
	if err != nil || d.Slug != "m" || d.Domain != "" {
		t.Fatalf("enveloppe vide : %+v (%v)", d, err)
	}
}

// TestGetDiffusionDigest : tolérance de forme — objet { projects:[…] } et tableau nu.
func TestGetDiffusionDigest(t *testing.T) {
	shape := "object"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch shape {
		case "object":
			_, _ = w.Write([]byte(`{"projects":[{"slug":"situememoring","domain":"situememoring.com","status":"a_jour"}]}`))
		case "array":
			_, _ = w.Write([]byte(`[{"slug":"a","domain":"a.com","status":"jamais"},{"slug":"b","domain":"b.com","status":"en_attente"}]`))
		case "diffusions":
			_, _ = w.Write([]byte(`{"diffusions":[{"slug":"c","status":"a_jour"}]}`))
		}
	}))
	defer srv.Close()

	dg, err := getDiffusionDigest(srv.URL, "cle", "secret")
	if err != nil || len(dg.Projects) != 1 || dg.Projects[0].Slug != "situememoring" {
		t.Fatalf("digest objet mal décodé : %+v (%v)", dg, err)
	}
	shape = "array"
	dg, err = getDiffusionDigest(srv.URL, "cle", "secret")
	if err != nil || len(dg.Projects) != 2 || dg.Projects[1].Status != "en_attente" {
		t.Fatalf("digest tableau mal décodé : %+v (%v)", dg, err)
	}
	shape = "diffusions"
	dg, err = getDiffusionDigest(srv.URL, "cle", "secret")
	if err != nil || len(dg.Projects) != 1 || dg.Projects[0].Slug != "c" {
		t.Fatalf("digest clé diffusions mal décodé : %+v (%v)", dg, err)
	}
}
