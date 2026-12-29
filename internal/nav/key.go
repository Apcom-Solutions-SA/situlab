// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

package nav

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
)

// La clé prouve l'identité de SituLab au navigateur, session verrouillée comprise : elle est donc protégée
// par le compte du système (DPAPI sous Windows, fichier 0600 ailleurs) et non par le PIN. Elle n'ouvre aucun
// accès git, cloud ou lab.

const keyFile = "nav.key"

// loadKey lit la clé, ou en crée une au premier usage. Un fichier illisible (réglages repris d'un autre
// poste) est remplacé : l'extension signale alors le changement d'identité et demande un nouvel appairage.
func loadKey(dir string) (*ecdsa.PrivateKey, error) {
	path := filepath.Join(dir, keyFile)
	sealed, err := os.ReadFile(path)
	switch {
	case err == nil:
		if raw, err := unprotect(sealed); err == nil {
			if key, err := ecdsa.ParseRawPrivateKey(elliptic.P256(), raw); err == nil {
				return key, nil
			}
		}
	case !errors.Is(err, os.ErrNotExist):
		return nil, err
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	raw, err := key.Bytes()
	if err != nil {
		return nil, err
	}
	sealed, err = protect(raw)
	if err != nil {
		return nil, err
	}
	return key, writePrivate(path, sealed)
}

// writePrivate écrit un fichier réservé au compte, sans jamais laisser de fichier partiel.
func writePrivate(path string, b []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "nav-*.tmp") // 0600 d'office
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }() // sans effet une fois renommé
	if _, err := tmp.Write(b); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
