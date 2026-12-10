// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

//go:build windows || linux

package main

import (
	"runtime"

	"fyne.io/systray"
)

// Windows / Linux : la boucle systray tourne sur une goroutine à THREAD VERROUILLÉ. C'est impératif
// sur Windows — la fenêtre cachée du picto et sa boucle GetMessage doivent vivre sur le MÊME thread OS
// (sinon les messages de clic ne sont jamais délivrés, et l'icône est fragile). systray.Run crée la
// fenêtre ET pompe les messages sur ce thread, puis bloque : d'où la goroutine dédiée. Sur Linux, Run
// s'appuie sur DBus (StatusNotifierItem) ; le verrouillage de thread est inoffensif.
func trayStart(onReady, onExit func()) func() {
	go func() {
		runtime.LockOSThread()
		systray.Run(onReady, onExit)
	}()
	return func() { systray.Quit() }
}
