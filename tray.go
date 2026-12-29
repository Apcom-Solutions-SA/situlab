// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

//go:build windows || darwin || linux

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"fyne.io/systray"
)

// Utilitaire RÉSIDENT (1.22.13) : l'icône de la zone de notification. SituLab vit en permanence dans le
// coin de l'écran, plus comme un raccourci. Le picto reflète l'état de la session :
//   - GRISÉ   quand verrouillée (PIN de base non fait),
//   - ALLUMÉ  (logo couleur) quand déverrouillée, avec un SCINTILLEMENT périodique (réglable).
//
// Intégration Wails : fyne.io/systray.RunWithExternalLoop s'insère dans la boucle de l'application
// (nativeStart est non bloquant sur Windows/Linux et se dispatche sur la run-loop partagée sur macOS).
// Les clics (gauche → mini-vue quand l'OS l'émet ; menu → aperçu/fenêtre/verrou/quitter) rappellent
// l'App, qui pilote la fenêtre. Sous Linux (GNOME/AppIndicator) le clic gauche n'émet pas d'« Activate »
// → l'entrée de menu « Aperçu rapide » est la seule voie fiable vers la mini-vue.
//
// Sobriété : les trames d'icône sont écrites UNE fois en fichiers temporaires au démarrage, puis
// l'animation ne fait que pointer dessus (SetIconFromFilePath) — aucune réécriture disque par trame.

type trayController struct {
	app      *App
	stopLoop func() // arrête la boucle systray (dépend de l'OS : voir tray_loop_*.go)

	mu       sync.Mutex
	unlocked bool
	twinkle  bool
	retours  int               // total des retours « nouveau » (1.22.16) : pastille sur le picto
	paths    map[string]string // nom d'état -> chemin du fichier icône temporaire

	wake chan struct{} // réveille l'animateur sur changement d'état
	done chan struct{} // arrêt

	miMini   *systray.MenuItem // Aperçu rapide (mini-vue depuis le menu — indispensable sous Linux)
	miOpen   *systray.MenuItem
	miToggle *systray.MenuItem // Déverrouiller… / Verrouiller (libellé dynamique)
	miQuit   *systray.MenuItem
}

const sparkFrames = 6

func newTray(app *App) *trayController {
	tw := true
	if app != nil && app.svc != nil {
		tw = app.svc.TrayTwinkleEnabled()
	}
	return &trayController{
		app:     app,
		twinkle: tw,
		paths:   map[string]string{},
		wake:    make(chan struct{}, 1),
		done:    make(chan struct{}),
	}
}

// run démarre le picto. Appelé depuis startup (après ctx prêt). Non bloquant : la boucle systray est
// lancée par trayStart, dont la stratégie dépend de l'OS (thread verrouillé sur Windows/Linux, boucle
// externe intégrée à Wails sur macOS) — voir tray_loop_*.go.
func (t *trayController) run() {
	t.stopLoop = trayStart(t.onReady, t.onExit)
}

// stop retire le picto et arrête sa boucle.
func (t *trayController) stop() {
	select {
	case <-t.done:
	default:
		close(t.done)
	}
	if t.stopLoop != nil {
		t.stopLoop()
	}
}

// extractIcons écrit chaque trame d'icône embarquée dans un fichier temporaire réutilisable.
func (t *trayController) extractIcons() {
	dir := filepath.Join(os.TempDir(), "situlab-tray")
	_ = os.MkdirAll(dir, 0o700)
	names := []string{"locked", "unlocked"}
	for i := 0; i < sparkFrames; i++ {
		names = append(names, sparkName(i))
	}
	// Variantes « pastille de retours » (1.22.16) : badge-1..9 + badge-9plus.
	for n := 1; n <= 9; n++ {
		names = append(names, fmt.Sprintf("badge-%d", n))
	}
	names = append(names, "badge-9plus")
	for _, n := range names {
		b, err := trayIconFS.ReadFile(trayIconDir + "/" + n + trayIconExt)
		if err != nil {
			continue
		}
		p := filepath.Join(dir, n+trayIconExt)
		if err := os.WriteFile(p, b, 0o600); err == nil {
			t.paths[n] = p
		}
	}
}

