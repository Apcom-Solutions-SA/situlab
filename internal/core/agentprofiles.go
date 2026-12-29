// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

package core

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

// Table des agents IA gérés par la purge : où ils écrivent, et ce qu'ils y produisent.
//
// La purge n'efface QUE ce qui figure ici comme produit par l'agent (sessions, historiques, caches,
// journaux). Tout le reste est gardé sans avoir à être connu : login, réglages, contenus écrits par
// l'utilisateur, outils tiers logés dans le même dossier, nouveautés d'une version future. Une entrée
// oubliée laisse un peu de volume ; la règle inverse ferait perdre des données.

// purgeZone : un dossier où un agent dépose ses données.
type purgeZone struct {
	label  string
	dir    string
	made   []string // entrées de premier niveau produites par l'agent (« préfixe* » admis, casse ignorée)
	all    bool     // zone entièrement produite par l'agent (espace temporaire, journaux)
	wipe   []string // sous-dossiers (« a/b ») produits par l'agent à l'intérieur d'une entrée gardée
	temp   bool     // zone sous le dossier temporaire du système (admise hors du profil)
	claude bool     // zone de Claude Code : sessions identifiables une à une
}

type agentProfile struct {
	key   string
	name  string
	note  string
	zones func() []purgeZone
}

func knownAgents() []agentProfile {
	return []agentProfile{
		{
			key: "claude-code", name: "Claude Code", zones: claudeCodeZones,
			note: "Effacés : sessions terminées, historique, mémoire automatique des projets, caches et espaces de travail temporaires. Gardés : le login, les réglages, vos commandes, agents et skills, les extensions, et tout ce que SituLab ne reconnaît pas.",
		},
		{
			key: "codex", name: "Codex", zones: func() []purgeZone {
				return []purgeZone{{
					label: ".codex", dir: agentHomeDir(".codex"),
					made: []string{
						"sessions", "archived_sessions", "session_index.jsonl", "history.jsonl", "log", "logs", "logs_*", "state_*",
						"cache", "tmp", ".tmp", "shell_snapshots", "models_cache.json", "version.json", "app-server-daemon", "sandbox.log",
					},
				}}
			},
			note: "Effacés : sessions, historique, journaux et caches. Gardés : le login, la configuration, vos consignes, règles et commandes, les automatisations, les arbres de travail git, et tout ce que SituLab ne reconnaît pas.",
		},
		{
			key: "gemini", name: "Gemini CLI", zones: func() []purgeZone {
				return []purgeZone{{
					label: ".gemini", dir: agentHomeDir(".gemini"),
					made: []string{"tmp", "history", "log", "logs", "cache", "telemetry.log"},
				}}
			},
			note: "Effacés : sessions, points de reprise, journaux et caches. Gardés : le login Google, les réglages, vos consignes, commandes et extensions, et tout ce que SituLab ne reconnaît pas.",
		},
		{
			key: "copilot-cli", name: "GitHub Copilot CLI", zones: func() []purgeZone {
				return []purgeZone{{
					label: "github-copilot", dir: agentConfigDir("github-copilot", "LOCALAPPDATA"),
					made: []string{"log", "logs", "cache", "tmp"},
				}}
			},
			note: "Effacés : caches et journaux. Gardés : le jeton GitHub, la configuration, vos consignes, et tout ce que SituLab ne reconnaît pas.",
		},
		{
			key: "claude-desktop", name: "Claude Desktop", zones: claudeDesktopZones,
			note: "Effacés : caches, journaux et rapports d'incident. Gardés : le login, les préférences, les extensions, la configuration MCP, les sessions locales, et tout ce que SituLab ne reconnaît pas.",
		},
	}
}

