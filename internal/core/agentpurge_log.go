// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

package core

import (
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"situlab/internal/journal"
)

// Trace des purges d'agents au journal local : déclencheur, agents, détail chiffré et état. Une suppression
// définitive doit pouvoir être relue : elle est retenue même au niveau « échecs seulement ».

// États d'une purge.
const (
	purgeOK      = "ok"
	purgePartial = "partial" // des fichiers ont résisté, tenus par un programme, ou la purge a été interrompue
	purgeFailed  = "failed"  // rien n'a pu être supprimé
)

var purgeTriggerName = map[string]string{
	PurgeManual: "purge manuelle", PurgeAuto: "purge automatique", PurgeMissed: "purge automatique rattrapée",
}

func (r AgentPurgeReport) lockedFiles() (n int) {
	for _, a := range r.Agents {
		n += a.LockedFiles
	}
	return n
}

func (r AgentPurgeReport) outcome() string {
	switch {
	case r.Stopped:
		return purgePartial
	case r.lockedFiles() == 0:
		return purgeOK
	case r.Files > 0:
		return purgePartial
	}
	return purgeFailed
}

// LogPurge inscrit une purge au journal. err : la purge n'a pas pu se lancer.
func (s *Service) LogPurge(actor, trigger string, rep AgentPurgeReport, err error) {
	if s.jnl == nil {
		return
	}
	e := journal.Entry{Time: time.Now(), Actor: actor, Op: "agent.purge", Target: purgeTriggerName[trigger], OK: err == nil, DurMs: rep.DurationMs, Keep: true}
	if err != nil {
		e.Err = err.Error()
		s.jnl.Log(e)
		return
	}
	switch rep.outcome() {
	case purgePartial:
		e.Status = journal.StatusPartial
	case purgeFailed:
		e.OK = false
		e.Err = "aucun fichier supprimé : " + frFiles(rep.lockedFiles()) + " en échec, tenus par un programme"
	}
	e.Detail = append(e.Detail, "Total : "+frDeleted(rep.Files, rep.Freed))
	if rep.Stopped {
		e.Detail = append(e.Detail, "Interrompue par la fermeture de SituLab")
	}
	for _, a := range rep.Agents {
		e.Detail = append(e.Detail, a.Name+" : "+strings.Join(a.summary(), " ; "))
	}
	s.jnl.Log(e)
}

// logMissedPurge inscrit les échéances de nuit non réalisées.
func (s *Service) logMissedPurge(missed map[string]int64) {
	if s.jnl == nil || len(missed) == 0 {
		return
	}
	e := journal.Entry{Time: time.Now(), Actor: "auto", Op: "agent.purge", Target: "purge automatique non réalisée", OK: true, Status: journal.StatusMissed, Keep: true}
	for _, p := range knownAgents() {
		if at := missed[p.key]; at != 0 {
			e.Detail = append(e.Detail, p.name+" : prévue le "+time.Unix(at, 0).Format("02.01.2006 à 15:04")+", poste éteint, en veille ou SituLab fermé")
		}
	}
	s.jnl.Log(e)
}

func (a AgentPurgeResult) summary() []string {
	out := []string{frDeleted(a.Files, a.Freed)}
	switch {
	case a.Sessions == 1:
		out = append(out, "1 session ouverte épargnée, "+frSize(a.SessionBytes))
	case a.Sessions > 1:
		out = append(out, strconv.Itoa(a.Sessions)+" sessions ouvertes épargnées, "+frSize(a.SessionBytes))
	case a.SessionFiles > 0:
		out = append(out, "données récentes épargnées, "+frSize(a.SessionBytes))
	}
	if a.KeptBytes > 0 {
		out = append(out, "login, réglages et contenus non reconnus gardés, "+frSize(a.KeptBytes))
	}
	if a.LockedFiles > 0 {
		out = append(out, frFiles(a.LockedFiles)+" en échec (tenus par un programme), "+frSize(a.LockedBytes)+" ("+strings.Join(a.Locked, ", ")+")")
	}
	return out
}

// sameDeadEnd : un passage de 30 minutes qui n'a rien effacé n'apprend rien de plus que le précédent.
func sameDeadEnd(rep AgentPurgeReport, prev *AgentPurgeReport) bool {
	if rep.Files > 0 || rep.Stopped {
		return false
	}
	return rep.lockedFiles() == 0 || (prev != nil && prev.Files == 0 && prev.lockedFiles() == rep.lockedFiles())
}

// quietPurge : faut-il taire ce passage au journal ? Seulement s'il vient du rythme de 30 minutes.
func quietPurge(freqs []string, rep AgentPurgeReport, prev *AgentPurgeReport) bool {
	return !slices.ContainsFunc(freqs, func(f string) bool { return f != PurgeHalfHour }) && sameDeadEnd(rep, prev)
}

// purgeRetry : une autre purge tourne, ou la lecture seule est active. On retentera, ce n'est pas un échec.
func purgeRetry(err error) bool { return errors.Is(err, ErrPurgeBusy) || errors.Is(err, ErrReadOnly) }

func frDeleted(n int, b int64) string {
	switch n {
	case 0:
		return "aucun fichier supprimé"
	case 1:
		return "1 fichier supprimé, " + frSize(b) + " libérés"
	}
	return frFiles(n) + " supprimés, " + frSize(b) + " libérés"
}

func frFiles(n int) string {
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + " " + s[i:]
	}
	if n > 1 {
		return s + " fichiers"
	}
	return s + " fichier"
}

func frSize(b int64) string {
	units := []string{"o", "Ko", "Mo", "Go"}
	v, i := float64(b), 0
	for v >= 1024 && i < len(units)-1 {
		v, i = v/1024, i+1
	}
	prec := 1
	if i < 2 || (i == 2 && v >= 10) {
		prec = 0
	}
	return strings.Replace(strconv.FormatFloat(v, 'f', prec, 64), ".", ",", 1) + " " + units[i]
}
