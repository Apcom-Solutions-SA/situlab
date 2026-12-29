// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

package core

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Détection des sessions d'agent EN COURS : une purge ne doit jamais couper l'herbe sous une session.
//
// Claude Code tient un registre (~/.claude/sessions/<pid>.json) : on y lit l'identifiant de chaque
// session et on vérifie que son processus vit encore. Tout ce qui porte cet identifiant est gardé, y
// compris son espace de travail temporaire ; les fichiers communs touchés depuis son ouverture aussi.
// Les autres agents n'ont pas de registre connu : s'ils tournent, on garde ce qui est récent.

const (
	recentRunning = 24 * time.Hour   // agent ouvert sans registre : on garde les dernières 24 h
	recentUnknown = 15 * time.Minute // processus non reconnaissable (lancé par node), purge manuelle : garde courte
)

// procInfo : un processus utile à la détection.
type procInfo struct {
	pid, ppid int
	path      string // chemin complet, ligne de commande ou à défaut nom du programme
	start     uint64 // instant de création (unités de l'OS), 0 si inconnu
}

// listProcs est remplaçable par les tests.
var listProcs = systemProcs

// liveGuard : ce qu'il faut épargner pour un agent donné.
type liveGuard struct {
	sessions     int             // sessions ouvertes reconnues
	running      bool            // l'agent tourne
	ids          map[string]bool // identifiants des sessions ouvertes
	pids         map[int]bool    // pid inscrits au registre et vivants
	owners       map[string]bool // tout ce qui appartient à une session ouverte : identifiants, pid, espaces de travail
	scratchKnown bool            // chaque session ouverte a livré son espace de travail
	orphan       bool            // un Claude Code tourne sans qu'on sache quelle session est la sienne
	since        time.Time       // fichiers communs touchés depuis : gardés (zéro = pas de garde)
}

var sessionIDRe = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// sessionIDOf extrait l'identifiant de session d'un nom d'entrée (« <id> », « <id>.jsonl »…), ou "".
func sessionIDOf(name string) string {
	n := strings.ToLower(name)
	if i := strings.IndexByte(n, '.'); i > 0 {
		n = n[:i]
	}
	if sessionIDRe.MatchString(n) {
		return n
	}
	return ""
}

func normPath(p string) string {
	return strings.ToLower(filepath.ToSlash(filepath.Clean(p)))
}

// workspaceIn retrouve, dans les espaces temporaires que la purge parcourt, le dossier désigné par une
// session. La comparaison porte sur le dossier lui-même, pas sur son écriture : /tmp et /private/tmp sur
// macOS, noms courts ou jonctions de Windows donnent plusieurs chemins au même endroit.
func workspaceIn(root string) []string {
	want, err := os.Stat(root)
	if err != nil {
		return nil
	}
	var out []string
	for _, d := range claudeTempDirs() {
		p := filepath.Join(d, "s", filepath.Base(root))
		if st, err := os.Stat(p); err == nil && os.SameFile(want, st) {
			out = append(out, normPath(p))
		}
	}
	return out
}

// ownShared : propriétaire d'un contenu commun à toutes les sessions (mémoire de projet, skills
// synchronisés), qui ne s'efface que si aucune n'est ouverte.
const ownShared = "partagé"

func pidOwner(pid int) string { return "pid:" + strconv.Itoa(pid) }

// holds : ce fichier est-il à épargner ? owner = à qui il appartient (identifiant de session, espace de
// travail, pid ou ownShared) ; "" = fichier commun, jugé à sa date.
func (g liveGuard) holds(f purgeFile) bool {
	if f.owner == ownShared {
		return g.running
	}
	if g.owners[f.owner] {
		return true
	}
	// Une base ouverte tient en plusieurs fichiers (-wal, -shm) de dates différentes : on n'en sépare aucun.
	if g.running && strings.Contains(strings.ToLower(filepath.Base(f.path)), ".sqlite") {
		return true
	}
	workspace := strings.Contains(f.owner, "/")
	return (f.owner == "" || g.orphan || (workspace && !g.scratchKnown)) && !g.since.IsZero() && !f.mod.Before(g.since)
}

