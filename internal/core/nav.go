// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

package core

import (
	"context"
	"fmt"
	"strings"

	"situlab/internal/config"
	"situlab/internal/journal"
	"situlab/internal/nav"
)

// NewNav prépare le dialogue avec le navigateur (1.26). askPIN ouvre la fenêtre d'appairage, changed signale
// à l'interface que l'état a bougé.
func (s *Service) NewNav(askPIN func(context.Context, nav.PairRequest) (string, nav.PairAnswer), changed func()) *nav.Hub {
	return nav.New(nav.Env{
		Version:   s.version,
		Dir:       config.Dir(),
		DeviceKey: s.devKey,
		Declare:   !config.Isolated(), // une instance d'essai ne détourne pas le navigateur du poste
		Unlocked:  s.Unlocked,
		PINSet:    s.PINSet,
		VerifyPIN: s.VerifyPIN,
		AskPIN:    askPIN,
		Project:   s.projectAt,
		Log: func(e journal.Entry) {
			if s.jnl != nil {
				s.jnl.Log(e)
			}
		},
		Changed: changed,
	})
}

// projectAt rend le dépôt atelier et le spoke du projet qui porte cette origine web, sinon deux vides.
func (s *Service) projectAt(origin string) (repo, spoke string) {
	for _, p := range s.Projects() {
		for _, o := range p.WebOrigins {
			if o == origin {
				return p.Atelier.Repo, p.SpokeRef
			}
		}
	}
	return "", ""
}

// SetProjectOrigins fixe les adresses web d'un projet. Chaque adresse est ramenée à son origine
// (« https://exemple.ch ») et n'appartient qu'à un projet. Désignation réservée à la fenêtre.
func (s *Service) SetProjectOrigins(name string, addresses []string) error {
	if err := s.assertWritable(); err != nil {
		return err
	}
	s.ioMu.Lock()
	defer s.ioMu.Unlock()
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	p := cfg.FindProject(name)
	if p == nil {
		return fmt.Errorf("projet introuvable : %q", name)
	}
	owner := map[string]string{}
	for _, x := range cfg.Projects {
		if !eqProjName(x.Name, name) {
			for _, o := range x.WebOrigins {
				owner[o] = x.Name
			}
		}
	}
	var out []string
	seen := map[string]bool{}
	for _, a := range addresses {
		if a = strings.TrimSpace(a); a == "" {
			continue
		}
		o, ok := nav.Origin(a)
		if !ok {
			return fmt.Errorf("adresse web non reconnue : « %s » (exemple : https://exemple.ch)", a)
		}
		if other := owner[o]; other != "" {
			return fmt.Errorf("%s appartient déjà au projet « %s »", o, other)
		}
		if !seen[o] {
			seen[o] = true
			out = append(out, o)
		}
	}
	p.WebOrigins = out
	if err := cfg.Save(); err != nil {
		return err
	}
	s.publish(cfg)
	return nil
}

// agentNames : programmes d'agents reconnus, et le nom montré à l'utilisateur.
var agentNames = map[string]string{
	"claude": "Claude Code", "claude-code": "Claude Code", "codex": "Codex", "gemini": "Gemini CLI",
	"gemini-cli": "Gemini CLI", "copilot": "GitHub Copilot", "cursor": "Cursor", "cursor-agent": "Cursor",
	"windsurf": "Windsurf", "opencode": "OpenCode", "aider": "Aider", "goose": "Goose",
}

// AgentName rend le nom d'usage d'un agent, d'après un identifiant (« claude-code »). Inconnu : tel quel.
func AgentName(id string) string {
	if n := agentNames[strings.ToLower(strings.TrimSpace(id))]; n != "" {
		return n
	}
	return id
}

// CallingAgent cherche un agent connu parmi les parents d'un processus. Vide s'il n'y en a pas.
func CallingAgent(pid int) string {
	procs, err := listProcs()
	if err != nil {
		return ""
	}
	byPID := make(map[int]procInfo, len(procs))
	for _, p := range procs {
		byPID[p.pid] = p
	}
	for range 12 {
		p, ok := byPID[pid]
		if !ok || pid <= 0 {
			return ""
		}
		if isClaudeDesktopProc(p.path) {
			return "Claude Desktop"
		}
		if isClaudeCodeProc(p.path) {
			return agentNames["claude"]
		}
		if n := agentNames[progName(p.path)]; n != "" {
			return n
		}
		pid = p.ppid
	}
	return ""
}
