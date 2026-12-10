// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

//go:build darwin || linux

package main

import "embed"

// Icônes de la zone de notification — format .png (macOS / Linux). Générées par build/tray/gen_icons.py.
// Mêmes états que la version Windows (logo allumé/grisé + scintillement).
//
//go:embed build/tray/png/*.png
var trayIconFS embed.FS

const trayIconDir = "build/tray/png"
const trayIconExt = ".png"
