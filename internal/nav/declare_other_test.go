// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

//go:build !windows

package nav

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// declareDirs isole la configuration et rend les manifestes attendus, navigateur par navigateur.
func declareDirs(t *testing.T) []string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	base, browsers := filepath.Join(home, ".config"), []string{"grand-desert", "chromium"}
	if runtime.GOOS == "darwin" {
		base, browsers = filepath.Join(home, "Library", "Application Support"), []string{"Chromium"}
	}
	paths := make([]string, 0, len(browsers))
	for _, b := range browsers {
		paths = append(paths, filepath.Join(base, b, "NativeMessagingHosts", "ch.apcom.situlab.json"))
	}
	return paths
}

func putManifest(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestDeclareReachesEveryBrowser(t *testing.T) {
	paths := declareDirs(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for range 2 { // la seconde fois, tout est déjà en place
		if replaced, err := declare(""); err != nil || replaced != "" {
			t.Fatalf("declare : %q, %v", replaced, err)
		}
	}
	for _, p := range paths {
		m, ok := readManifest(p)
		if !ok || m.Name != HostName || m.Path != exe || m.Type != "stdio" || len(m.Origins) != 1 || m.Origins[0] != origin {
			t.Fatalf("%s : %+v", p, m)
		}
	}
	if err := undeclare(""); err != nil {
		t.Fatal(err)
	}
	for _, p := range paths {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatalf("%s est resté", p)
		}
	}
}

// Un manifeste laissé par la 1.26.0 part, celui d'un autre programme ou un fichier illisible reste.
func TestUndeclareLeavesOthers(t *testing.T) {
	paths := declareDirs(t)
	last := paths[len(paths)-1]
	neighbour := filepath.Join(filepath.Dir(last), "ch.exemple.autre.json")
	putManifest(t, neighbour, "{}")
	putManifest(t, last, `{"name":"ch.apcom.situlab","description":"SituLab","path":"/ancien/situlab"}`)
	if err := undeclare(""); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(last); !os.IsNotExist(err) {
		t.Fatal("la déclaration de SituLab est restée")
	}
	for _, text := range []string{`{"description":"Essai","path":"/essai"}`, "illisible"} {
		putManifest(t, last, text)
		if err := undeclare(""); err != nil {
			t.Fatal(err)
		}
		if b, err := os.ReadFile(last); err != nil || string(b) != text {
			t.Fatalf("manifeste étranger touché : %q, %v", b, err)
		}
	}
	if _, err := os.Stat(neighbour); err != nil {
		t.Fatal(err)
	}
}

func TestDeclareNamesWhatItReplaces(t *testing.T) {
	paths := declareDirs(t)
	putManifest(t, paths[0], `{"description":"Essai","path":"/essai/hote"}`)
	replaced, err := declare("")
	if err != nil || replaced != "/essai/hote" {
		t.Fatalf("%q, %v", replaced, err)
	}
}

// Le dossier d'un navigateur est inaccessible : les autres sont déclarés, et l'échec se voit.
func TestDeclareGoesOnAfterFailure(t *testing.T) {
	paths := declareDirs(t)
	if len(paths) < 2 {
		t.Skip("un seul navigateur sur ce système")
	}
	blocked := filepath.Dir(filepath.Dir(paths[0]))
	if err := os.MkdirAll(filepath.Dir(blocked), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(blocked, nil, 0o600); err != nil { // un fichier à la place du dossier
		t.Fatal(err)
	}
	if _, err := declare(""); err == nil || !strings.Contains(err.Error(), "grand-desert") {
		t.Fatalf("échec attendu, reçu %v", err)
	}
	if _, ok := readManifest(paths[1]); !ok {
		t.Fatal("chromium n'est pas déclaré")
	}
}
