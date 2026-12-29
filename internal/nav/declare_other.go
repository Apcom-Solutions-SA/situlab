// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

//go:build !windows

package nav

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// Linux et macOS : un manifeste dans le dossier de chaque navigateur. Un navigateur ne lit que le sien, et un
// profil lancé par --user-data-dir échappe donc à la déclaration.
func manifestPaths() ([]string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return nil, err
	}
	browsers := []string{"grand-desert", "chromium"}
	if runtime.GOOS == "darwin" {
		browsers = []string{"Chromium"}
	}
	paths := make([]string, 0, len(browsers))
	for _, b := range browsers {
		paths = append(paths, filepath.Join(base, b, "NativeMessagingHosts", manifestName))
	}
	return paths, nil
}

// declare inscrit SituLab auprès de chaque navigateur ; l'échec de l'un n'empêche pas les autres. replaced
// nomme les programmes que désignaient les manifestes étrangers remplacés.
func declare(string) (replaced string, err error) {
	paths, err := manifestPaths()
	if err != nil {
		return "", err
	}
	var others []string
	var errs []error
	for _, path := range paths {
		m, ok := readManifest(path)
		if err := writeManifest(path); err != nil {
			errs = append(errs, err)
			continue
		}
		if ok && m.Description != manifestDescription {
			others = append(others, m.Path)
		}
	}
	return strings.Join(others, ", "), errors.Join(errs...)
}

// undeclare retire les manifestes de SituLab, et eux seuls.
func undeclare(string) error {
	paths, err := manifestPaths()
	if err != nil {
		return err
	}
	var errs []error
	for _, path := range paths {
		if m, ok := readManifest(path); ok && m.Description == manifestDescription {
			errs = append(errs, removeFile(path))
		}
	}
	return errors.Join(errs...)
}

func readManifest(path string) (manifest, bool) {
	var m manifest
	b, err := os.ReadFile(path)
	ok := err == nil && json.Unmarshal(b, &m) == nil
	return m, ok
}
