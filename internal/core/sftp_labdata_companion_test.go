// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

package core

import (
	"bytes"
	"encoding/json"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestValidLabdataFilename : un nom de fichier servi est un segment simple, sans séparateur ni remontée.
func TestValidLabdataFilename(t *testing.T) {
	for _, ok := range []string{"photo.jpg", "a_b-c.PNG", "x"} {
		if !validLabdataFilename(ok) {
			t.Fatalf("%q devrait être valide", ok)
		}
	}
	long := strings.Repeat("a", 256)
	for _, ko := range []string{"", "a/b", "..\\x", "../etc", "a..b", "dir/f.png", long} {
		if validLabdataFilename(ko) {
			t.Fatalf("%q ne devrait PAS être valide", ko)
		}
	}
}

// TestLabdataBuildMultipart : champs texte (chaîne telle quelle, non-chaîne en JSON compact) + part fichier.
func TestLabdataBuildMultipart(t *testing.T) {
	fp := filepath.Join(t.TempDir(), "p.txt")
	if err := os.WriteFile(fp, []byte("hello-pig"), 0o644); err != nil {
		t.Fatal(err)
	}
	body, ct, err := labdataBuildMultipart(`{"nom":"Noiraud","age":3,"actif":true}`, []LabdataFileArg{{Field: "photo", Path: fp}})
	if err != nil {
		t.Fatalf("build : %v", err)
	}
	if !strings.HasPrefix(ct, "multipart/form-data") {
		t.Fatalf("content-type = %q", ct)
	}
	_, params, _ := mime.ParseMediaType(ct)
	mr := multipart.NewReader(bytes.NewReader(body), params["boundary"])
	fields := map[string]string{}
	var file string
	for {
		part, e := mr.NextPart()
		if e == io.EOF {
			break
		}
		if e != nil {
			t.Fatalf("part : %v", e)
		}
		data, _ := io.ReadAll(part)
		if part.FileName() != "" {
			if part.FormName() != "photo" {
				t.Fatalf("champ fichier = %q", part.FormName())
			}
			file = string(data)
		} else {
			fields[part.FormName()] = string(data)
		}
	}
	if fields["nom"] != "Noiraud" || fields["age"] != "3" || fields["actif"] != "true" {
		t.Fatalf("champs texte incorrects : %v", fields)
	}
	if file != "hello-pig" {
		t.Fatalf("contenu fichier = %q", file)
	}
	if _, _, e := labdataBuildMultipart("", []LabdataFileArg{{Field: "x", Path: ""}}); e == nil {
		t.Fatal("un chemin vide devrait être refusé")
	}
	if _, _, e := labdataBuildMultipart("[1,2]", []LabdataFileArg{{Field: "x", Path: fp}}); e == nil {
		t.Fatal("un data non-objet devrait être refusé")
	}
}

// respWith fabrique une réponse minimale avec un corps (pour tester le parsing d'erreur sans serveur).
func respWith(code int, s string) *http.Response {
	return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(s))}
}

// TestLabdataErrBody : enveloppe 2.1 {error:{…}}, repli plat {message}, forme {data:{champ:{message}}}.
func TestLabdataErrBody(t *testing.T) {
	_, tgt, _ := labdataErrBody(respWith(404, `{"error":{"code":"not_found","message":"x","target":"collection"}}`))
	if tgt != "collection" {
		t.Fatalf("target = %q", tgt)
	}
	_, _, f := labdataErrBody(respWith(422, `{"error":{"message":"invalide","fields":{"naissance":"requis"}}}`))
	if f["naissance"] != "requis" {
		t.Fatalf("fields = %v", f)
	}
	if m, _, _ := labdataErrBody(respWith(400, `{"message":"plat"}`)); m != "plat" {
		t.Fatalf("message plat = %q", m)
	}
	if _, _, fd := labdataErrBody(respWith(400, `{"data":{"nom":{"message":"trop long"}}}`)); fd["nom"] != "trop long" {
		t.Fatalf("fields (data) = %v", fd)
	}
	// Forme héritée {error:"texte"} (challenge Basic 401/429, hors enveloppe 2.1) : error est une chaîne.
	if m, _, _ := labdataErrBody(respWith(401, `{"error":"Too many attempts"}`)); m != "Too many attempts" {
		t.Fatalf("forme héritée {error:string} = %q", m)
	}
}

