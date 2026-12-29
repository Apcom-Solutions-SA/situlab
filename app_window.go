// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

package main

import (
	"os"
	"os/exec"
	"sync/atomic"

	"situlab/internal/config"

	wailsrt "github.com/wailsapp/wails/v2/pkg/runtime"
)

// Utilitaire résident (1.22.13) : SituLab vit dans la zone de notification. La MÊME fenêtre Wails
// (une seule, contrainte v2) prend deux visages, pilotés ici depuis Go :
//
//   - "mini"   : popover compact collé en bas-droite au-dessus du picto (always-on-top), déverrouillage
//                PIN puis mini tableau de bord. Se replie quand il perd le focus (MiniBlur).
//   - "full"   : la fenêtre complète d'aujourd'hui (centrée).
//   - "hidden" : repliée en tiroir (plus dans la barre des tâches) ; seul le picto subsiste.
//
// Le frontend applique le mode via l'événement Wails "window:mode" (classe CSS sur <body>). Les
// bascules de taille/position/always-on-top sont faites ICI (natif), le contenu côté front.

const (
	miniW = 380
	miniH = 564
	fullW = 1360
	fullH = 920

	modeHidden = "hidden"
	modeMini   = "mini"
	modeFull   = "full"
)

// winMode : mode courant de la fenêtre (atomic — lu/écrit depuis les goroutines du picto et du front).
var winMode atomic.Value // string

func (a *App) setMode(mode string) {
	winMode.Store(mode)
	if a.ctx != nil {
		wailsrt.EventsEmit(a.ctx, "window:mode", mode)
	}
}

// WindowMode renvoie le mode courant ("hidden"/"mini"/"full"). Binding front.
func (a *App) WindowMode() string {
	if m, ok := winMode.Load().(string); ok {
		return m
	}
	return modeHidden
}

// miniBottomRight calcule la position d'un popover de taille (w,h), collé en bas-droite de l'écran
// principal, au-dessus de la zone de notification (marge pour dégager la barre des tâches). Best-effort :
// à défaut d'info écran, on retombe sur un placement raisonnable. (Repli hors Windows ; sur Windows le
// placement précis au pixel passe par positionMiniWindow.)
func (a *App) miniBottomRight(w, h int) (int, int) {
	const margin = 12
	const taskbar = 56 // dégagement approximatif de la barre des tâches (ajusté à l'écran)
	if a.ctx != nil {
		if screens, err := wailsrt.ScreenGetAll(a.ctx); err == nil {
			for _, s := range screens {
				if s.IsPrimary || s.IsCurrent {
					sw, sh := s.Size.Width, s.Size.Height
					if sw > 0 && sh > 0 {
						return sw - w - margin, sh - h - taskbar
					}
				}
			}
		}
	}
	return 1920 - w - margin, 1080 - h - taskbar
}

// showMini affiche le popover mini en bas-droite, always-on-top, et donne le focus (clavier pour le PIN).
// Le placement passe par Win32 natif (positionMiniWindow) pour un collage au pixel sur la zone de travail
// réelle, DPI compris ; hors Windows, repli sur le placement Wails.
func (a *App) showMini() {
	if a.ctx == nil {
		return
	}
	wailsrt.WindowSetAlwaysOnTop(a.ctx, true)
	a.setMode(modeMini)
	wailsrt.WindowUnminimise(a.ctx)
	wailsrt.WindowShow(a.ctx)
	if !positionMiniWindow(miniW, miniH) {
		x, y := a.miniBottomRight(miniW, miniH)
		wailsrt.WindowSetSize(a.ctx, miniW, miniH)
		wailsrt.WindowSetPosition(a.ctx, x, y)
	}
	wailsrt.WindowExecJS(a.ctx, "window.focus && window.focus();")
}

// MiniResize ré-ancre le popover à une taille LOGIQUE (w,h) donnée, toujours collé en bas-droite. Sert à
// agrandir TEMPORAIREMENT le popover pour une interaction riche (ex. la modale « dire bonjour ») puis à
// le rendre à sa taille nominale — l'invariant « jamais de scroll vertical dans l'utilitaire » tient
// ainsi sans jamais passer en plein écran. Ignoré hors mode mini.
func (a *App) MiniResize(w, h int) {
	if a.ctx == nil || a.WindowMode() != modeMini {
		return
	}
	if w <= 0 {
		w = miniW
	}
	if h <= 0 {
		h = miniH
	}
	if !positionMiniWindow(w, h) {
		x, y := a.miniBottomRight(w, h)
		wailsrt.WindowSetSize(a.ctx, w, h)
		wailsrt.WindowSetPosition(a.ctx, x, y)
	}
}

