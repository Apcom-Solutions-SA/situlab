// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

//go:build windows

package main

import "embed"

// Icônes de la zone de notification — format .ico (Windows). Générées par build/tray/gen_icons.py
// (reproductibles) : logo SituLab allumé/grisé + trames de scintillement. Embarquées dans le binaire.
//
//go:embed build/tray/win/*.ico
var trayIconFS embed.FS

const trayIconDir = "build/tray/win"
const trayIconExt = ".ico"
