// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

//go:build !windows

package nav

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
)

// Linux et macOS : le manifeste lui-même, dans le dossier de Chromium.
func manifestPath() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	browser := "chromium"
	if runtime.GOOS == "darwin" {
		browser = "Chromium"
	}
	return filepath.Join(base, browser, "NativeMessagingHosts", manifestName), nil
}

func declare(string) (replaced string, err error) {
	path, err := manifestPath()
	if err != nil {
		return "", err
	}
	if m, ok := readManifest(path); ok && m.Description != manifestDescription {
		replaced = m.Path
	}
	return replaced, writeManifest(path)
}

func undeclare(string) error {
	path, err := manifestPath()
	if err != nil {
		return err
	}
	if m, ok := readManifest(path); ok && m.Description != manifestDescription {
		return nil
	}
	return removeFile(path)
}

func readManifest(path string) (manifest, bool) {
	var m manifest
	b, err := os.ReadFile(path)
	ok := err == nil && json.Unmarshal(b, &m) == nil
	return m, ok
}