// showFull affiche la fenêtre complète (centrée, taille nominale), sans always-on-top.
func (a *App) showFull() {
	if a.ctx == nil {
		return
	}
	wailsrt.WindowSetAlwaysOnTop(a.ctx, false)
	wailsrt.WindowSetSize(a.ctx, fullW, fullH)
	a.setMode(modeFull)
	wailsrt.WindowUnminimise(a.ctx)
	wailsrt.WindowShow(a.ctx)
	wailsrt.WindowCenter(a.ctx)
	wailsrt.WindowExecJS(a.ctx, "window.focus && window.focus();")
}

// dockToTray replie la fenêtre en tiroir : elle disparaît (pas dans la barre des tâches), le picto reste.
func (a *App) dockToTray() {
	if a.ctx == nil {
		return
	}
	wailsrt.WindowSetAlwaysOnTop(a.ctx, false)
	a.setMode(modeHidden)
	wailsrt.WindowHide(a.ctx)
}

// --- Bindings appelés par le frontend ---

// EnterFull : le bouton « Agrandir » de la mini-vue ouvre la fenêtre complète.
func (a *App) EnterFull() { a.showFull() }

// EnterMini : revenir au format mini (rare ; surtout pour symétrie).
func (a *App) EnterMini() { a.showMini() }

// DockToTray : « mettre en tiroir » depuis la barre de titre maison.
func (a *App) DockToTray() { a.dockToTray() }

// MiniBlur : le front signale que la fenêtre a perdu le focus. En mode mini, on se replie en tiroir
// (comportement popover). En plein écran, on ne fait rien.
func (a *App) MiniBlur() {
	if a.WindowMode() == modeMini {
		a.dockToTray()
	}
}

// presentInitial décide de l'affichage au démarrage (appelé à domReady, fenêtre créée cachée) :
//   - premier lancement (aucun PIN) → fenêtre complète (onboarding) ;
//   - résident + « démarrer en tiroir » → rester replié (seul le picto paraît) ;
//   - sinon → fenêtre complète.
func (a *App) presentInitial() {
	// Déverrouillage depuis le popover : le front recharge la page (location.reload) pour (re)monter l'app
	// complète derrière. domReady rappelle presentInitial — mais on vient du mini et on veut y RESTER (ne
	// pas rouvrir la grande fenêtre). Si un mode mini est déjà actif, on le conserve.
	if a.WindowMode() == modeMini {
		a.showMini()
		return
	}
	// Relance demandée depuis la fenêtre : on la rouvre, même si SituLab démarre d'ordinaire en tiroir.
	if os.Getenv(relaunchEnv) != "" {
		_ = os.Unsetenv(relaunchEnv)
		a.showFull()
		return
	}
	resident, startInTray := true, false
	pinSet := false
	if a.svc != nil {
		tp := a.svc.TrayPrefs()
		resident = !tp.Disabled
		startInTray = tp.StartInTray
		pinSet = a.svc.PINSet()
	}
	if resident && startInTray && pinSet {
		a.setMode(modeHidden) // rester en tiroir ; le picto est l'entrée
		return
	}
	a.showFull()
}

// QuitApp : quitter complètement l'utilitaire (menu du picto ou bouton d'arrêt de la barre de titre).
func (a *App) QuitApp() {
	a.relaunch.Store(false)
	a.quit()
}

// RelaunchApp : fermer, puis rouvrir SituLab à neuf (la session repart verrouillée).
func (a *App) RelaunchApp() {
	a.relaunch.Store(true)
	a.quit()
}

// quit ferme SituLab. S'il faut d'abord poser une question (sauvegarde due), la fenêtre est affichée :
// posée dans une fenêtre repliée, la question restait invisible et SituLab tournait sans picto (corrigé
// en 1.25.4). Le picto part dans shutdown.
func (a *App) quit() {
	if a.ctx == nil {
		return
	}
	if a.mustAskBeforeClose() {
		a.showFull()
	}
	a.quitting.Store(true)
	wailsrt.Quit(a.ctx)
}

// relaunchEnv signale au nouveau processus qu'il est né d'une relance.
const relaunchEnv = "SITULAB_RELAUNCH"

// relaunchSelf ouvre un nouveau SituLab, indépendant de celui qui se termine.
func relaunchSelf() error {
	exe, err := config.SelfExe()
	if err != nil {
		return err
	}
	cmd := exec.Command(exe)
	cmd.Env = append(os.Environ(), relaunchEnv+"=1")
	detachProcess(cmd)
	return cmd.Start()
}
