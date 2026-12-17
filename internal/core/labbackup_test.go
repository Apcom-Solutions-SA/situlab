// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

package core

import "testing"

// TestSHA256Hex : empreinte déterministe et sensible au contenu (intégrité des blobs de sauvegarde).
func TestSHA256Hex(t *testing.T) {
	a := sha256Hex([]byte("bonjour"))
	if a != sha256Hex([]byte("bonjour")) {
		t.Fatal("sha256Hex devrait être déterministe")
	}
	if a == sha256Hex([]byte("bonjou")) {
		t.Fatal("sha256Hex devrait changer avec le contenu")
	}
	if len(a) != 64 {
		t.Fatalf("empreinte hex attendue sur 64 caractères, got %d", len(a))
	}
}

// TestSettingsFingerprintChanges : l'empreinte du clair change quand la config change (sauter-si-inchangé).
func TestSettingsFingerprint(t *testing.T) {
	f1 := settingsFingerprint([]byte(`{"a":1}`))
	f2 := settingsFingerprint([]byte(`{"a":2}`))
	if f1 == f2 {
		t.Fatal("une config différente doit produire une empreinte différente")
	}
	if settingsFingerprint([]byte(`{"a":1}`)) != f1 {
		t.Fatal("même config → même empreinte")
	}
}