func sparkName(i int) string { return "spark-" + string(rune('0'+i)) }

// badgeName : nom de l'icône résidente portant la pastille de retours (1.22.16). 0 → logo allumé nu ;
// 1..9 → le nombre dans la bulle ; au-delà → « 9+ ».
func badgeName(n int) string {
	switch {
	case n <= 0:
		return "unlocked"
	case n > 9:
		return "badge-9plus"
	default:
		return fmt.Sprintf("badge-%d", n)
	}
}

// restingUnlockedIcon : l'icône au repos en session déverrouillée — le logo allumé, ou sa variante à
// pastille quand des retours « nouveau » attendent (la charge maquette se lit d'un coup d'œil).
func (t *trayController) restingUnlockedIcon() string {
	t.mu.Lock()
	n := t.retours
	t.mu.Unlock()
	return badgeName(n)
}

// setRetours met à jour le total de retours « nouveau » (pastille + infobulle). Appelé par le relais de
// l'App après chaque rafraîchissement du badge. Réveille l'animateur pour reposer l'icône adéquate.
func (t *trayController) setRetours(n int) {
	if n < 0 {
		n = 0
	}
	t.mu.Lock()
	if t.retours == n {
		t.mu.Unlock()
		return
	}
	t.retours = n
	unlocked := t.unlocked
	t.mu.Unlock()
	if unlocked {
		switch {
		case n <= 0:
			systray.SetTooltip("SituLab — déverrouillé")
		case n == 1:
			systray.SetTooltip("SituLab — 1 retour nouveau")
		default:
			systray.SetTooltip(fmt.Sprintf("SituLab — %d retours nouveaux", n))
		}
	}
	select {
	case t.wake <- struct{}{}:
	default:
	}
}

func (t *trayController) setIcon(name string) {
	if p, ok := t.paths[name]; ok {
		_ = systray.SetIconFromFilePath(p)
	}
}

func (t *trayController) onReady() {
	t.extractIcons()
	systray.SetTitle("")
	systray.SetTooltip("SituLab")

	// État initial = celui de la session (verrouillée au lancement, sauf session déjà ouverte).
	init := false
	if t.app != nil && t.app.svc != nil {
		init = t.app.svc.Unlocked()
	}
	t.mu.Lock()
	t.unlocked = init
	t.mu.Unlock()

	// Menu (clic droit sur Windows/Linux, barre de menus sur macOS). Clic GAUCHE → mini-vue.
	// « Aperçu rapide » en tête : donne la mini-vue DEPUIS LE MENU. Sous Linux, le clic gauche
	// n'émet pas d'« Activate » (SetOnTapped muet) ⇒ c'est la seule voie fiable vers le popover ;
	// sur Windows/macOS, doublon commode du clic gauche.
	t.miMini = systray.AddMenuItem("Aperçu rapide", "Afficher la mini-vue de SituLab")
	t.miOpen = systray.AddMenuItem("Ouvrir la fenêtre", "Ouvrir SituLab en grand")
	t.miToggle = systray.AddMenuItem("Déverrouiller…", "Déverrouiller la session avec le PIN")
	systray.AddSeparator()
	t.miQuit = systray.AddMenuItem("Quitter SituLab", "Fermer l'utilitaire et retirer le picto")

	systray.SetOnTapped(func() { // clic gauche
		if t.app != nil {
			t.app.showMini()
		}
	})

	t.refreshToggle(init)

	go t.handleClicks()
	go t.animate()

	// Picto au PREMIER NIVEAU (Windows 11) : l'entrée de registre n'existe qu'une fois le picto affiché,
	// d'où le léger différé ; puis on repose l'icône courante pour que l'explorateur relise la promotion.
	go func() {
		time.Sleep(1500 * time.Millisecond)
		promoteTrayIcon()
		if unlocked, _ := t.state(); unlocked {
			t.setIcon("unlocked")
		} else {
			t.setIcon("locked")
		}
	}()
}

