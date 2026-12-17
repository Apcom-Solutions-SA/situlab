// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

package keyring

import (
	"bytes"
	"testing"
)

// TestSealOpenRoundTrip : SealBlob puis OpenBlob avec la même phrase rend le clair à l'identique.
func TestSealOpenRoundTrip(t *testing.T) {
	plain := []byte(`{"projet":"concordance","hote":"lab.apcom","chemin":"/srv/app"}`)
	sealed, err := SealBlob("jeton-webdav-secret", plain)
	if err != nil {
		t.Fatalf("SealBlob: %v", err)
	}
	got, err := OpenBlob("jeton-webdav-secret", sealed)
	if err != nil {
		t.Fatalf("OpenBlob: %v", err)
	}
	if !bytes.Equal(got, plain) {
		t.Fatalf("round-trip altéré : %q != %q", got, plain)
	}
}

// TestSealOpaque : l'enveloppe ne laisse fuir AUCUN octet en clair sensible (lab ne doit jamais lire).
func TestSealOpaque(t *testing.T) {
	secretStr := "lab.apcom-nom-de-projet-tres-identifiable"
	sealed, err := SealBlob("jeton", []byte("prefixe "+secretStr+" suffixe"))
	if err != nil {
		t.Fatalf("SealBlob: %v", err)
	}
	if bytes.Contains(sealed, []byte(secretStr)) {
		t.Fatal("l'enveloppe contient du clair : fuite de contenu vers le stockage distant")
	}
}

// TestSealWrongPassphrase : une phrase de passe fausse échoue (pas de déchiffrement silencieux).
func TestSealWrongPassphrase(t *testing.T) {
	sealed, err := SealBlob("bon-jeton", []byte("secret"))
	if err != nil {
		t.Fatalf("SealBlob: %v", err)
	}
	if _, err := OpenBlob("mauvais-jeton", sealed); err == nil {
		t.Fatal("OpenBlob devrait échouer avec une mauvaise phrase de passe")
	}
}

// TestSealSaltUnique : deux scellés du même clair diffèrent (sel + nonce aléatoires), sans empreinte réutilisable.
func TestSealSaltUnique(t *testing.T) {
	a, _ := SealBlob("k", []byte("meme-contenu"))
	b, _ := SealBlob("k", []byte("meme-contenu"))
	if bytes.Equal(a, b) {
		t.Fatal("deux scellés identiques : sel/nonce non aléatoires")
	}
}
