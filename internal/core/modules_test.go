// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

package core

import "testing"

// Chaque interrupteur de Réglages, Modules, doit s'enregistrer : un module inconnu du noyau se rallumerait seul.
func TestModulesPersist(t *testing.T) {
	t.Setenv("SITULAB_CONFIG_DIR", t.TempDir())
	s, err := New("test")
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"agents", "git_advanced", "spokes", "corpus", "backup", "sftp", "nav"} {
		if on, known := s.Modules()[k]; !known || !on {
			t.Errorf("%s : actif par défaut attendu (connu : %v)", k, known)
		}
		if err := s.SetModule(k, false); err != nil {
			t.Fatal(err)
		}
		if s.Modules()[k] {
			t.Errorf("%s : coupé, il se rallume seul", k)
		}
	}
}
