// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

package main

// Lancement au démarrage de session (1.22.13) : SituLab étant un utilitaire résident, l'utilisateur
// peut vouloir qu'il s'ouvre (replié en tiroir) à l'ouverture de session. L'enregistrement OS est posé
// par applyAutoStart (registre Windows / LaunchAgent macOS / autostart XDG Linux), la préférence est
// persistée dans la config. Réglé depuis la fenêtre (Réglages) ; l'utilisateur garde la main.

// AutoStartEnabled renvoie l'état voulu du lancement au démarrage. Défaut ACTIF (utilitaire résident) :
// le commutateur Réglages s'affiche donc à ON tant que l'utilisateur ne l'a pas explicitement coupé.
func (a *App) AutoStartEnabled() (bool, error) {
	if err := a.ready(); err != nil {
		return false, err
	}
	return a.svc.AutoStartWanted(), nil
}

// SetAutoStart (dé)active le lancement au démarrage : pose/retire l'entrée OS PUIS persiste la préférence.
func (a *App) SetAutoStart(on bool) error {
	if err := a.ready(); err != nil {
		return err
	}
	if err := applyAutoStart(on); err != nil {
		return err
	}
	return a.svc.SetTrayAutoStart(on)
}

// StartInTray / SetStartInTray : démarrer replié en tiroir (sans fenêtre).
func (a *App) StartInTray() (bool, error) {
	if err := a.ready(); err != nil {
		return false, err
	}
	return a.svc.TrayPrefs().StartInTray, nil
}

func (a *App) SetStartInTray(on bool) error {
	if err := a.ready(); err != nil {
		return err
	}
	return a.svc.SetTrayStartInTray(on)
}

// TwinkleEnabled / SetTwinkle : scintillement du picto déverrouillé.
func (a *App) TwinkleEnabled() (bool, error) {
	if err := a.ready(); err != nil {
		return false, err
	}
	return a.svc.TrayTwinkleEnabled(), nil
}

func (a *App) SetTwinkle(on bool) error {
	if err := a.ready(); err != nil {
		return err
	}
	if err := a.svc.SetTrayTwinkle(on); err != nil {
		return err
	}
	if a.tray != nil {
		a.tray.setTwinkle(on)
	}
	return nil
}
