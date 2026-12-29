// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

package core

import (
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"time"

	"situlab/internal/config"
)

// Purge AUTOMATIQUE des agents (1.25.4). Un rythme GLOBAL vaut pour tous les agents ; chacun peut s'en
// écarter. Chaque nuit, chaque dimanche et le 1er du mois se jouent à 3 h : poste éteint ou en veille à
// cette heure, l'échéance devient « manquée » et l'utilisateur décide dans la fenêtre. « Toutes les 30
// minutes » se joue jour et nuit, à l'heure pile et à la demie : rien à rattraper, le passage suivant suffit.

const (
	purgeHour   = 3
	purgeWindow = 3 * time.Hour // l'échéance peut encore se jouer jusqu'à 6 h
)

// Rythmes admis.
const (
	PurgeNever    = "never"
	PurgeHalfHour = "halfhour"
	PurgeDaily    = "daily"
	PurgeWeekly   = "weekly"
	PurgeMonthly  = "monthly"
)

// agentPurgeState : sidecar de planification, par agent. Handled = dernière échéance réglée (faite ou
// écartée) ; Missed = échéance manquée, en attente de réponse.
type agentPurgeState struct {
	Handled map[string]int64  `json:"handled,omitempty"`
	Missed  map[string]int64  `json:"missed,omitempty"`
	Report  *AgentPurgeReport `json:"report,omitempty"`
}

// settle règle l'échéance manquée d'un agent, s'il y en a une.
func (st *agentPurgeState) settle(key string) {
	if m := st.Missed[key]; m != 0 {
		st.Handled[key] = m
		delete(st.Missed, key)
	}
}

// AgentPurgePlan : le rythme d'un agent, tel que l'interface l'affiche.
type AgentPurgePlan struct {
	Key        string `json:"key"`
	Name       string `json:"name"`
	Override   string `json:"override"` // "" = suit le rythme global
	Freq       string `json:"freq"`     // rythme effectif
	NextUnix   int64  `json:"next_unix,omitempty"`
	MissedUnix int64  `json:"missed_unix,omitempty"`
}

// AgentPurgeStatus : tout ce que l'interface affiche de la planification.
type AgentPurgeStatus struct {
	Freq   string            `json:"freq"`
	Hour   int               `json:"hour"`
	Agents []AgentPurgePlan  `json:"agents"` // agents présents sur ce poste
	Report *AgentPurgeReport `json:"report,omitempty"`
}

func agentPurgeStateFile() string { return filepath.Join(config.Dir(), "agent_purge_state.json") }

func loadPurgeState() agentPurgeState {
	var st agentPurgeState
	if b, err := os.ReadFile(agentPurgeStateFile()); err == nil {
		_ = json.Unmarshal(b, &st)
	}
	if st.Handled == nil {
		st.Handled = map[string]int64{}
	}
	if st.Missed == nil {
		st.Missed = map[string]int64{}
	}
	return st
}

// updatePurgeState relit, modifie et réécrit l'état sous verrou.
func (s *Service) updatePurgeState(fn func(*agentPurgeState)) {
	s.agStateMu.Lock()
	defer s.agStateMu.Unlock()
	st := loadPurgeState()
	fn(&st)
	writeSidecar(agentPurgeStateFile(), st)
}

func validPurgeFreq(f string) bool {
	return slices.Contains([]string{PurgeNever, PurgeHalfHour, PurgeDaily, PurgeWeekly, PurgeMonthly}, f)
}

// purgeSchedule lit le réglage. Avant la 1.25.4 il n'existait qu'une liste « à la fermeture » : rien ne
// s'active tout seul, et un agent que l'utilisateur n'avait pas coché reste sur « jamais ».
func purgeSchedule(cfg *config.Config) config.AgentPurgeCfg {
	out := config.AgentPurgeCfg{Freq: PurgeNever, Overrides: map[string]string{}}
	if cfg.AgentPurge != nil {
		if validPurgeFreq(cfg.AgentPurge.Freq) {
			out.Freq = cfg.AgentPurge.Freq
		}
		for _, p := range knownAgents() {
			if f := cfg.AgentPurge.Overrides[p.key]; validPurgeFreq(f) {
				out.Overrides[p.key] = f
			}
		}
		return out
	}
	if len(cfg.ClosePurgeAgents) > 0 {
		for _, p := range knownAgents() {
			if !slices.Contains(cfg.ClosePurgeAgents, p.key) {
				out.Overrides[p.key] = PurgeNever
			}
		}
	}
	return out
}

