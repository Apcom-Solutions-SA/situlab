// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

package gitx

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// repoWithFile crée un dépôt git jetable dont le 1er commit contient un fichier de la taille
// demandée. Sert à reproduire le cas « gros arbre » de la publication depuis git.
func repoWithFile(t *testing.T, name string, size int) string {
	t.Helper()
	if !Available() {
		t.Skip("git indisponible")
	}
	dir := t.TempDir()
	runGit := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v : %v\n%s", args, err, out)
		}
	}
	runGit("init")
	runGit("config", "user.email", "t@t.t")
	runGit("config", "user.name", "T")
	runGit("config", "commit.gpgsign", "false")
	payload := bytes.Repeat([]byte("ligne de maquette HTML — "), size/25+1)[:size]
	if err := os.WriteFile(filepath.Join(dir, name), payload, 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", "-A")
	runGit("commit", "-m", "init")
	return dir
}

// TestExportRefLargeFile : un fichier suivi plus gros que le tampon d'un pipe OS (~64 Kio) doit
// s'exporter SANS erreur. Avant le correctif, `git archive` restait bloqué sur l'écriture du
// padding de bloc tar que tar.Reader ne consommait pas, se prenait un EPIPE et sortait en
// « exit status 1 » alors que l'archive extraite était complète — c'était le bug de la
// « publication depuis git » sur les dépôts volumineux (lab.mybmapp).
func TestExportRefLargeFile(t *testing.T) {
	const size = 2 << 20 // 2 Mio, très au-delà du tampon de pipe
	repo := repoWithFile(t, "instance-bm.html", size)
	dest := t.TempDir()

	if err := ExportRef(repo, "HEAD", dest); err != nil {
		t.Fatalf("ExportRef d'un gros fichier a échoué (régression EPIPE ?) : %v", err)
	}
	got, err := os.ReadFile(filepath.Join(dest, "instance-bm.html"))
	if err != nil {
		t.Fatalf("fichier exporté illisible : %v", err)
	}
	if len(got) != size {
		t.Fatalf("taille exportée = %d, attendu %d", len(got), size)
	}
}

// TestExportRefBadRef : une référence inexistante doit remonter une ERREUR PARLANTE (la raison de
// git), pas un opaque « exit status 1 ».
func TestExportRefBadRef(t *testing.T) {
	repo := repoWithFile(t, "a.txt", 10)
	dest := t.TempDir()
	err := ExportRef(repo, "nexistepas", dest)
	if err == nil {
		t.Fatal("une ref inexistante devrait échouer")
	}
	if bytes.Contains([]byte(err.Error()), []byte("exit status")) {
		t.Fatalf("message opaque, raison git attendue : %v", err)
	}
}