func claudeCodeZones() []purgeZone {
	zones := []purgeZone{{
		label: ".claude", dir: agentHomeDir(".claude"), claude: true,
		// Hors de cette liste, donc gardés : agent-memory (mémoire des sous-agents, que l'on versionne),
		// jobs et daemon (sessions de fond), channels (jetons des messageries), scheduled-tasks.
		made: []string{
			"projects", "sessions", "session-env", "file-history", "shell-snapshots", "cache", "backups",
			"paste-cache", "image-cache", "todos", "tasks", "plans", "debug", "statsig", "telemetry", "logs", "state",
			"uploads", "usage-data", "child-logs", "feedback", "feedback-bundles", "ide", "seed-admin", "dev-mods",
			"history.jsonl", "stats-cache.json", "daemon.log", ".last-cleanup",
		},
		wipe: []string{"skills/synced", "skills/.trash", "plugins/.trash"},
	}}
	for _, d := range claudeTempDirs() {
		zones = append(zones, purgeZone{label: "espaces de travail", dir: d, all: true, temp: true, claude: true})
	}
	if d := agentCacheDir("claude-cli-nodejs"); d != "" {
		zones = append(zones, purgeZone{label: "journaux MCP", dir: d, all: true, claude: true})
	}
	return zones
}

// claudeTempDirs : espaces de travail des sessions, sous le dossier temporaire du système. De loin le
// plus gros poste (plusieurs Go), et jamais nettoyé avant la 1.25.4.
func claudeTempDirs() []string {
	tmp := filepath.Clean(os.TempDir())
	if runtime.GOOS == "windows" {
		return []string{filepath.Join(tmp, "claude")}
	}
	name := fmt.Sprintf("claude-%d", os.Getuid())
	out := []string{filepath.Join(tmp, name)}
	if tmp != "/tmp" {
		out = append(out, filepath.Join("/tmp", name))
	}
	return out
}

func claudeDesktopZones() []purgeZone {
	zones := []purgeZone{{
		label: "Claude", dir: claudeDesktopDir(),
		// Les caches d'une application Electron. Le login (Local State, Local Storage, Network, Cookies…) et
		// les sessions locales (local-agent-mode-sessions, vm_bundles) n'y figurent pas : ils sont gardés.
		made: []string{
			"Cache", "Code Cache", "GPUCache", "DawnCache", "DawnGraphiteCache", "DawnWebGPUCache", "GrShaderCache",
			"GraphiteDawnCache", "ShaderCache", "VideoDecodeStats", "blob_storage", "Crashpad", "sentry", "logs", "tmp", "Temp",
		},
	}}
	switch runtime.GOOS {
	case "windows":
		if l := os.Getenv("LOCALAPPDATA"); l != "" {
			zones = append(zones, purgeZone{label: "journaux", dir: filepath.Join(l, "Claude"), made: []string{"logs"}})
		}
	case "darwin":
		if h, err := os.UserHomeDir(); err == nil && h != "" {
			zones = append(zones, purgeZone{label: "journaux", dir: filepath.Join(h, "Library", "Logs", "Claude"), all: true})
		}
	}
	return zones
}

// agentHomeDir renvoie <home>/<name> (absolu), ou "" si le home est indéterminable.
func agentHomeDir(name string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, name)
}

// agentCacheDir renvoie le dossier de cache utilisateur de l'agent, ou "".
func agentCacheDir(name string) string {
	base, err := os.UserCacheDir()
	if err != nil || base == "" {
		return ""
	}
	return filepath.Join(base, name)
}

// agentConfigDir résout un dossier de config applicatif selon l'OS : sur Windows, sous le dossier donné
// par la variable winEnv (ex. LOCALAPPDATA) ; ailleurs, sous ~/.config (ou XDG_CONFIG_HOME). "" si rien.
func agentConfigDir(name, winEnv string) string {
	if runtime.GOOS == "windows" {
		if base := os.Getenv(winEnv); base != "" {
			return filepath.Join(base, name)
		}
		return ""
	}
	if x := os.Getenv("XDG_CONFIG_HOME"); x != "" {
		return filepath.Join(x, name)
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, ".config", name)
}

// claudeDesktopDir : dossier de données de l'app Claude Desktop selon l'OS.
func claudeDesktopDir() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	switch runtime.GOOS {
	case "windows":
		if ad := os.Getenv("APPDATA"); ad != "" {
			return filepath.Join(ad, "Claude")
		}
		return filepath.Join(home, "AppData", "Roaming", "Claude")
	case "darwin":
		return filepath.Join(home, "Library", "Application Support", "Claude")
	default:
		return filepath.Join(home, ".config", "Claude")
	}
}
