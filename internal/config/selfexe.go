// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// SelfExe rend l'exécutable de SituLab, pour le relancer. Un programme de test est refusé : il se relancerait
// lui-même sans fin, jusqu'à épuiser la mémoire du poste.
func SelfExe() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if strings.HasSuffix(strings.TrimSuffix(strings.ToLower(filepath.Base(exe)), ".exe"), ".test") {
		return "", errors.New("un programme de test ne peut pas lancer SituLab")
	}
	return exe, nil
}
