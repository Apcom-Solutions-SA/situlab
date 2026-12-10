// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

package gitx

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestRefInfo : résolution d'une branche, d'un tag et d'un commit en métadonnées (SHA, court 12, tag,
// sujet, auteur, date, HEAD). Base du calcul du <ref> des versions de maquette (1.22.14).
func TestRefInfo(t *testing.T) {
	if !Available() {
		t.Skip("git indisponible")
	}
	dir := t.TempDir()
	git := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v : %v\n%s", args, err, out)
		}
	}
	git("init")
	git("config", "user.email", "t@t.t")
	git("config", "user.name", "T")
	git("config", "commit.gpgsign", "false")
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<h1>v1</h1>"), 0o644); err != nil {
		t.Fatal(err)
	}
	git("add", "-A")
	git("commit", "-m", "première maquette")
	git("tag", "v1.0.0")

	m, err := RefInfo(dir, "HEAD")
	if err != nil {
		t.Fatalf("RefInfo HEAD : %v", err)
	}
	if len(m.SHA) != 40 {
		t.Fatalf("SHA complet attendu (40 hex), got %q", m.SHA)
	}
	if len(m.Short12) != 12 {
		t.Fatalf("Short12 attendu 12, got %q", m.Short12)
	}
	if !m.IsHead {
		t.Fatal("HEAD devrait être marqué IsHead")
	}
	if m.Subject != "première maquette" {
		t.Fatalf("Subject = %q", m.Subject)
	}
	if m.Author != "T" {
		t.Fatalf("Author = %q", m.Author)
	}
	if m.CommittedAt == "" {
		t.Fatal("CommittedAt vide")
	}
	if m.IsTag != "" {
		t.Fatalf("HEAD n'est pas un tag, IsTag = %q", m.IsTag)
	}
	firstSHA := m.SHA

	mt, err := RefInfo(dir, "v1.0.0")
	if err != nil {
		t.Fatalf("RefInfo tag : %v", err)
	}
	if mt.IsTag != "v1.0.0" {
		t.Fatalf("IsTag attendu v1.0.0, got %q", mt.IsTag)
	}
	if mt.SHA != firstSHA {
		t.Fatalf("le tag devrait pointer sur le 1er commit")
	}

	// Un second commit : le 1er n'est plus HEAD.
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<h1>v2</h1>"), 0o644); err != nil {
		t.Fatal(err)
	}
	git("add", "-A")
	git("commit", "-m", "maj")
	m1, err := RefInfo(dir, firstSHA)
	if err != nil {
		t.Fatalf("RefInfo 1er SHA : %v", err)
	}
	if m1.IsHead {
		t.Fatal("le 1er commit ne devrait plus être HEAD")
	}
	if m1.Short12 != strings.ToLower(firstSHA[:12]) {
		t.Fatalf("Short12 incohérent : %q vs %q", m1.Short12, firstSHA[:12])
	}
}
