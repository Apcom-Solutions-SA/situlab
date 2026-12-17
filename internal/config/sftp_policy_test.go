// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

package config

import (
	"bytes"
	"testing"
)

// TestSFTPPINPolicyDefaults : sans politique, publication / réorganisation / suppression exigent le PIN
// (aucun relâchement silencieux) MAIS la lecture est « sans PIN » par défaut (autonomie du manifeste).
// Une politique explicite prend le pas.
func TestSFTPPINPolicyDefaults(t *testing.T) {
	sc := SFTPConn{Name: "lab"}
	if !sc.RequiresPINSFTP(SFTPWrite) || !sc.RequiresPINSFTP(SFTPMove) || !sc.RequiresPINSFTP(SFTPDelete) {
		t.Fatal("défaut : publication, réorganisation et suppression doivent exiger le PIN")
	}
	if sc.LevelFor(SFTPRead) != SFTPLevelNone || sc.RequiresPINSFTP(SFTPRead) {
		t.Fatal("défaut : la lecture est sans PIN")
	}
	if sc.ForbidsSFTP(SFTPWrite) {
		t.Fatal("défaut : rien n'est interdit")
	}

	sc.PINPolicy = &SFTPPINPolicy{WriteLevel: SFTPLevelNone, DeleteLevel: SFTPLevelPIN}
	if sc.RequiresPINSFTP(SFTPWrite) {
		t.Fatal("dépôt en « none » ne doit pas exiger le PIN")
	}
	if sc.LevelFor(SFTPWrite) != SFTPLevelNone {
		t.Fatalf("niveau dépôt = %q", sc.LevelFor(SFTPWrite))
	}
	if !sc.RequiresPINSFTP(SFTPDelete) {
		t.Fatal("suppression en « pin » doit exiger le PIN")
	}

	sc.PINPolicy = &SFTPPINPolicy{WriteLevel: SFTPLevelForbid}
	if !sc.ForbidsSFTP(SFTPWrite) {
		t.Fatal("dépôt en « forbid » doit être interdit")
	}
	if sc.LevelFor(SFTPDelete) != SFTPLevelPIN {
		t.Fatal("suppression non réglée retombe sur le défaut (PIN)")
	}
}

// TestSetSFTPPINPolicy : pose, remise à défaut (effacement), connexion inconnue, niveau invalide.
func TestSetSFTPPINPolicy(t *testing.T) {
	c := &Config{SFTPConns: []SFTPConn{{Name: "lab", Host: "https://lab/dav/", User: "u"}}}

	if !c.SetSFTPPINPolicy("lab", SFTPLevelInherit, SFTPLevelNone, SFTPLevelInherit, SFTPLevelInherit) {
		t.Fatal("setter doit réussir")
	}
	sc := c.FindSFTP("lab")
	if sc.PINPolicy == nil || sc.PINPolicy.WriteLevel != SFTPLevelNone {
		t.Fatalf("dépôt « none » non stocké : %+v", sc.PINPolicy)
	}
	if sc.RequiresPINSFTP(SFTPWrite) {
		t.Fatal("dépôt devrait être autonome")
	}
	if !sc.RequiresPINSFTP(SFTPDelete) {
		t.Fatal("suppression devrait retomber sur le défaut PIN")
	}

	// Lecture interdite + réorganisation sous PIN : chaque classe est indépendante.
	if !c.SetSFTPPINPolicy("lab", SFTPLevelForbid, SFTPLevelInherit, SFTPLevelPIN, SFTPLevelInherit) {
		t.Fatal("setter (read/move) doit réussir")
	}
	sc = c.FindSFTP("lab")
	if !sc.ForbidsSFTP(SFTPRead) {
		t.Fatal("lecture en « forbid » doit être interdite")
	}
	if !sc.RequiresPINSFTP(SFTPMove) {
		t.Fatal("réorganisation en « pin » doit exiger le PIN")
	}

	// Les quatre à « inherit » → politique effacée (nil).
	if !c.SetSFTPPINPolicy("lab", SFTPLevelInherit, SFTPLevelInherit, SFTPLevelInherit, SFTPLevelInherit) {
		t.Fatal("setter (reset) doit réussir")
	}
	if c.FindSFTP("lab").PINPolicy != nil {
		t.Fatal("politique devrait être effacée (nil)")
	}

	if c.SetSFTPPINPolicy("absente", SFTPLevelPIN, SFTPLevelPIN, SFTPLevelPIN, SFTPLevelPIN) {
		t.Fatal("connexion inconnue → false")
	}

	// Niveau inconnu normalisé en « inherit » → retombe sur le défaut.
	if !c.SetSFTPPINPolicy("lab", SFTPLevelInherit, SFTPOpLevel("bizarre"), SFTPLevelInherit, SFTPLevelNone) {
		t.Fatal("setter doit réussir")
	}
	if lv := c.FindSFTP("lab").LevelFor(SFTPWrite); lv != SFTPLevelPIN {
		t.Fatalf("niveau invalide → défaut PIN, got %q", lv)
	}
}

// TestSFTPPolicyDigestStability : une connexion WebDAV SANS politique produit la MÊME empreinte de
// sécurité qu'avant l'ajout du champ (omitempty) — pas de re-validation forcée à la mise à niveau. Poser
// une politique CHANGE l'empreinte (le relâchement hors SituLab est détecté).
func TestSFTPPolicyDigestStability(t *testing.T) {
	base := &Config{SFTPConns: []SFTPConn{{Name: "lab", Host: "https://lab/dav/", User: "u"}}}
	d1 := base.SecurityDigest()

	withPolicy := &Config{SFTPConns: []SFTPConn{{Name: "lab", Host: "https://lab/dav/", User: "u",
		PINPolicy: &SFTPPINPolicy{WriteLevel: SFTPLevelNone}}}}
	d2 := withPolicy.SecurityDigest()

	if bytes.Equal(d1, d2) {
		t.Fatal("poser une politique PIN doit changer l'empreinte de sécurité (sinon relâchement non signé)")
	}
}
