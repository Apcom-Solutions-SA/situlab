// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

//go:build windows

package nav

import (
	"errors"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows/registry"
)

// Windows : une clé par hôte dans HKCU, dont la valeur par défaut est le chemin du manifeste. Les autres
// hôtes ne sont jamais touchés.
const declareKey = `Software\Chromium\NativeMessagingHosts\` + HostName

func declared() (string, error) {
	k, err := registry.OpenKey(registry.CURRENT_USER, declareKey, registry.QUERY_VALUE)
	if err != nil {
		if errors.Is(err, registry.ErrNotExist) {
			return "", nil
		}
		return "", err
	}
	defer func() { _ = k.Close() }()
	s, _, err := k.GetStringValue("")
	if errors.Is(err, registry.ErrNotExist) {
		return "", nil
	}
	return s, err
}

// declare inscrit SituLab auprès de Chromium. replaced est le manifeste étranger qu'il remplace, s'il y en
// avait un (l'hôte d'essai de l'extension, par exemple).
func declare(dir string) (replaced string, err error) {
	path := filepath.Join(dir, manifestName)
	if err := writeManifest(path); err != nil {
		return "", err
	}
	if replaced, err = declared(); err != nil {
		return "", err
	}
	if strings.EqualFold(replaced, path) {
		return "", nil
	}
	k, _, err := registry.CreateKey(registry.CURRENT_USER, declareKey, registry.SET_VALUE)
	if err != nil {
		return "", err
	}
	defer func() { _ = k.Close() }()
	return replaced, k.SetStringValue("", path)
}

// undeclare retire la déclaration, si elle est bien celle de SituLab.
func undeclare(dir string) error {
	path := filepath.Join(dir, manifestName)
	at, err := declared()
	if err != nil {
		return err
	}
	if strings.EqualFold(at, path) {
		if err := registry.DeleteKey(registry.CURRENT_USER, declareKey); err != nil && !errors.Is(err, registry.ErrNotExist) {
			return err
		}
	}
	return removeFile(path)
}
