// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"situlab/internal/config"
	"situlab/internal/daemon"
	"situlab/internal/ipc"
	"situlab/internal/nav"

	wailsrt "github.com/wailsapp/wails/v2/pkg/runtime"
)

// Dialogue avec le navigateur (1.26), côté programme et fenêtre. La logique est dans internal/nav.

// nativeHost relaie l'extension SituLab vers le démon. Il ne démarre jamais SituLab : sans démon il s'arrête
// aussitôt, et l'extension réessaie d'elle-même. La sortie standard ne porte que des messages du protocole.
func nativeHost(allowed bool) int {
	releaseOwnConsole()
	if !allowed {
		return 1
	}
	cl, err := ipc.Dial(ipc.SocketPath())
	if err != nil {
		return 1
	}
	ch, err := cl.Open(ipc.Request{Op: daemon.OpNavRelay}, nav.MaxToBrowser, nav.MaxFromBrowser)
	if err != nil {
		return 1
	}
	if nav.Relay(os.Stdin, os.Stdout, ch) != nil {
		return 1
	}
	return 0
}

// NavView est l'écran « Navigateur » des réglages.
type NavView struct {
	nav.Status
	// Here : cette fenêtre tient la liaison. Sinon une autre fenêtre la tient, et les réglages s'y font.
	Here   bool            `json:"here"`
	Shared []nav.ShareView `json:"shared"` // vide tant que le dialogue est fermé
}

// NavState décrit le dialogue avec le navigateur.
func (a *App) NavState() (NavView, error) {
	if err := a.ready(); err != nil {
		return NavView{}, err
	}
	if a.resident.Load() {
		v := NavView{Status: a.nav.Status(), Here: true}
		v.Shared, _ = a.nav.Shares(0)
		return v, nil
	}
	v := NavView{}
	cl, err := ipc.Dial(ipc.SocketPath())
	if err != nil {
		return v, err
	}
	defer func() { _ = cl.Close() }()
	resp, err := cl.Call(ipc.Request{Op: daemon.OpNavStatus, Actor: "fenetre"})
	if err == nil && !resp.OK {
		err = errors.New("l'autre fenêtre SituLab est d'une version qui ne connaît pas le navigateur")
	}
	if err != nil {
		return v, err
	}
	return v, json.Unmarshal(resp.Data, &v.Status)
}

// navHere garde les gestes à la fenêtre qui tient la liaison.
func (a *App) navHere() error {
	if err := a.ready(); err != nil {
		return err
	}
	if !a.resident.Load() {
		return errors.New("une autre fenêtre SituLab tient la liaison : faites ce réglage là-bas")
	}
	return nil
}

// SetNavPolicy change la règle du dialogue. Le PIN n'est lu que pour « toujours ».
func (a *App) SetNavPolicy(policy, pin string) error {
	if err := a.navHere(); err != nil {
		return err
	}
	return a.nav.SetPolicy(policy, pin)
}

// RevokeBrowser retire un navigateur appairé, avec effet immédiat.
func (a *App) RevokeBrowser(id string) error {
	if err := a.navHere(); err != nil {
		return err
	}
	return a.nav.Revoke(id)
}

// DropShare efface un partage reçu ; sans identifiant, tous.
func (a *App) DropShare(id string) error {
	if err := a.navHere(); err != nil {
		return err
	}
	a.nav.DropShare(id)
	return nil
}

// SetProjectOrigins fixe les adresses web d'un projet.
func (a *App) SetProjectOrigins(name string, addresses []string) error {
	if err := a.ready(); err != nil {
		return err
	}
	return a.svc.SetProjectOrigins(name, addresses)
}

func (a *App) emitNavChanged() {
	a.wakeAgentsDoc() // la fiche nomme les navigateurs appairés
	if a.ctx != nil {
		wailsrt.EventsEmit(a.ctx, "nav:changed")
	}
}

// askPairing ouvre la fenêtre d'appairage : code à comparer, puis PIN.
func (a *App) askPairing(ctx context.Context, r nav.PairRequest) (string, nav.PairAnswer) {
	pin, outcome := a.prompter.prompt(ctx, "Appairer ce navigateur avec SituLab", r, "navpair", "")
	switch outcome {
	case daemon.PINConfirmed:
		return pin, nav.PairConfirmed
	case daemon.PINTimedOut:
		return "", nav.PairExpired
	}
	return "", nav.PairRefused
}

// takeOver reprend le service des agents et des navigateurs quand la fenêtre qui le tenait s'est fermée.
// Elle ne le fait pas pendant, ni après, un effacement complet des données : il n'y a plus rien à servir.
func (a *App) takeOver() {
	key := filepath.Join(config.Dir(), "device.key") // présente tant que les données existent
	_, err := os.Stat(key)
	had := err == nil
	for range time.Tick(5 * time.Second) {
		if a.stopped.Load() || a.daemonSrv.Load() != nil {
			return
		}
		if _, err := os.Stat(key); had && errors.Is(err, os.ErrNotExist) {
			return
		}
		if _, err := os.Stat(purgeMark()); err == nil || a.closing.Load() {
			continue
		}
		if !ipc.Alive(ipc.SocketPath()) {
			a.startDaemon()
		}
	}
}

// purgeMark est le témoin d'un effacement en cours, pour les autres fenêtres. Il disparaît avec les données.
func purgeMark() string { return filepath.Join(config.Dir(), "purge.lock") }
