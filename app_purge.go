// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

package main

import (
	"time"

	wailsrt "github.com/wailsapp/wails/v2/pkg/runtime"

	"situlab/internal/core"
)

// Purge des données des agents IA : gestes de la FENÊTRE uniquement (ni CLI, ni démon, ni MCP).

// purgeScheduler joue la purge automatique. L'utilitaire réside en permanence : une vérification par minute
// suffit, y compris au réveil du poste. Aucun secret n'est requis, donc la session peut être verrouillée.
func (a *App) purgeScheduler() {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		if a.svc != nil && !a.closing.Load() && a.resident.Load() && a.purgeTick() && a.ctx != nil {
			wailsrt.EventsEmit(a.ctx, "agentpurge:state", nil)
		}
		select {
		case <-a.ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (a *App) purgeTick() bool {
	a.purging.RLock()
	defer a.purging.RUnlock()
	return a.svc.AgentPurgeTick(time.Now())
}

// stopPurge interrompt la purge en cours et attend qu'elle ait écrit son rapport et sa trace au journal :
// des fichiers effacés sans trace seraient introuvables. Attente bornée, la fermeture ne se bloque jamais.
func (a *App) stopPurge() {
	if a.svc == nil {
		return
	}
	a.svc.StopAgentPurge()
	done := make(chan struct{})
	go func() {
		a.purging.Lock()
		defer a.purging.Unlock()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
	}
}

// Agents liste les agents IA de ce poste : ce qu'une purge libérerait, ce qu'elle garderait.
func (a *App) Agents() []core.AgentInfo {
	if a.ready() != nil {
		return nil
	}
	return a.svc.Agents()
}

// AgentPurgePreview détaille ce qui partirait et ce qui resterait pour un agent.
func (a *App) AgentPurgePreview(key string) ([]core.AgentEntry, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	return a.svc.AgentPurgePreview(key)
}

// PurgeAgents lance la purge demandée dans la fenêtre et renvoie son rapport.
func (a *App) PurgeAgents(keys []string) (core.AgentPurgeReport, error) {
	return a.purge(core.PurgeManual, func() (core.AgentPurgeReport, error) { return a.svc.PurgeAgents(keys, core.PurgeManual) })
}

// AgentPurgeStatus : réglage, prochaine échéance, échéance manquée, dernier rapport.
func (a *App) AgentPurgeStatus() core.AgentPurgeStatus {
	if a.ready() != nil {
		return core.AgentPurgeStatus{}
	}
	return a.svc.AgentPurgeStatus()
}

// SetAgentPurgeSchedule règle la purge automatique : rythme global (key vide) ou propre à un agent.
func (a *App) SetAgentPurgeSchedule(key, freq string) error {
	if err := a.ready(); err != nil {
		return err
	}
	return a.svc.SetAgentPurgeSchedule(key, freq)
}

// AnswerMissedPurge : réponse à « purge automatique non réalisée ». Oui → purge et rapport ; non → on
// attend la prochaine échéance.
func (a *App) AnswerMissedPurge(yes bool) (core.AgentPurgeReport, error) {
	if err := a.ready(); err != nil {
		return core.AgentPurgeReport{}, err
	}
	if !yes {
		a.svc.DismissMissedPurge()
		return core.AgentPurgeReport{}, nil
	}
	return a.purge(core.PurgeMissed, a.svc.RunMissedPurge)
}

// purge exécute et trace au journal local, avec le détail.
func (a *App) purge(trigger string, run func() (core.AgentPurgeReport, error)) (core.AgentPurgeReport, error) {
	if err := a.ready(); err != nil {
		return core.AgentPurgeReport{}, err
	}
	a.purging.RLock()
	defer a.purging.RUnlock()
	rep, err := run()
	a.svc.LogPurge("fenetre", trigger, rep, err)
	return rep, err
}
