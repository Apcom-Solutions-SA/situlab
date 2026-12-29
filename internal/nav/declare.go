// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

package nav

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
)

// Déclaration de l'hôte natif : Chromium n'accepte de lancer que ce qu'elle désigne, et seulement pour
// l'extension SituLab.

const (
	manifestName        = HostName + ".json"
	manifestDescription = "SituLab"
)

type manifest struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Path        string   `json:"path"`
	Type        string   `json:"type"`
	Origins     []string `json:"allowed_origins"`
}

// writeManifest écrit le manifeste qui désigne ce programme, s'il n'est pas déjà en place.
func writeManifest(path string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	b, err := json.MarshalIndent(manifest{
		Name: HostName, Description: manifestDescription, Path: exe, Type: "stdio", Origins: []string{origin},
	}, "", "  ")
	if err != nil {
		return err
	}
	if old, err := os.ReadFile(path); err == nil && bytes.Equal(old, b) {
		return nil
	}
	return writePrivate(path, b)
}

func removeFile(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// Undeclare retire la déclaration de SituLab, pour l'effacement des données depuis la CLI.
func Undeclare(dir string) error { return undeclare(dir) }