// TestLabdataRequestAccepted : 202 Accepted (accusé d'une demande de schéma lab 2.1) = succès, corps décodé.
func TestLabdataRequestAccepted(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusAccepted)
		_, _ = io.WriteString(w, `{"id":"REQ1","status":"pending"}`)
	}))
	defer srv.Close()
	var out struct {
		ID, Status string
	}
	nf, err := labdataRequest(http.MethodPost, srv.URL, "u", "p", "/schema/requests", "application/json", []byte(`{"changes":[]}`), &out)
	if err != nil || nf {
		t.Fatalf("202 : err=%v nf=%v", err, nf)
	}
	if out.ID != "REQ1" || out.Status != "pending" {
		t.Fatalf("202 décodage : %+v", out)
	}
}

// TestLabdataHTTPErrorEnriched : le 404 reflète la cible ; le 422 reflète les erreurs par champ.
func TestLabdataHTTPErrorEnriched(t *testing.T) {
	if e := labdataHTTPError(respWith(http.StatusNotFound, `{"error":{"target":"collection"}}`)); e == nil || !strings.Contains(e.Error(), "collection") {
		t.Fatalf("404 cible : %v", e)
	}
	if e := labdataHTTPError(respWith(http.StatusUnprocessableEntity, `{"error":{"fields":{"naissance":"requis"}}}`)); e == nil || !strings.Contains(e.Error(), "naissance") {
		t.Fatalf("422 champs : %v", e)
	}
	// Sans enveloppe : on retombe sur le message générique (toujours une erreur).
	if e := labdataHTTPError(respWith(http.StatusNotFound, "")); e == nil {
		t.Fatal("404 sans corps doit tout de même être une erreur")
	}
}

// TestLabdataRequestMultipart : la couche réseau transmet le corps multipart + content-type, décode la réponse.
func TestLabdataRequestMultipart(t *testing.T) {
	var gotCT, gotFile string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotCT = r.Header.Get("Content-Type")
		mr, err := r.MultipartReader()
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		for {
			p, e := mr.NextPart()
			if e == io.EOF {
				break
			}
			if e != nil {
				break
			}
			if p.FileName() != "" {
				b, _ := io.ReadAll(p)
				gotFile = string(b)
			}
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"id":"NEW","photo":"p.txt"}`)
	}))
	defer srv.Close()

	fp := filepath.Join(t.TempDir(), "p.txt")
	if err := os.WriteFile(fp, []byte("PIG"), 0o644); err != nil {
		t.Fatal(err)
	}
	body, ct, err := labdataBuildMultipart(`{"nom":"X"}`, []LabdataFileArg{{Field: "photo", Path: fp}})
	if err != nil {
		t.Fatal(err)
	}
	var rec json.RawMessage
	nf, err := labdataRequest(http.MethodPost, srv.URL, "u", "p", "/x", ct, body, &rec)
	if err != nil || nf {
		t.Fatalf("multipart : err=%v nf=%v", err, nf)
	}
	if !strings.HasPrefix(gotCT, "multipart/form-data") {
		t.Fatalf("content-type reçu = %q", gotCT)
	}
	if gotFile != "PIG" {
		t.Fatalf("fichier reçu = %q", gotFile)
	}
	if labdataRecordID(rec) != "NEW" {
		t.Fatalf("réponse mal décodée : %s", rec)
	}
}

// TestLabdataGetBinary : GET binaire renvoie octets + content-type ; le 404 isole notFound.
func TestLabdataGetBinary(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/nope") {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write([]byte{0x89, 0x50, 0x4e})
	}))
	defer srv.Close()

	data, ct, nf, err := labdataGetBinary(srv.URL, "u", "p", "/f.png")
	if err != nil || nf {
		t.Fatalf("200 : err=%v nf=%v", err, nf)
	}
	if ct != "image/png" || len(data) != 3 {
		t.Fatalf("ct=%q len=%d", ct, len(data))
	}
	if _, _, nf2, err2 := labdataGetBinary(srv.URL, "u", "p", "/nope"); !nf2 || err2 == nil {
		t.Fatalf("404 : nf=%v err=%v", nf2, err2)
	}
}
