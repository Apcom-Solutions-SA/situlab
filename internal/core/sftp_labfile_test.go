// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

package core

import (
	"net/http"
	"strings"
	"testing"
)

// TestCleanLabRelPath : bornage des chemins servis — antislashs normalisés, slash de tête retiré, remontée
// refusée, racine refusée.
func TestCleanLabRelPath(t *testing.T) {
	ok := map[string]string{
		"index.html":          "index.html",
		"/css/site.css":       "css/site.css",
		"docs\\projet\\x.md":  "docs/projet/x.md",
		" assets/img/a.png ":  "assets/img/a.png",
		"a/./b.txt":           "a/b.txt",
		".versions/v1/x.html": ".versions/v1/x.html", // propre ici ; le refus .versions se fait à l'écriture
	}
	for in, want := range ok {
		got, err := cleanLabRelPath(in)
		if err != nil {
			t.Errorf("cleanLabRelPath(%q) erreur inattendue : %v", in, err)
			continue
		}
		if got != want {
			t.Errorf("cleanLabRelPath(%q) = %q, attendu %q", in, got, want)
		}
	}
	bad := []string{"", "   ", "/", ".", "..", "../secret", "a/../../b", "x/.."}
	for _, in := range bad {
		if got, err := cleanLabRelPath(in); err == nil {
			t.Errorf("cleanLabRelPath(%q) devrait échouer, a renvoyé %q", in, got)
		}
	}
}

// TestIsVersionsPath : l'espace réservé des versions publiées est reconnu (refus en écriture/réorganisation).
func TestIsVersionsPath(t *testing.T) {
	for _, p := range []string{".versions", ".versions/", ".versions/v1", ".versions/v1/index.html"} {
		if !isVersionsPath(p) {
			t.Errorf("isVersionsPath(%q) = false, attendu true", p)
		}
	}
	for _, p := range []string{"versions", "index.html", "docs/.versions", "a/b"} {
		if isVersionsPath(p) {
			t.Errorf("isVersionsPath(%q) = true, attendu false", p)
		}
	}
}

// TestNormalizeOnExist : politique de collision bornée, francisation acceptée, inconnu → vide (défaut serveur).
func TestNormalizeOnExist(t *testing.T) {
	cases := map[string]string{
		"overwrite": "overwrite", "Écraser": "overwrite", "ecraser": "overwrite",
		"skip": "skip", "Ignorer": "skip",
		"fail": "fail", "refuser": "fail", "erreur": "fail",
		"": "", "bizarre": "", "NEWER": "",
	}
	for in, want := range cases {
		if got := normalizeOnExist(in); got != want {
			t.Errorf("normalizeOnExist(%q) = %q, attendu %q", in, got, want)
		}
	}
}

// TestLabfileHTTPError : les codes propres au contrat fichier portent un message explicite et actionnable.
func TestLabfileHTTPError(t *testing.T) {
	cases := []struct {
		status int
		body   string
		want   string // sous-chaîne attendue
	}{
		{http.StatusPreconditionFailed, "", "If-Match"},
		{http.StatusRequestEntityTooLarge, "", "25 Mio"},
		{http.StatusConflict, "", "existe déjà"},
		{http.StatusForbidden, "", ".versions"},
		{http.StatusNotFound, "", "2.1.6"},
		{http.StatusTooManyRequests, "", "429"},
		{http.StatusUnauthorized, "", "401"},
		{http.StatusBadRequest, `{"error":{"message":"champ manquant"}}`, "champ manquant"},
	}
	for _, c := range cases {
		err := labfileHTTPError(c.status, []byte(c.body))
		if err == nil {
			t.Errorf("labfileHTTPError(%d) = nil, attendu une erreur", c.status)
			continue
		}
		if !strings.Contains(err.Error(), c.want) {
			t.Errorf("labfileHTTPError(%d) = %q, doit contenir %q", c.status, err.Error(), c.want)
		}
	}
}