// claudeHomes : les dossiers de configuration de Claude Code de ce poste. Une session ouverte ailleurs que
// dans ~/.claude (CLAUDE_CONFIG_DIR) partage le même espace temporaire : son registre compte aussi.
func claudeHomes() []string {
	var out []string
	if d := agentHomeDir(""); d != "" {
		out, _ = filepath.Glob(filepath.Join(d, ".claude*"))
	}
	if d := os.Getenv("CLAUDE_CONFIG_DIR"); d != "" {
		out = append(out, d)
	}
	return out
}

// globAll cherche un motif dans plusieurs dossiers.
func globAll(dirs []string, pattern ...string) []string {
	var out []string
	for _, d := range dirs {
		m, _ := filepath.Glob(filepath.Join(append([]string{d}, pattern...)...))
		out = append(out, m...)
	}
	return out
}

func isClaudeDesktopProc(p string) bool {
	l := strings.ToLower(filepath.ToSlash(p))
	return strings.Contains(l, "/windowsapps/claude_") || strings.Contains(l, "/anthropicclaude/") ||
		strings.Contains(l, "/claude.app/") || strings.Contains(l, "claude-desktop")
}

// progName : nom du programme, sans dossier, arguments ni « .exe ».
func progName(p string) string {
	l := strings.ToLower(filepath.ToSlash(p))
	if i := strings.LastIndex(l, ".exe"); i >= 0 {
		l = l[:i]
	} else if i := strings.IndexByte(l, ' '); i > 0 {
		l = l[:i]
	}
	return l[strings.LastIndexByte(l, '/')+1:]
}

func isClaudeCodeProc(p string) bool {
	if isClaudeDesktopProc(p) {
		return false
	}
	return progName(p) == "claude" || strings.Contains(strings.ToLower(filepath.ToSlash(p)), "/claude-code/")
}

// guardFor construit la garde d'un agent à l'instant now. Une purge automatique (auto) peut tomber en plein
// travail, sans personne pour juger : un agent qu'on ne sait pas reconnaître est alors tenu pour ouvert.
func guardFor(key string, now time.Time, auto bool) liveGuard {
	procs, err := listProcs()
	if key == "claude-code" {
		return claudeGuard(claudeHomes(), procs, err, now)
	}
	g := liveGuard{scratchKnown: true}
	for _, p := range procs {
		switch key {
		case "codex":
			g.running = g.running || progName(p.path) == "codex"
		case "gemini":
			g.running = g.running || progName(p.path) == "gemini"
		case "copilot-cli":
			g.running = g.running || progName(p.path) == "copilot"
		case "claude-desktop":
			// Un « claude » dont le chemin est illisible peut être l'un ou l'autre : on garde.
			g.running = g.running || isClaudeDesktopProc(p.path) || strings.EqualFold(p.path, "claude.exe")
		}
	}
	unknown := key == "gemini" || key == "copilot-cli"
	switch {
	case g.running || err != nil || (auto && unknown):
		g.since = now.Add(-recentRunning)
	case unknown:
		g.since = now.Add(-recentUnknown)
	}
	return g
}

// claudeSession : l'inscription d'une session au registre de Claude Code.
type claudeSession struct {
	PID       int             `json:"pid"`
	SessionID string          `json:"sessionId"`
	StartedAt int64           `json:"startedAt"` // ms
	ProcStart json.RawMessage `json:"procStart"`
}

