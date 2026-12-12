// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

package core

import "situlab/internal/config"

// Préférences de l'UTILITAIRE RÉSIDENT (zone de notification, 1.22.13). Persistées dans config.json
// (aucun secret, hors signature de politique). Même patron que LockAfterWrite : Load → mutate → Save →
// publish. Les réglages n'exigent pas de PIN (confort local), mais restent soumis à assertWritable
// (mode lecture seule).

// TrayPrefs renvoie les préférences du picto résident (défauts quand absentes).
func (s *Service) TrayPrefs() config.TrayPrefs {
	if c, err := config.Load(); err == nil {
		return c.Tray
	}
	return config.TrayPrefs{}
}

// TrayTwinkleEnabled : le scintillement du picto est-il actif ? Activé par défaut (nil).
func (s *Service) TrayTwinkleEnabled() bool {
	t := s.TrayPrefs()
	return t.Twinkle == nil || *t.Twinkle
}

func (s *Service) setTray(mut func(*config.TrayPrefs)) error {
	if err := s.assertWritable(); err != nil {
		return err
	}
	s.ioMu.Lock()
	defer s.ioMu.Unlock()
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	mut(&cfg.Tray)
	if err := cfg.Save(); err != nil {
		return err
	}
	s.publish(cfg)
	return nil
}

// AutoStartWanted : l'autostart résident est-il voulu ? SituLab étant un utilitaire RÉSIDENT, le défaut
// est ACTIF (préférence absente = nil) ; il ne vaut false que si l'utilisateur l'a explicitement coupé.
func (s *Service) AutoStartWanted() bool {
	p := s.TrayPrefs().AutoStart
	return p == nil || *p
}

// SetTrayAutoStart (dé)active le lancement de SituLab à l'ouverture de session. L'enregistrement OS
// effectif (registre Windows / LaunchAgent macOS / autostart XDG Linux) est posé par la couche App. On
// mémorise une DÉCISION explicite (pointeur non nil, false compris) pour la distinguer du défaut.
func (s *Service) SetTrayAutoStart(on bool) error {
	return s.setTray(func(t *config.TrayPrefs) { t.AutoStart = &on })
}

// SetTrayStartInTray : démarrer replié en tiroir (sans fenêtre) ou non.
func (s *Service) SetTrayStartInTray(on bool) error {
	return s.setTray(func(t *config.TrayPrefs) { t.StartInTray = on })
}

// SetTrayTwinkle active/désactive le scintillement du picto (sobriété / économie de ressources).
func (s *Service) SetTrayTwinkle(on bool) error {
	return s.setTray(func(t *config.TrayPrefs) { t.Twinkle = &on })
}

// SetTrayDisabled désactive complètement le picto résident (retour à une fenêtre classique).
func (s *Service) SetTrayDisabled(on bool) error {
	return s.setTray(func(t *config.TrayPrefs) { t.Disabled = on })
}
