// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"situlab/internal/config"
	"situlab/internal/nav"
)

const docV1 = "# SituLab\n\nVersion : **1.0.0**.\n\nla section **Notre collaboration** est en bas\n"

func docService(t *testing.T) *Service {
	t.Helper()
	t.Setenv("SITULAB_CONFIG_DIR", t.TempDir())
	s, err := New("test")
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func readDoc(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(config.AgentsDocPath())
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// docCopies rend le contenu des exemplaires gardés, du plus ancien au plus récent.
func docCopies(t *testing.T) (out []string) {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(config.Dir(), "AGENTS.precedent-*.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, string(b))
	}
	return out
}

func syncDoc(t *testing.T, s *Service, doc string, st *nav.Status, want bool) {
	t.Helper()
	changed, err := s.SyncAgentsDoc("auto", doc, st, false)
	if err != nil || changed != want {
		t.Fatalf("changement %v attendu, obtenu %v (%v)", want, changed, err)
	}
}

func TestAgentsDocSync(t *testing.T) {
	s := docService(t)
	syncDoc(t, s, docV1, &nav.Status{}, false) // absente : elle n'est pas créée d'office
	if _, err := os.Stat(config.AgentsDocPath()); err == nil {
		t.Fatal("fiche créée sans demande")
	}
	if ok, err := s.SyncAgentsDoc("fenetre", docV1, &nav.Status{}, true); !ok || err != nil {
		t.Fatalf("création : %v %v", ok, err)
	}
	syncDoc(t, s, docV1, &nav.Status{}, false)

	// L'agent complète la section, avec un éditeur Windows ; une version nouvelle et un navigateur arrivent.
	notes := "- Greffe : toujours tester.\n\n## Suite\n\nfin des notes"
	if err := os.WriteFile(config.AgentsDocPath(), []byte(strings.ReplaceAll(readDoc(t)+notes, "\n", "\r\n")), 0o600); err != nil {
		t.Fatal(err)
	}
	st := &nav.Status{Policy: nav.PolicyUnlocked, Browsers: []nav.BrowserView{{Browser: nav.Browser{Name: "Profil principal", Browser: "Chromium"}}}}
	docV2 := strings.Replace(docV1, "1.0.0", "2.0.0", 1)
	syncDoc(t, s, docV2, st, true)
	got := readDoc(t)
	for _, want := range []string{notes, "**2.0.0**", "« Profil principal » (Chromium)", "nav status"} {
		if !strings.Contains(got, want) {
			t.Errorf("il manque %q dans :\n%s", want, got)
		}
	}
	if n := strings.Count(got, docNotesIntro); n != 1 {
		t.Errorf("mention de la section : %d fois", n)
	}
	info := s.AgentsDocStatus()
	if !info.Exists || info.Version != "2.0.0" || info.Checked.IsZero() || strings.Join(info.What, "|") != "Version 1.0.0 remplacée par 2.0.0|Navigateur de ce poste" {
		t.Errorf("état : %+v", info)
	}
	if c := docCopies(t); len(c) != 0 {
		t.Errorf("copie gardée sans raison : %q", c)
	}
	syncDoc(t, s, docV2, st, false)
	syncDoc(t, s, docV2, nil, false) // état du navigateur inconnu : la fiche garde ce qu'elle en dit
	if c := s.AgentsDocText(docV2); strings.Contains(c, "Profil principal") || !strings.Contains(c, notes) || !strings.Contains(c, "est une copie") {
		t.Errorf("copie pour un autre dossier :\n%s", c)
	}

	st.Policy = nav.PolicyNever
	syncDoc(t, s, docV2, st, true)
	if got = readDoc(t); strings.Contains(got, "Profil principal") || !strings.Contains(got, notes) {
		t.Errorf("dialogue fermé :\n%s", got)
	}

	// Une ligne au journal par changement, aucune pour les vérifications.
	n := 0
	entries, _ := s.JournalRead(50, false)
	for _, e := range entries {
		if e.Op == "agents.doc" {
			n++
		}
	}
	if n != 3 {
		t.Errorf("%d lignes au journal, 3 attendues", n)
	}
}

// Ce qu'un agent écrit au mauvais endroit, ou une section disparue, ne se perd pas.
func TestAgentsDocKeepsStrayEdits(t *testing.T) {
	for name, damage := range map[string]func(string) string{
		"hors section":     func(s string) string { return "note égarée\n" + s },
		"section disparue": func(string) string { return "note égarée\n" },
	} {
		t.Run(name, func(t *testing.T) {
			s := docService(t)
			if _, err := s.SyncAgentsDoc("fenetre", docV1, &nav.Status{}, true); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(config.AgentsDocPath(), []byte(damage(readDoc(t))), 0o600); err != nil {
				t.Fatal(err)
			}
			syncDoc(t, s, docV1, &nav.Status{}, true)
			if c := docCopies(t); len(c) != 1 || !strings.Contains(c[0], "note égarée") {
				t.Errorf("ancien fichier perdu : %q", c)
			}
			if err := s.DeleteAgentsDoc(); err != nil {
				t.Fatal(err)
			}
			syncDoc(t, s, docV1, &nav.Status{}, false)
		})
	}
}

// Fiche d'avant la 1.26 : aucune empreinte ne dit si elle a été retouchée. Deux exemplaires ne s'écrasent pas.
func TestAgentsDocKeepsUnknownOrigin(t *testing.T) {
	s := docService(t)
	for i, stray := range []string{"premier ajout", "second ajout"} {
		old := joinAgentsDoc(strings.TrimSpace(docV1)+"\n"+stray, docNotesNotes[2], "") + "collée à la mention"
		old = strings.Replace(old, docNotesNotes[2]+"\n\n\n", docNotesNotes[2]+" ", 1)
		if err := os.WriteFile(config.AgentsDocPath(), []byte(old), 0o600); err != nil {
			t.Fatal(err)
		}
		_ = os.Remove(agentsDocStatePath())
		syncDoc(t, s, docV1, &nav.Status{}, true)
		if got := readDoc(t); !strings.Contains(got, "\n\ncollée à la mention\n") || strings.Contains(got, stray) || strings.Count(got, docNotesIntro) != 1 {
			t.Errorf("fiche :\n%s", got)
		}
		if c := docCopies(t); len(c) != i+1 || !strings.Contains(c[i], stray) {
			t.Errorf("exemplaires : %q", c)
		}
	}
	// La suppression garde les notes, dans un exemplaire de plus.
	if err := s.DeleteAgentsDoc(); err != nil {
		t.Fatal(err)
	}
	if c := docCopies(t); len(c) != 3 || !strings.Contains(c[2], "collée à la mention") {
		t.Errorf("notes perdues à la suppression : %q", c)
	}
}

// Une panne qui dure ne laisse qu'une ligne au journal.
func TestAgentsDocFailureLoggedOnce(t *testing.T) {
	s := docService(t)
	if err := os.MkdirAll(filepath.Join(config.AgentsDocPath(), "occupé"), 0o700); err != nil { // un dossier à la place du fichier
		t.Fatal(err)
	}
	for range 3 {
		if err := replaceFile(config.AgentsDocPath(), nil); err == nil || strings.Contains(err.Error(), ".tmp") {
			t.Fatalf("erreur au texte stable attendue : %v", err)
		}
		if _, err := s.SyncAgentsDoc("auto", docV1, nil, true); err == nil {
			t.Fatal("échec attendu")
		}
	}
	entries, _ := s.JournalRead(50, true)
	if len(entries) != 1 || entries[0].Op != "agents.doc" {
		t.Errorf("une seule ligne attendue : %+v", entries)
	}
}