func claudeGuard(homes []string, procs []procInfo, procErr error, now time.Time) liveGuard {
	g := liveGuard{ids: map[string]bool{}, pids: map[int]bool{}, owners: map[string]bool{}, scratchKnown: true}
	byPID := make(map[int]procInfo, len(procs))
	for _, p := range procs {
		byPID[p.pid] = p
	}
	keepSince := func(t time.Time) {
		if g.since.IsZero() || t.Before(g.since) {
			g.since = t
		}
	}

	for _, f := range globAll(homes, "sessions", "*.json") {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		var c claudeSession
		if json.Unmarshal(b, &c) != nil || c.PID <= 0 || (procErr == nil && !sessionAlive(c, byPID)) {
			continue
		}
		g.pids[c.PID] = true
		if id := sessionIDOf(c.SessionID); id != "" {
			g.ids[id] = true
		}
		start := now.Add(-recentRunning)
		if c.StartedAt > 0 {
			start = time.UnixMilli(c.StartedAt).Add(-time.Minute)
		}
		keepSince(start)
	}

	// Un Claude Code tourne sans être inscrit (autre lanceur, version ancienne), ou la liste des processus
	// est illisible : tout transcript écrit depuis 24 h est tenu pour une session ouverte.
	orphan := procErr != nil
	for _, p := range procs {
		if isClaudeCodeProc(p.path) {
			g.running = true
			orphan = orphan || !registered(p, byPID, g.pids)
		}
	}
	if orphan {
		g.running = true
		cut := now.Add(-recentRunning)
		keepSince(cut)
		for _, t := range globAll(homes, "projects", "*", "*.jsonl") {
			if st, err := os.Stat(t); err == nil && st.ModTime().After(cut) {
				if id := sessionIDOf(filepath.Base(t)); id != "" {
					g.ids[id] = true
				}
			}
		}
	}
	g.sessions = len(g.ids)
	g.running = g.running || g.sessions > 0

	for id := range g.ids {
		found := false
		for _, t := range globAll(homes, "projects", "*", id+".jsonl") {
			for _, d := range scratchDirs(t) {
				// « …/claude/s/<numéro>/scratchpad » : c'est le dossier numéroté qui appartient à la session.
				// Toute autre forme n'est pas reconnue, et l'on retombe sur la garde par date.
				if m := scratchRootRe.FindString(filepath.ToSlash(d)); m != "" {
					for _, w := range workspaceIn(m) {
						g.owners[w] = true
						found = true
					}
				}
			}
		}
		g.scratchKnown = g.scratchKnown && found
	}
	for id := range g.ids {
		g.owners[id] = true
	}
	for pid := range g.pids {
		g.owners[pidOwner(pid)] = true
	}
	if orphan {
		g.orphan, g.scratchKnown = true, false
	}
	return g
}

// sessionAlive : le processus inscrit vit-il encore ? Le pid seul ne suffit pas (Windows les réattribue) :
// on compare aussi l'heure de création quand les deux sont connues.
func sessionAlive(c claudeSession, byPID map[int]procInfo) bool {
	p, ok := byPID[c.PID]
	if !ok {
		return false
	}
	want, err := strconv.ParseUint(strings.Trim(string(c.ProcStart), "\""), 10, 64)
	if err != nil || p.start == 0 || want == 0 {
		return true
	}
	diff := int64(p.start - want)
	const twoSeconds = 20_000_000 // en pas de 100 ns
	return diff > -twoSeconds && diff < twoSeconds
}

// registered : le processus, ou l'un de ses parents, est-il une session inscrite ?
func registered(p procInfo, byPID map[int]procInfo, pids map[int]bool) bool {
	for i := 0; i < 16; i++ {
		if pids[p.pid] {
			return true
		}
		up, ok := byPID[p.ppid]
		if !ok || up.pid == p.pid {
			return false
		}
		p = up
	}
	return false
}

var scratchRe = regexp.MustCompile(`"scratchpadDirectory":"((?:[^"\\]|\\.)+)"`)

// scratchRootRe : le dossier numéroté d'une session dans l'espace temporaire (séparateurs « / »).
var scratchRootRe = regexp.MustCompile(`(?i)^.*/claude[^/]*/s/[^/]+`)

// scratchDirs lit dans un transcript l'espace de travail attribué à la session.
func scratchDirs(transcript string) []string {
	f, err := os.Open(transcript)
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()
	seen := map[string]bool{}
	var out []string
	r := bufio.NewReaderSize(f, 1<<20)
	for {
		line, err := r.ReadBytes('\n')
		for _, m := range scratchRe.FindAllSubmatch(line, -1) {
			var dir string
			if json.Unmarshal([]byte("\""+string(m[1])+"\""), &dir) == nil && dir != "" && !seen[dir] {
				seen[dir] = true
				out = append(out, dir)
			}
		}
		if err != nil {
			if err != io.EOF {
				return nil
			}
			return out
		}
	}
}