// purgeFreqOf : rythme effectif d'un agent.
func purgeFreqOf(c config.AgentPurgeCfg, key string) string {
	if f := c.Overrides[key]; f != "" {
		return f
	}
	return c.Freq
}

func (p agentProfile) present() bool {
	return slices.ContainsFunc(p.zones(), func(z purgeZone) bool { return zoneRoot(z) != "" })
}

// SetAgentPurgeSchedule règle le rythme global (key vide) ou celui d'un agent (freq vide = suivre le
// global). Un agent dont le rythme change repart de maintenant : aucune échéance passée n'est réclamée.
func (s *Service) SetAgentPurgeSchedule(key, freq string) error {
	if err := s.assertWritable(); err != nil {
		return err
	}
	if key != "" {
		if _, ok := findAgent(key); !ok {
			return errors.New("agent inconnu : " + key)
		}
	}
	if !validPurgeFreq(freq) && (key == "" || freq != "") {
		return errors.New("fréquence de purge inconnue")
	}
	s.ioMu.Lock()
	cfg, err := config.Load()
	if err != nil {
		s.ioMu.Unlock()
		return err
	}
	before, after := purgeSchedule(cfg), purgeSchedule(cfg)
	switch {
	case key == "":
		after.Freq = freq
	case freq == "":
		delete(after.Overrides, key)
	default:
		after.Overrides[key] = freq
	}
	cfg.AgentPurge = &after
	cfg.ClosePurgeAgents = nil
	err = cfg.Save()
	s.ioMu.Unlock()
	if err != nil {
		return err
	}
	s.updatePurgeState(func(st *agentPurgeState) {
		for _, p := range knownAgents() {
			if purgeFreqOf(before, p.key) != purgeFreqOf(after, p.key) {
				st.Handled[p.key] = time.Now().Unix()
				delete(st.Missed, p.key)
			}
		}
	})
	return nil
}

// AgentPurgeStatus renvoie le réglage, l'échéance de chaque agent présent et le dernier rapport.
func (s *Service) AgentPurgeStatus() AgentPurgeStatus {
	st := loadPurgeState()
	out := AgentPurgeStatus{Freq: PurgeNever, Hour: purgeHour, Agents: []AgentPurgePlan{}, Report: st.Report}
	cfg, err := config.Load()
	if err != nil {
		return out
	}
	sc := purgeSchedule(cfg)
	out.Freq = sc.Freq
	for _, p := range knownAgents() {
		if !p.present() {
			continue
		}
		a := AgentPurgePlan{Key: p.key, Name: p.name, Override: sc.Overrides[p.key], Freq: purgeFreqOf(sc, p.key)}
		if a.Freq != PurgeNever {
			a.NextUnix = nextPurgeSlot(a.Freq, time.Now()).Unix()
			a.MissedUnix = st.Missed[p.key]
		}
		out.Agents = append(out.Agents, a)
	}
	return out
}

