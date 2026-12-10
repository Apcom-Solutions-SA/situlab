// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

//go:build windows

package main

import (
	"syscall"
	"unsafe"
)

var (
	user32            = syscall.NewLazyDLL("user32.dll")
	kernel32          = syscall.NewLazyDLL("kernel32.dll")
	procSPI           = user32.NewProc("SystemParametersInfoW")
	procSetPos        = user32.NewProc("SetWindowPos")
	procDPI           = user32.NewProc("GetDpiForWindow")
	procEnumWindows   = user32.NewProc("EnumWindows")
	procGetWinPID     = user32.NewProc("GetWindowThreadProcessId")
	procIsVisible     = user32.NewProc("IsWindowVisible")
	procGetWindow     = user32.NewProc("GetWindow")
	procGetCurrentPID = kernel32.NewProc("GetCurrentProcessId")
)

// findMainWindow retrouve la fenêtre PRINCIPALE de NOTRE processus — par l'identifiant de processus, et
// jamais par le titre : « SituLab » n'est pas unique (un terminal lancé dans le dossier du projet porte le
// même nom et était attrapé à tort, ce qui redimensionnait le terminal au lieu de l'app). On énumère les
// fenêtres de premier niveau, on garde celle qui appartient à notre PID, est visible et sans propriétaire.
func findMainWindow() uintptr {
	myPID, _, _ := procGetCurrentPID.Call()
	var found uintptr
	const gwOwner = 4
	cb := syscall.NewCallback(func(hwnd uintptr, _ uintptr) uintptr {
		var pid uint32
		_, _, _ = procGetWinPID.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
		if uintptr(pid) != myPID {
			return 1 // pas à nous → continuer
		}
		if v, _, _ := procIsVisible.Call(hwnd); v == 0 {
			return 1 // invisible (fenêtre-message du picto, etc.) → continuer
		}
		if owner, _, _ := procGetWindow.Call(hwnd, gwOwner); owner != 0 {
			return 1 // fenêtre possédée (popup) → continuer
		}
		found = hwnd
		return 0 // trouvée → stop
	})
	_, _, _ = procEnumWindows.Call(cb, 0)
	return found
}

// Positionnement NATIF du popover mini (1.22.13) : collé au pixel en bas-droite de la ZONE DE TRAVAIL
// réelle (hors barre des tâches), avec prise en compte du DPI. On passe par Win32 (SPI_GETWORKAREA +
// SetWindowPos) plutôt que par Wails : les deux API ne parlent pas le même espace de coordonnées sous
// mise à l'échelle, ce qui « décollait » la fenêtre. Ici tout est en pixels physiques, cohérent.
//
// miniW/miniH sont des pixels LOGIQUES (comme le reste de l'UI) ; on les met à l'échelle du DPI de la
// fenêtre pour obtenir la taille physique attendue par SetWindowPos.
func positionMiniWindow(w, h int) bool {
	defer func() { _ = recover() }()

	type rect struct{ left, top, right, bottom int32 }
	var wa rect
	const spiGetWorkArea = 0x0030
	if r, _, _ := procSPI.Call(spiGetWorkArea, 0, uintptr(unsafe.Pointer(&wa)), 0); r == 0 {
		return false
	}

	hwnd := findMainWindow()
	if hwnd == 0 {
		return false
	}

	scale := 1.0
	if dpi, _, _ := procDPI.Call(hwnd); dpi >= 72 {
		scale = float64(dpi) / 96.0
	}
	pw := int(float64(w) * scale)
	ph := int(float64(h) * scale)
	margin := int(12 * scale)
	// Clamp : un popover agrandi (ex. modale « dire bonjour ») ne doit jamais déborder en haut de la zone
	// de travail. On borne la hauteur et on garde le bord haut au-dessus de la marge.
	if maxH := int(wa.bottom-wa.top) - 2*margin; ph > maxH {
		ph = maxH
	}
	x := int(wa.right) - pw - margin
	y := int(wa.bottom) - ph - margin
	if y < int(wa.top)+margin {
		y = int(wa.top) + margin
	}

	const (
		hwndTopmost   = ^uintptr(0) // -1 : toujours au-dessus (popover)
		swpShowWindow = 0x0040
	)
	_, _, _ = procSetPos.Call(hwnd, hwndTopmost, uintptr(x), uintptr(y), uintptr(pw), uintptr(ph), swpShowWindow)
	return true
}