func (t *trayController) onExit() {}

// handleClicks relaie les clics de menu vers l'App.
func (t *trayController) handleClicks() {
	for {
		select {
		case <-t.done:
			return
		case <-t.miMini.ClickedCh:
			if t.app != nil {
				t.app.showMini()
			}
		case <-t.miOpen.ClickedCh:
			if t.app != nil {
				t.app.showFull()
			}
		case <-t.miToggle.ClickedCh:
			if t.app == nil {
				continue
			}
			t.mu.Lock()
			unl := t.unlocked
			t.mu.Unlock()
			if unl {
				_ = t.app.Lock() // verrouiller
			} else {
				t.app.showMini() // afficher la mini-vue pour la saisie du PIN
			}
		case <-t.miQuit.ClickedCh:
			if t.app != nil {
				t.app.QuitApp() // peut être annulé par l'utilisateur : la boucle continue jusqu'à stop()
			}
		}
	}
}

// setUnlocked met à jour l'état (appelé par le relais lockChg du cœur) : picto + libellé du menu.
func (t *trayController) setUnlocked(unlocked bool) {
	t.mu.Lock()
	if t.unlocked == unlocked {
		t.mu.Unlock()
		return
	}
	t.unlocked = unlocked
	t.mu.Unlock()
	t.refreshToggle(unlocked)
	select {
	case t.wake <- struct{}{}:
	default:
	}
}

// setTwinkle active/désactive le scintillement à chaud.
func (t *trayController) setTwinkle(on bool) {
	t.mu.Lock()
	t.twinkle = on
	t.mu.Unlock()
	select {
	case t.wake <- struct{}{}:
	default:
	}
}

func (t *trayController) refreshToggle(unlocked bool) {
	if t.miToggle == nil {
		return
	}
	if unlocked {
		t.miToggle.SetTitle("Verrouiller")
		systray.SetTooltip("SituLab — déverrouillé")
	} else {
		t.miToggle.SetTitle("Déverrouiller…")
		systray.SetTooltip("SituLab — verrouillé")
	}
}

func (t *trayController) state() (unlocked, twinkle bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.unlocked, t.twinkle
}

// animate pilote le picto : grisé si verrouillé ; allumé + scintillement périodique si déverrouillé.
// Interruptible par wake (changement d'état) et done (arrêt). Économe : pas de réécriture disque.
func (t *trayController) animate() {
	const restPeriod = 9 * time.Second
	for {
		unlocked, twinkle := t.state()
		if !unlocked {
			t.setIcon("locked")
			select {
			case <-t.wake:
				continue
			case <-t.done:
				return
			}
		}
		// Déverrouillé : logo allumé (ou pastille de retours) + éclat d'entrée, puis scintillement périodique.
		t.setIcon(t.restingUnlockedIcon())
		if twinkle {
			t.playSpark()
		}
		select {
		case <-t.wake:
			continue
		case <-t.done:
			return
		case <-time.After(restPeriod):
			// boucle : si toujours déverrouillé et scintillement actif, rejoue un éclat.
		}
	}
}

// playSpark joue une salve de scintillement (trames spark-*), puis restaure le logo allumé.
// S'interrompt si l'état change en cours de salve.
func (t *trayController) playSpark() {
	for i := 0; i < sparkFrames; i++ {
		if unlocked, tw := t.state(); !unlocked || !tw {
			break
		}
		t.setIcon(sparkName(i))
		select {
		case <-t.done:
			return
		case <-time.After(75 * time.Millisecond):
		}
	}
	if unlocked, _ := t.state(); unlocked {
		t.setIcon(t.restingUnlockedIcon())
	}
}