// AgentPurgeTick est appelé chaque minute par la fenêtre résidente. Les agents dont l'échéance tombe sont
// purgés ensemble (un seul rapport) ; ceux dont la nuit est passée sont déclarés manqués.
// Renvoie vrai si l'état a changé.
func (s *Service) AgentPurgeTick(now time.Time) bool {
	cfg, err := config.Load()
	if err != nil {
		return false
	}
	sc := purgeSchedule(cfg)
	st := loadPurgeState()
	due, missed, fresh, freqs := map[string]int64{}, map[string]int64{}, []string{}, []string{}
	for _, p := range knownAgents() {
		freq := purgeFreqOf(sc, p.key)
		if freq == PurgeNever || !p.present() {
			continue
		}
		// Agent nouveau, réglage venu d'un autre poste, ou échéance dans le futur (l'horloge a reculé) : on
		// compte à partir d'ici.
		if h := st.Handled[p.key]; h == 0 || h > now.Unix() {
			fresh = append(fresh, p.key)
			continue
		}
		slot := lastPurgeSlot(freq, now)
		switch {
		case slot.Unix() <= st.Handled[p.key] || slot.Unix() == st.Missed[p.key]:
		case now.Sub(slot) < purgeWindow:
			due[p.key] = slot.Unix()
			freqs = append(freqs, freq)
		default:
			missed[p.key] = slot.Unix()
		}
	}
	if len(fresh)+len(missed) > 0 {
		s.updatePurgeState(func(st *agentPurgeState) {
			for _, k := range fresh {
				st.Handled[k] = now.Unix()
			}
			maps.Copy(st.Missed, missed)
		})
	}
	s.logMissedPurge(missed)
	if len(due) == 0 {
		return len(missed) > 0
	}
	rep, err := s.PurgeAgents(slices.Collect(maps.Keys(due)), PurgeAuto)
	if purgeRetry(err) {
		return len(missed) > 0 // on retente à la minute suivante
	}
	if err != nil || !quietPurge(freqs, rep, st.Report) {
		s.LogPurge("auto", PurgeAuto, rep, err)
	}
	if err != nil || rep.Stopped {
		return len(missed) > 0 // interrompue : l'échéance reste due au prochain lancement
	}
	s.updatePurgeState(func(st *agentPurgeState) {
		for k, slot := range due {
			st.Handled[k] = slot
			delete(st.Missed, k)
		}
	})
	return true
}

// missedAgents : agents présents, encore planifiés, dont l'échéance a été manquée.
func (s *Service) missedAgents() []string {
	var out []string
	for _, a := range s.AgentPurgeStatus().Agents {
		if a.MissedUnix != 0 {
			out = append(out, a.Key)
		}
	}
	return out
}

// DismissMissedPurge : l'utilisateur a répondu non. Rien n'est effacé, on attend la prochaine échéance.
func (s *Service) DismissMissedPurge() {
	keys := s.missedAgents()
	s.updatePurgeState(func(st *agentPurgeState) {
		for _, k := range keys {
			st.settle(k)
		}
	})
}

// RunMissedPurge : l'utilisateur a répondu oui. Seuls les agents en retard sont purgés ; leur échéance est
// réglée par storePurgeReport, donc uniquement si la purge a eu lieu.
func (s *Service) RunMissedPurge() (AgentPurgeReport, error) {
	return s.PurgeAgents(s.missedAgents(), PurgeMissed)
}

// storePurgeReport conserve le rapport ; un passage automatique qui n'a rien effacé ne remplace pas le
// précédent. Toute purge d'un agent, même manuelle, règle son échéance manquée.
func (s *Service) storePurgeReport(rep AgentPurgeReport) {
	s.updatePurgeState(func(st *agentPurgeState) {
		if rep.Trigger != PurgeAuto || rep.Stopped || rep.Files > 0 || rep.lockedFiles() > 0 || st.Report == nil {
			st.Report = &rep
		}
		if rep.Stopped {
			return
		}
		for _, r := range rep.Agents {
			st.settle(r.Key)
		}
	})
}

// lastPurgeSlot : dernière échéance atteinte à l'instant now (heure locale).
func lastPurgeSlot(freq string, now time.Time) time.Time {
	if freq == PurgeHalfHour {
		return now.Truncate(30 * time.Minute)
	}
	at := func(y int, m time.Month, d int) time.Time {
		return time.Date(y, m, d, purgeHour, 0, 0, 0, now.Location())
	}
	y, m, d := now.Date()
	if freq == PurgeMonthly {
		if t := at(y, m, 1); !t.After(now) {
			return t
		}
		return at(y, m-1, 1)
	}
	t := at(y, m, d)
	if t.After(now) {
		d--
		t = at(y, m, d)
	}
	if freq == PurgeWeekly {
		t = at(y, m, d-int(t.Weekday())) // time.Sunday vaut 0
	}
	return t
}

// nextPurgeSlot : première échéance après now.
func nextPurgeSlot(freq string, now time.Time) time.Time {
	t := lastPurgeSlot(freq, now)
	switch freq {
	case PurgeHalfHour:
		return t.Add(30 * time.Minute)
	case PurgeMonthly:
		return t.AddDate(0, 1, 0)
	case PurgeWeekly:
		return t.AddDate(0, 0, 7)
	}
	return t.AddDate(0, 0, 1)
}
