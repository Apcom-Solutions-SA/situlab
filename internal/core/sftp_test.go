// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

package core

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDecideSFTPAction(t *testing.T) {
	older := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	newer := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		name    string
		exists  bool
		local   time.Time
		remote  time.Time
		onExist string
		want    string
	}{
		{"inexistant → create", false, newer, time.Time{}, SFTPOnExistNewer, "create"},
		{"skip ne touche pas l'existant", true, newer, older, SFTPOnExistSkip, SFTPOnExistSkip},
		{"overwrite écrase toujours", true, older, newer, SFTPOnExistOverwrite, SFTPOnExistOverwrite},
		{"newer : source plus récente → écrase", true, newer, older, SFTPOnExistNewer, SFTPOnExistOverwrite},
		{"newer : source plus ancienne → ignore", true, older, newer, SFTPOnExistNewer, SFTPOnExistSkip},
		{"newer : dates égales → ignore (pas strictement plus récent)", true, older, older, SFTPOnExistNewer, SFTPOnExistSkip},
	}
	for _, c := range cases {
		if got := decideSFTPAction(c.exists, c.local, c.remote, c.onExist); got != c.want {
			t.Errorf("%s : decideSFTPAction = %q, attendu %q", c.name, got, c.want)
		}
	}
}

func TestCollectFilesSkipsGit(t *testing.T) {
	root := t.TempDir()
	mustWriteFile(t, filepath.Join(root, "index.html"), "x")
	mustWriteFile(t, filepath.Join(root, "assets", "app.css"), "y")
	mustWriteFile(t, filepath.Join(root, ".git", "config"), "z") // doit être ignoré
	files, err := collectFiles(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 2 {
		t.Fatalf("attendu 2 fichiers (hors .git), obtenu %d : %v", len(files), files)
	}
	for _, f := range files {
		if filepath.ToSlash(f) == ".git/config" {
			t.Errorf("le dossier .git n'aurait pas dû être collecté")
		}
	}
}

func mustWriteFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
