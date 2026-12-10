// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

//go:build windows

package main

import (
	"errors"
	"os"

	"golang.org/x/sys/windows/registry"
)

// Windows : entrée HKCU\...\Run (par utilisateur, pas de privilège admin). Lancée SANS argument →
// SituLab démarre en mode fenêtre (un argument passerait en mode CLI) ; le repli en tiroir au lancement
// est décidé par la préférence StartInTray, pas par un drapeau.
const (
	autoStartKey  = `Software\Microsoft\Windows\CurrentVersion\Run`
	autoStartName = "SituLab"
)

func applyAutoStart(on bool) error {
	k, err := registry.OpenKey(registry.CURRENT_USER, autoStartKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if !on {
		if err := k.DeleteValue(autoStartName); err != nil && !errors.Is(err, registry.ErrNotExist) {
			return err
		}
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	return k.SetStringValue(autoStartName, `"`+exe+`"`)
}
