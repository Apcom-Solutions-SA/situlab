// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

//go:build !windows && !darwin && !linux

package main

// Plateformes sans zone de notification : l'utilitaire résident est un no-op (SituLab reste une
// fenêtre classique). Présent pour la complétude de compilation ; les cibles réelles sont
// Windows / macOS / Linux (voir tray.go).

type trayController struct{ app *App }

func newTray(app *App) *trayController     { return &trayController{app: app} }
func (t *trayController) run()             {}
func (t *trayController) stop()            {}
func (t *trayController) setUnlocked(bool) {}
func (t *trayController) setTwinkle(bool)  {}
