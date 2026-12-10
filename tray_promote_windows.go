// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

//go:build windows

package main

import (
	"os"
	"strings"

	"golang.org/x/sys/windows/registry"
)

// promoteTrayIcon (1.22.13) : demande à Windows 11 d'afficher le picto SituLab AU PREMIER NIVEAU de la
// zone de notification, plutôt que dans le débordement (le menu « ^ »). Windows 11 mémorise la
// visibilité de chaque picto sous HKCU\Control Panel\NotifyIconSettings\<id>, avec ExecutablePath et
// IsPromoted. L'entrée n'existe qu'APRÈS le premier affichage du picto : on l'appelle donc avec un léger
// différé, on retrouve la nôtre par le chemin de l'exécutable, et on pose IsPromoted=1. Best-effort :
// toute erreur est silencieuse (le picto reste alors dans le débordement, sans régression).
func promoteTrayIcon() {
	defer func() { _ = recover() }()
	exe, err := os.Executable()
	if err != nil {
		return
	}
	const base = `Control Panel\NotifyIconSettings`
	root, err := registry.OpenKey(registry.CURRENT_USER, base, registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return
	}
	defer root.Close()
	names, err := root.ReadSubKeyNames(-1)
	if err != nil {
		return
	}
	for _, n := range names {
		sk, err := registry.OpenKey(registry.CURRENT_USER, base+`\`+n, registry.QUERY_VALUE|registry.SET_VALUE)
		if err != nil {
			continue
		}
		p, _, err := sk.GetStringValue("ExecutablePath")
		if err == nil && strings.EqualFold(strings.TrimSpace(p), strings.TrimSpace(exe)) {
			_ = sk.SetDWordValue("IsPromoted", 1)
		}
		sk.Close()
	}
}
