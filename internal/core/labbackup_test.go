// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

package core

import (
	"encoding/json"
	"testing"
)

// TestLabBackupIndexNumericID : lab 2.2.0 renvoie backups[].id en NOMBRE. Le décodage doit l'accepter
// (régression du bug « cannot unmarshal number into …id of type string ») et l'exposer en chaîne, en
// lisant aussi les champs réels observés (name, created, size, hash).
func TestLabBackupIndexNumericID(t *testing.T) {
	// Forme observée côté lab : id numérique, nom « reglages-… », taille, date, hash (préfixe sha256).
	body := []byte(`{"keep":10,"backups":[
		{"id":1,"name":"reglages-20261217-091956","size":73728,"created":"2026-12-17T09:19:00Z","hash":"8acff02a81ff"},
		{"id":2,"name":"reglages-20261217-101500","size":73000,"created_at":"2026-12-17T10:15:00Z","sha256":"deadbeef"}
	]}`)
	var idx LabBackupIndex
	if err := json.Unmarshal(body, &idx); err != nil {
		t.Fatalf("la liste à id numérique doit se décoder, got %v", err)
	}
	if len(idx.Backups) != 2 {
		t.Fatalf("2 sauvegardes attendues, got %d", len(idx.Backups))
	}
	if idx.Backups[0].ID != "1" || idx.Backups[1].ID != "2" {
		t.Fatalf("id numérique → chaîne attendue, got %q / %q", idx.Backups[0].ID, idx.Backups[1].ID)
	}
	if idx.Backups[0].Filename != "reglages-20261217-091956" {
		t.Fatalf("le champ name doit alimenter Filename, got %q", idx.Backups[0].Filename)
	}
	if idx.Backups[0].Size != 73728 {
		t.Fatalf("taille attendue 73728, got %d", idx.Backups[0].Size)
	}
	if idx.Backups[0].SHA256 != "8acff02a81ff" {
		t.Fatalf("le champ hash doit alimenter SHA256, got %q", idx.Backups[0].SHA256)
	}
	if idx.Backups[0].CreatedAt == "" || idx.Backups[1].CreatedAt == "" {
		t.Fatal("created / created_at doivent alimenter CreatedAt (noms alternatifs)")
	}
}

// TestLabIDStringForm : un id déjà en chaîne reste tel quel (rétro-compat si lab change d'avis).
func TestLabIDStringForm(t *testing.T) {
	var l labID
	if err := l.UnmarshalJSON([]byte(`"abc-123"`)); err != nil {
		t.Fatalf("id chaîne: %v", err)
	}
	if l.String() != "abc-123" {
		t.Fatalf("id chaîne inchangé attendu, got %q", l.String())
	}
}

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
