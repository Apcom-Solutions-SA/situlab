// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

//go:build darwin

package main

import "fyne.io/systray"

// macOS : AppKit n'autorise qu'UNE run-loop principale, déjà tenue par Wails. On ne peut donc pas
// appeler systray.Run (qui voudrait sa propre boucle). RunWithExternalLoop s'insère dans la boucle
// existante : nativeStart se dispatche sur la file principale partagée, nativeEnd retire l'item.
func trayStart(onReady, onExit func()) func() {
	start, end := systray.RunWithExternalLoop(onReady, onExit)
	start()
	return end
}
