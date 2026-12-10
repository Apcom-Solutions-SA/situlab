// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

//go:build !windows

package main

// Hors Windows : pas de positionnement natif spécifique ici — l'appelant retombe sur le placement Wails
// (voir showMini). Renvoie false pour signaler « non géré ».
func positionMiniWindow(int, int) bool { return false }
