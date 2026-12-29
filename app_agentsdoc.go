// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

package main

import (
	"os"
	"time"

	wailsrt "github.com/wailsapp/wails/v2/pkg/runtime"

	"situlab/internal/core"
	"situlab/internal/nav"
)

const agentsDocEvery = 30 * time.Minute

// agentsDocLoop tient la fiche AGENTS.md à jour : à l'ouverture, toutes les 30 minutes, et dès qu'un
// navigateur est appairé ou retiré. Seule la fenêtre résidente s'en charge.
func (a *App) agentsDocLoop() {
	t := time.NewTicker(agentsDocEvery)
	defer t.Stop()
	for {
		if _, err := os.Stat(purgeMark()); err != nil && a.resident.Load() && !a.closing.Load() && !a.stopped.Load() {
			_, _ = a.syncAgentsDoc("auto", false) // l'échec est au journal et sur la page « Agent IA »
		}
		select {
		case <-a.ctx.Done():
			return
		case <-t.C:
		case <-a.docWake:
		}
	}
}

// wakeAgentsDoc demande une vérification sans attendre l'échéance. Ne bloque jamais.
func (a *App) wakeAgentsDoc() {
	select {
	case a.docWake <- struct{}{}:
	default:
	}
}

func (a *App) syncAgentsDoc(actor string, create bool) (bool, error) {
	var browser *nav.Status // reste nil si l'état du navigateur est illisible
	if v, err := a.NavState(); err == nil {
		browser = &v.Status
	}
	changed, err := a.svc.SyncAgentsDoc(actor, agentsDoc, browser, create)
	if a.ctx != nil {
		wailsrt.EventsEmit(a.ctx, "agentsdoc:changed")
	}
	return changed, err
}

// AgentsDocStatus : dernière mise à jour et dernière vérification de la fiche.
func (a *App) AgentsDocStatus() core.AgentsDocStatus {
	if a.ready() != nil {
		return core.AgentsDocStatus{}
	}
	return a.svc.AgentsDocStatus()
}

// SaveAgentsDocToSource enregistre la fiche dans le dossier de SituLab, ou la met à jour tout de suite. Dit si
// elle a changé.
func (a *App) SaveAgentsDocToSource() (bool, error) {
	if err := a.ready(); err != nil {
		return false, err
	}
	return a.syncAgentsDoc("fenetre", true)
}

// DeleteAgentsDocFromSource supprime la fiche, pour refaire la mise en route depuis zéro (1.18.1).
func (a *App) DeleteAgentsDocFromSource() error {
	if err := a.ready(); err != nil {
		return err
	}
	return a.svc.DeleteAgentsDoc()
}
