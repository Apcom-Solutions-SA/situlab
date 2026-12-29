// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"situlab/internal/config"
	"situlab/internal/journal"
)

const (
	liveID = "11111111-2222-3333-4444-555555555555"
	deadID = "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
)

func mustWrite(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// age recule la date d'un fichier.
func age(t *testing.T, path string, d time.Duration) {
	t.Helper()
	when := time.Now().Add(-d)
	if err := os.Chtimes(path, when, when); err != nil {
		t.Fatal(err)
	}
}

func exists(path string) bool { _, err := os.Lstat(path); return err == nil }

// fakeHome isole TOUT ce que la purge peut atteindre dans un profil jetable, et remplace la liste des
// processus : aucun test ne touche aux vrais agents du poste.
func fakeHome(t *testing.T, procs ...procInfo) (s *Service, home, tmp string) {
	t.Helper()
	s = newInTemp(t)
	home = t.TempDir()
	tmp = filepath.Join(home, "AppData", "Local", "Temp")
	if err := os.MkdirAll(tmp, 0o700); err != nil {
		t.Fatal(err)
	}
	for k, v := range map[string]string{
		"USERPROFILE": home, "HOME": home, "APPDATA": filepath.Join(home, "AppData", "Roaming"),
		"LOCALAPPDATA": filepath.Join(home, "AppData", "Local"), "XDG_CONFIG_HOME": filepath.Join(home, ".config"),
		"XDG_CACHE_HOME": filepath.Join(home, ".cache"), "TMP": tmp, "TEMP": tmp, "TMPDIR": tmp, "CLAUDE_CONFIG_DIR": "",
	} {
		t.Setenv(k, v)
	}
	old := listProcs
	listProcs = func() ([]procInfo, error) { return procs, nil }
	t.Cleanup(func() { listProcs = old })
	return s, home, tmp
}

func claudeTmp(t *testing.T) string {
	t.Helper()
	return claudeTempDirs()[0]
}

func TestPurgeKeepsLoginAndSettings(t *testing.T) {
	s, home, _ := fakeHome(t)
	c := filepath.Join(home, ".claude")
	keep := []string{
		".credentials.json", "settings.local.json", "CLAUDE.md", "keybindings.json", "statusline.sh",
		"mon-outil/run.exe", "commands/a.md", "agents/b.md", "skills/perso/SKILL.md", "rules/r.md", "plugins/x/p.js",
		"output-styles/o.md", "daemon/control.key", "policy-limits.json",
		// Ni connus ni cités nulle part : gardés d'office, dossiers comme fichiers sans extension.
		"channels/telegram/.env", "scheduled-tasks/t/SKILL.md", "agent-memory/a/MEMORY.md", "jobs/j/state.json",
		"docs/notes", ".git/HEAD", "outil-inconnu/x.json", "config.json", "plugins/x/cache/y",
	}
	wipe := []string{
		"projects/P/" + deadID + ".jsonl", "projects/P/" + deadID + "/tool-results/x.txt", "projects/P/memory/MEMORY.md",
		"history.jsonl", "stats-cache.json", "shell-snapshots/s.sh", "cache/changelog.md", "sessions/999.json",
		"skills/synced/z/SKILL.md", "plugins/.trash/q", "backups/.claude.json.backup.1", "daemon.log",
	}
	for _, f := range append(append([]string{}, keep...), wipe...) {
		mustWrite(t, filepath.Join(c, f), "0123456789")
	}
	// Les réglages citent un outil perso (gardé) et le dossier des projets (règle de permission : pas gardé).
	mustWrite(t, filepath.Join(c, "settings.json"), `{"statusLine":{"command":"C:\\u\\.claude\\mon-outil\\run.exe"},"permissions":{"allow":["Read(~/.claude/projects/**)"]}}`)
	mustWrite(t, filepath.Join(home, ".claude.json"), "compte")
	scratch := filepath.Join(claudeTmp(t), "s", "123456789012", "scratchpad", "deep", "f.bin")
	mustWrite(t, scratch, "0123456789")

	rep, err := s.PurgeAgents([]string{"claude-code"}, PurgeManual)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range append(keep, "settings.json", filepath.Join("..", ".claude.json")) {
		if !exists(filepath.Join(c, f)) {
			t.Errorf("devait être gardé : %s", f)
		}
	}
	for _, f := range wipe {
		if exists(filepath.Join(c, f)) {
			t.Errorf("devait partir : %s", f)
		}
	}
	if exists(filepath.Join(claudeTmp(t), "s")) || exists(filepath.Join(c, "projects")) {
		t.Error("les dossiers vidés devaient disparaître")
	}
	if want := len(wipe) + 1; rep.Files != want || rep.Freed != int64(want*10) {
		t.Errorf("rapport : %d fichiers, %d octets ; attendu %d et %d", rep.Files, rep.Freed, want, want*10)
	}
	// Le volume affiché juste après est à zéro.
	for _, a := range s.Agents() {
		if a.Key == "claude-code" && (a.PurgeBytes != 0 || a.PurgeFiles != 0 || a.LastPurgeUnix == 0) {
			t.Errorf("après purge : %+v", a)
		}
	}
	if st := s.AgentPurgeStatus(); st.Report == nil || st.Report.Files != rep.Files {
		t.Error("le rapport devait être conservé")
	}
}

// liveClaude pose une session ouverte (pid 42) et une session terminée, avec leurs données respectives.
func liveClaude(t *testing.T, home string) (live, dead []string) {
	t.Helper()
	c, tmp := filepath.Join(home, ".claude"), claudeTmp(t)
	ls, ds := filepath.Join(tmp, "s", "111111111111"), filepath.Join(tmp, "s", "222222222222")
	// Forme réelle relevée sur un poste : la valeur désigne le sous-dossier « scratchpad ».
	esc := strings.ReplaceAll(filepath.Join(ls, "scratchpad"), "\\", "\\\\")
	started := time.Now().Add(-time.Hour)
	mustWrite(t, filepath.Join(c, "sessions", "42.json"), fmt.Sprintf(`{"pid":42,"sessionId":"%s","procStart":"5000000000","startedAt":%d}`, liveID, started.UnixMilli()))
	mustWrite(t, filepath.Join(c, "sessions", "42.abc.key"), "k")
	mustWrite(t, filepath.Join(c, "sessions", "43.json"), fmt.Sprintf(`{"pid":43,"sessionId":"%s","procStart":"1","startedAt":1}`, deadID))
	p := filepath.Join(c, "projects", "P")
	mustWrite(t, filepath.Join(p, liveID+".jsonl"), `{"scratchpadDirectory":"`+esc+`"}`+"\n")
	mustWrite(t, filepath.Join(p, deadID+".jsonl"), "x")
	live = []string{
		filepath.Join(c, "sessions", "42.json"), filepath.Join(c, "sessions", "42.abc.key"),
		filepath.Join(p, liveID+".jsonl"), filepath.Join(p, liveID, "tool-results", "vieux.txt"), filepath.Join(p, "memory", "MEMORY.md"),
		filepath.Join(c, "file-history", liveID, "f"), filepath.Join(c, "shell-snapshots", "neuf.sh"),
		filepath.Join(ls, "scratchpad", "vieux.bin"), filepath.Join(tmp, "hash", liveID, "tasks", "t"),
		filepath.Join(c, "history.jsonl"), filepath.Join(c, "skills", "synced", "z.md"),
	}
	dead = []string{
		filepath.Join(c, "sessions", "43.json"), filepath.Join(p, deadID+".jsonl"), filepath.Join(p, deadID, "subagents", "a.jsonl"),
		filepath.Join(c, "file-history", deadID, "f"), filepath.Join(c, "shell-snapshots", "vieux.sh"),
		filepath.Join(ds, "scratchpad", "neuf.bin"), filepath.Join(tmp, "hash", deadID, "tasks", "t"),
	}
	for _, f := range append(append([]string{}, live...), dead...) {
		if !exists(f) {
			mustWrite(t, f, "data")
		}
	}
	// Une session ouverte garde aussi ses vieux fichiers ; une session terminée perd aussi les récents.
	for _, f := range []string{live[3], live[4], live[7], dead[4]} {
		age(t, f, 72*time.Hour)
	}
	return live, dead
}

func TestPurgeSparesLiveSession(t *testing.T) {
	s, home, _ := fakeHome(t,
		procInfo{pid: 42, path: `C:\x\claude-code\bin\claude.exe`, start: 5000000000},
		procInfo{pid: 50, ppid: 42, path: `C:\x\claude-code\bin\claude.exe`},                      // sous-processus de la session
		procInfo{pid: 43, path: `C:\x\claude-code\bin\claude.exe`, start: 900000000000, ppid: 42}, // pid réattribué
	)
	live, dead := liveClaude(t, home)
	rep, err := s.PurgeAgents([]string{"claude-code"}, PurgeManual)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range live {
		if !exists(f) {
			t.Errorf("session ouverte entamée : %s", f)
		}
	}
	for _, f := range dead {
		if exists(f) {
			t.Errorf("session terminée encore là : %s", f)
		}
	}
	// skills/synced (le dernier) est compté avec les réglages, pas avec la session.
	if r := rep.Agents[0]; r.Sessions != 1 || r.SessionFiles != len(live)-1 || r.Files != len(dead) {
		t.Errorf("rapport : %+v (attendu %d gardés, %d partis)", r, len(live)-1, len(dead))
	}
}

// Transcript sans espace de travail reconnaissable : les espaces récents sont tous gardés.
func TestPurgeUnknownScratchFormat(t *testing.T) {
	s, home, _ := fakeHome(t, procInfo{pid: 42, path: "/opt/claude", start: 5000000000})
	liveClaude(t, home)
	mustWrite(t, filepath.Join(home, ".claude", "projects", "P", liveID+".jsonl"), `{"scratchpadDirectory":"/ailleurs/x"}`)
	recent := filepath.Join(claudeTmp(t), "s", "222222222222", "scratchpad", "neuf.bin")
	if _, err := s.PurgeAgents([]string{"claude-code"}, PurgeManual); err != nil {
		t.Fatal(err)
	}
	if !exists(recent) {
		t.Error("sans rattachement certain, un espace récent se garde")
	}
}

// Un Claude Code qui tourne sans être inscrit : ses transcripts récents valent sessions ouvertes.
func TestPurgeUnregisteredClaude(t *testing.T) {
	s, home, _ := fakeHome(t, procInfo{pid: 7, path: "/usr/bin/claude --resume"})
	p := filepath.Join(home, ".claude", "projects", "P")
	recent, old := filepath.Join(p, liveID+".jsonl"), filepath.Join(p, deadID+".jsonl")
	scratch := filepath.Join(claudeTmp(t), "s", "333333333333", "neuf.bin")
	oldScratch := filepath.Join(claudeTmp(t), "s", "444444444444", "vieux.bin")
	for _, f := range []string{recent, old, scratch, oldScratch} {
		mustWrite(t, f, "x")
	}
	age(t, old, 48*time.Hour)
	age(t, oldScratch, 48*time.Hour)
	age(t, filepath.Dir(oldScratch), 48*time.Hour)
	if _, err := s.PurgeAgents([]string{"claude-code"}, PurgeManual); err != nil {
		t.Fatal(err)
	}
	if !exists(recent) || !exists(scratch) {
		t.Error("le travail récent devait être gardé")
	}
	if exists(old) || exists(oldScratch) {
		t.Error("le travail ancien devait partir")
	}
}

// Liste des processus illisible : on se comporte comme si l'agent tournait.
func TestPurgeProcessListFailure(t *testing.T) {
	s, home, _ := fakeHome(t)
	listProcs = func() ([]procInfo, error) { return nil, errors.New("refusé") }
	f := filepath.Join(home, ".claude", "projects", "P", liveID+".jsonl")
	mustWrite(t, f, "x")
	if _, err := s.PurgeAgents([]string{"claude-code"}, PurgeManual); err != nil {
		t.Fatal(err)
	}
	if !exists(f) {
		t.Error("dans le doute, un transcript récent se garde")
	}
}

func TestPurgeOtherAgentsKeepLogin(t *testing.T) {
	s, home, _ := fakeHome(t)
	d := claudeDesktopDir()
	keep := []string{
		filepath.Join(d, "Local State"), filepath.Join(d, "Network", "Cookies"), filepath.Join(d, "Local Storage", "l"),
		filepath.Join(d, "config.json"), filepath.Join(d, "claude_desktop_config.json"),
		filepath.Join(home, ".codex", "auth.json"), filepath.Join(home, ".codex", "AGENTS.md"), filepath.Join(home, ".codex", "travail.config.toml"),
		filepath.Join(home, ".codex", "rules", "default.rules"), filepath.Join(home, ".codex", "worktrees", "a", "p", "code.go"),
		filepath.Join(home, ".codex", "automations", "a", "automation.toml"), filepath.Join(home, ".codex", "notify.py"),
		filepath.Join(d, "local-agent-mode-sessions", "s", "f"),
		filepath.Join(home, ".gemini", "oauth_creds.json"), filepath.Join(home, ".gemini", "GEMINI.md"), filepath.Join(home, ".gemini", "antigravity", "x"),
	}
	wipe := []string{
		filepath.Join(d, "Cache", "c"), filepath.Join(d, "logs", "main.log"),
		filepath.Join(home, ".codex", "sessions", "2026", "r.jsonl"), filepath.Join(home, ".codex", "history.jsonl"),
		filepath.Join(home, ".gemini", "tmp", "h", "shell_history"),
	}
	for _, f := range append(append([]string{}, keep...), wipe...) {
		mustWrite(t, f, "x")
	}
	age(t, wipe[4], time.Hour) // Gemini : garde courte de 15 min, faute de reconnaître son processus
	if _, err := s.PurgeAgents([]string{"codex", "gemini", "claude-desktop"}, PurgeManual); err != nil {
		t.Fatal(err)
	}
	for _, f := range keep {
		if !exists(f) {
			t.Errorf("devait être gardé : %s", f)
		}
	}
	for _, f := range wipe {
		if exists(f) {
			t.Errorf("devait partir : %s", f)
		}
	}
}

// Une jonction ou un lien posé dans un espace de travail part seul : sa cible est intacte.
func TestPurgeNeverFollowsLinks(t *testing.T) {
	s, home, _ := fakeHome(t)
	target := filepath.Join(home, "depot")
	mustWrite(t, filepath.Join(target, "precieux.txt"), "x")
	dir := filepath.Join(claudeTmp(t), "s", "123456789012")
	mustWrite(t, filepath.Join(dir, "f"), "x")
	link := filepath.Join(dir, "lien")
	if runtime.GOOS == "windows" {
		if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput(); err != nil {
			t.Skipf("jonction impossible : %v %s", err, out)
		}
	} else if err := os.Symlink(target, link); err != nil {
		t.Skip(err)
	}
	if _, err := s.PurgeAgents([]string{"claude-code"}, PurgeManual); err != nil {
		t.Fatal(err)
	}
	if !exists(filepath.Join(target, "precieux.txt")) {
		t.Fatal("la purge a suivi un lien hors de sa zone")
	}
	if exists(link) || exists(dir) {
		t.Error("le lien et son dossier devaient partir")
	}
}

// makeLink pose un lien de dossier (jonction sous Windows, sans privilège).
func makeLink(t *testing.T, link, target string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(link), 0o700); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" {
		if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput(); err != nil {
			t.Skipf("jonction impossible : %v %s", err, out)
		}
	} else if err := os.Symlink(target, link); err != nil {
		t.Skip(err)
	}
}

// « skills » est un lien vers le dépôt de l'utilisateur : on n'entre pas dedans, même pour skills/synced.
func TestPurgeLinkedSkills(t *testing.T) {
	s, home, _ := fakeHome(t)
	f := filepath.Join(home, "dotfiles", "synced", "z.md")
	mustWrite(t, f, "x")
	makeLink(t, filepath.Join(home, ".claude", "skills"), filepath.Join(home, "dotfiles"))
	if _, err := s.PurgeAgents([]string{"claude-code"}, PurgeManual); err != nil {
		t.Fatal(err)
	}
	if !exists(f) {
		t.Fatal("la purge est entrée dans un lien")
	}
}

// Session ouverte sous un autre dossier de configuration : l'espace temporaire est commun.
func TestPurgeOtherConfigDir(t *testing.T) {
	const other = "99999999-8888-7777-6666-555555555555"
	proc := procInfo{pid: 42, path: "/x/claude", start: 5000000000}
	reg := fmt.Sprintf(`{"pid":42,"sessionId":%q,"procStart":"5000000000","startedAt":1}`, other)
	for name, place := range map[string]func(t *testing.T, home string) string{
		"voisin":   func(_ *testing.T, home string) string { return filepath.Join(home, ".claude-pro") },
		"variable": func(t *testing.T, _ string) string { d := t.TempDir(); t.Setenv("CLAUDE_CONFIG_DIR", d); return d },
		"inconnu":  func(t *testing.T, _ string) string { return t.TempDir() },
	} {
		t.Run(name, func(t *testing.T) {
			s, home, _ := fakeHome(t, proc)
			mustWrite(t, filepath.Join(place(t, home), "sessions", "42.json"), reg)
			dir := filepath.Join(claudeTmp(t), "hash", other)
			old, recent := filepath.Join(dir, "tasks", "vieux"), filepath.Join(dir, "tasks", "neuf")
			dead := filepath.Join(claudeTmp(t), "hash", deadID, "vieux")
			for _, f := range []string{old, recent, dead} {
				mustWrite(t, f, "x")
			}
			age(t, old, 72*time.Hour)
			age(t, dead, 72*time.Hour)
			age(t, filepath.Dir(dead), 72*time.Hour)
			if _, err := s.PurgeAgents([]string{"claude-code"}, PurgeManual); err != nil {
				t.Fatal(err)
			}
			if !exists(old) || !exists(recent) {
				t.Error("la session ouverte ailleurs a été entamée")
			}
			if exists(dead) {
				t.Error("la session terminée devait partir")
			}
		})
	}
}

// Le dossier temporaire a deux écritures (lien, nom court) : la session ouverte est reconnue quand même.
func TestPurgeScratchThroughLink(t *testing.T) {
	s, home, tmp := fakeHome(t, procInfo{pid: 42, path: "/x/claude", start: 5000000000})
	live, dead := liveClaude(t, home)
	alias := filepath.Join(home, "alias")
	makeLink(t, alias, tmp)
	b, _ := json.Marshal(filepath.Join(alias, filepath.Base(claudeTmp(t)), "s", "111111111111", "scratchpad"))
	mustWrite(t, filepath.Join(home, ".claude", "projects", "P", liveID+".jsonl"), `{"scratchpadDirectory":`+string(b)+"}\n")
	if _, err := s.PurgeAgents([]string{"claude-code"}, PurgeManual); err != nil {
		t.Fatal(err)
	}
	if !exists(live[7]) || exists(dead[5]) {
		t.Error("espace de travail mal attribué")
	}
}

// Une session terminée est reprise entre l'inventaire et l'effacement : elle est épargnée.
func TestPurgeSessionResumedMeanwhile(t *testing.T) {
	s, home, _ := fakeHome(t)
	c := filepath.Join(home, ".claude")
	resumed, gone := filepath.Join(c, "projects", "P", liveID+".jsonl"), filepath.Join(c, "projects", "P", deadID+".jsonl")
	memory := filepath.Join(c, "projects", "P", "memory", "MEMORY.md")
	for _, f := range []string{resumed, gone, memory} {
		mustWrite(t, f, "x")
		age(t, f, 72*time.Hour)
	}
	calls := 0
	listProcs = func() ([]procInfo, error) {
		if calls++; calls == 1 {
			return nil, nil
		}
		mustWrite(t, filepath.Join(c, "sessions", "42.json"), fmt.Sprintf(`{"pid":42,"sessionId":%q,"procStart":"5","startedAt":%d}`, liveID, time.Now().UnixMilli()))
		return []procInfo{{pid: 42, path: "/x/claude", start: 5}}, nil
	}
	if _, err := s.PurgeAgents([]string{"claude-code"}, PurgeManual); err != nil {
		t.Fatal(err)
	}
	if !exists(resumed) || !exists(memory) || exists(gone) {
		t.Errorf("reprise %v, mémoire %v, terminée %v", exists(resumed), exists(memory), exists(gone))
	}
}

// SituLab se ferme pendant une purge : elle s'arrête, le dit au rapport et au journal, et reste due.
func TestPurgeStopped(t *testing.T) {
	s, file, _ := scheduleHome(t)
	setSchedule(t, s, "", PurgeDaily)
	night := time.Date(2027, 1, 5, 3, 0, 30, 0, time.Local)
	handledAt(s, night.AddDate(0, 0, -1))
	s.SetAgentPurgeProgress(func(ev AgentPurgeProgress) {
		if ev.Phase == "done" {
			s.StopAgentPurge() // juste après le premier agent
		}
	})
	if s.AgentPurgeTick(night) || exists(file["claude-code"]) || !exists(file["codex"]) {
		t.Fatal("la purge devait s'arrêter après Claude Code")
	}
	if r := s.AgentPurgeStatus().Report; r == nil || !r.Stopped || r.Status != purgePartial || len(r.Agents) != 1 {
		t.Errorf("rapport : %+v", r)
	}
	if e := purgeLog(t, s, false); len(e) != 1 || e[0].Status != journal.StatusPartial || !strings.Contains(strings.Join(e[0].Detail, "|"), "Interrompue") {
		t.Errorf("journal : %+v", e)
	}
	s.agStop.Store(false) // prochain lancement, encore dans la fenêtre de nuit
	s.SetAgentPurgeProgress(nil)
	if !s.AgentPurgeTick(night.Add(time.Minute)) || exists(file["codex"]) {
		t.Error("l'échéance interrompue devait être reprise")
	}
}

// L'horloge était en avance quand une échéance a été réglée : les purges ne s'arrêtent pas pour autant.
func TestPurgeClockMovedBack(t *testing.T) {
	s, file, _ := scheduleHome(t)
	setSchedule(t, s, "", PurgeDaily)
	now := time.Date(2027, 1, 5, 12, 0, 0, 0, time.Local)
	handledAt(s, now.AddDate(1, 0, 0))
	s.AgentPurgeTick(now)
	if !s.AgentPurgeTick(time.Date(2027, 1, 6, 3, 0, 30, 0, time.Local)) || exists(file["codex"]) {
		t.Error("la nuit suivante devait purger")
	}
}

func TestPurgeCountsLockedFiles(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("verrou de fichier propre à Windows")
	}
	s, home, _ := fakeHome(t)
	c := filepath.Join(home, ".claude", "cache")
	mustWrite(t, filepath.Join(c, "libre"), "12345")
	mustWrite(t, filepath.Join(c, "pris"), "123")
	unlock := lockForTest(t, filepath.Join(c, "pris"))
	defer unlock()
	rep, err := s.PurgeAgents([]string{"claude-code"}, PurgeManual)
	if err != nil {
		t.Fatal(err)
	}
	if r := rep.Agents[0]; r.Files != 1 || r.Freed != 5 || r.LockedFiles != 1 || r.LockedBytes != 3 || len(r.Locked) != 1 {
		t.Errorf("rapport : %+v", r)
	}
	// Une partie a résisté : « partiel ». Plus rien d'effaçable : « échec ».
	again, _ := s.PurgeAgents([]string{"claude-code"}, PurgeManual)
	if rep.Status != purgePartial || again.Status != purgeFailed {
		t.Errorf("états : %s puis %s", rep.Status, again.Status)
	}
	s.LogPurge("fenetre", PurgeManual, rep, nil)
	s.LogPurge("fenetre", PurgeManual, again, nil)
	if e := purgeLog(t, s, true); len(e) != 2 || e[0].OK || e[0].Err == "" || e[1].Status != journal.StatusPartial {
		t.Errorf("journal : %+v", e)
	}
}

// purgeLog renvoie les purges inscrites au journal, la plus récente d'abord.
func purgeLog(t *testing.T, s *Service, onlyErr bool) []journal.Entry {
	t.Helper()
	ents, err := s.JournalRead(100, onlyErr)
	if err != nil {
		t.Fatal(err)
	}
	return ents
}

// Le journal est au niveau par défaut (« échecs seulement ») : les purges réussies y figurent quand même.
func TestPurgeJournal(t *testing.T) {
	s, file, refill := scheduleHome(t)
	rep, err := s.PurgeAgents([]string{"codex"}, PurgeManual)
	s.LogPurge("fenetre", PurgeManual, rep, err)
	e := purgeLog(t, s, false)
	if len(e) != 1 || !e[0].OK || e[0].Status != "" || e[0].Target != "purge manuelle" || rep.Status != purgeOK {
		t.Fatalf("purge manuelle : %+v", e)
	}
	if d := strings.Join(e[0].Detail, "|"); !strings.Contains(d, "Total : 1 fichier supprimé") || !strings.Contains(d, "Codex : ") {
		t.Errorf("détail : %s", d)
	}
	// Automatique : tracée quand elle efface ; à vide, seulement hors du rythme de 30 minutes.
	refill()
	setSchedule(t, s, "", PurgeHalfHour)
	noon := time.Date(2027, 1, 5, 14, 0, 30, 0, time.Local)
	handledAt(s, noon.Add(-10*time.Minute))
	s.AgentPurgeTick(noon)
	s.AgentPurgeTick(noon.Add(30 * time.Minute))
	if e = purgeLog(t, s, false); len(e) != 2 || e[0].Actor != "auto" || e[0].Target != "purge automatique" || len(e[0].Detail) != 4 {
		t.Fatalf("purge automatique : %+v", e)
	}
	setSchedule(t, s, "", PurgeDaily)
	night := time.Date(2027, 1, 6, 3, 0, 30, 0, time.Local)
	handledAt(s, night.Add(-time.Hour))
	s.AgentPurgeTick(night)
	if e = purgeLog(t, s, false); len(e) != 3 || !strings.Contains(e[0].Detail[0], "aucun fichier") {
		t.Fatalf("nuit sans rien à effacer : %+v", e)
	}
	// Nuit manquée, puis purge impossible : visibles aussi avec le filtre « échecs ».
	s.AgentPurgeTick(night.AddDate(0, 0, 1).Add(6 * time.Hour))
	s.LogPurge("fenetre", PurgeManual, AgentPurgeReport{}, ErrPurgeBusy)
	if e = purgeLog(t, s, true); len(e) != 2 || e[0].OK || e[0].Err == "" || e[1].Status != journal.StatusMissed || len(e[1].Detail) != 3 {
		t.Fatalf("échec et nuit manquée : %+v", e)
	}
	if err := s.SetJournalLevel("off"); err != nil {
		t.Fatal(err)
	}
	s.LogPurge("fenetre", PurgeManual, rep, nil)
	if len(purgeLog(t, s, false)) != 5 || exists(file["codex"]) {
		t.Error("journal désactivé : rien ne doit s'ajouter")
	}
}

func TestPurgeGuards(t *testing.T) {
	s, home, _ := fakeHome(t)
	if _, err := s.PurgeAgents([]string{"agent-fantome"}, PurgeManual); err == nil {
		t.Error("un agent inconnu devrait être refusé")
	}
	if _, err := s.PurgeAgents(nil, PurgeManual); err == nil {
		t.Error("une purge sans agent devrait être refusée")
	}
	for _, d := range []string{"", home, filepath.Dir(home), "relatif"} {
		if zoneRoot(purgeZone{dir: d, temp: true}) != "" {
			t.Errorf("zone dangereuse admise : %q", d)
		}
	}
	f := filepath.Join(home, ".claude", "history.jsonl")
	mustWrite(t, f, "x")
	if err := s.SetReadOnly(true); err != nil {
		t.Fatal(err)
	}
	if _, err := s.PurgeAgents([]string{"claude-code"}, PurgeManual); !errors.Is(err, ErrReadOnly) || !exists(f) {
		t.Errorf("la lecture seule doit bloquer la purge (%v)", err)
	}
}

func TestPurgeSlots(t *testing.T) {
	at := func(v string) time.Time {
		x, err := time.ParseInLocation("2006-01-02 15:04", v, time.Local)
		if err != nil {
			t.Fatal(err)
		}
		return x
	}
	for _, c := range []struct{ freq, now, last, next string }{
		{PurgeHalfHour, "2026-12-29 14:29", "2026-12-29 14:00", "2026-12-29 14:30"},
		{PurgeHalfHour, "2026-12-31 23:30", "2026-12-31 23:30", "2027-01-01 00:00"},
		{PurgeDaily, "2026-12-29 02:59", "2026-12-28 03:00", "2026-12-29 03:00"},
		{PurgeDaily, "2027-01-01 03:00", "2027-01-01 03:00", "2027-01-02 03:00"},
		{PurgeWeekly, "2026-12-29 10:00", "2026-12-27 03:00", "2027-01-03 03:00"},
		{PurgeWeekly, "2027-01-03 02:00", "2026-12-27 03:00", "2027-01-03 03:00"},
		{PurgeWeekly, "2027-01-03 03:01", "2027-01-03 03:00", "2027-01-10 03:00"},
		{PurgeMonthly, "2027-01-01 02:00", "2026-12-01 03:00", "2027-01-01 03:00"},
		{PurgeMonthly, "2026-12-29 10:00", "2026-12-01 03:00", "2027-01-01 03:00"},
	} {
		if got := lastPurgeSlot(c.freq, at(c.now)); !got.Equal(at(c.last)) {
			t.Errorf("%s à %s : dernière = %s, attendu %s", c.freq, c.now, got, c.last)
		}
		if got := nextPurgeSlot(c.freq, at(c.now)); !got.Equal(at(c.next)) {
			t.Errorf("%s à %s : prochaine = %s, attendu %s", c.freq, c.now, got, c.next)
		}
	}
}

// planOf renvoie le plan affiché pour un agent (nil s'il n'est pas sur ce poste).
func planOf(s *Service, key string) *AgentPurgePlan {
	for _, a := range s.AgentPurgeStatus().Agents {
		if a.Key == key {
			return &a
		}
	}
	return nil
}

// scheduleHome : Claude Code, Codex et Claude Desktop présents, chacun avec un fichier à purger.
func scheduleHome(t *testing.T) (s *Service, file map[string]string, refill func()) {
	t.Helper()
	s, home, _ := fakeHome(t)
	file = map[string]string{
		"claude-code":    filepath.Join(home, ".claude", "history.jsonl"),
		"codex":          filepath.Join(home, ".codex", "history.jsonl"),
		"claude-desktop": filepath.Join(claudeDesktopDir(), "logs", "main.log"),
	}
	refill = func() {
		for _, f := range file {
			mustWrite(t, f, "x")
		}
	}
	refill()
	return s, file, refill
}

func setSchedule(t *testing.T, s *Service, key, freq string) {
	t.Helper()
	if err := s.SetAgentPurgeSchedule(key, freq); err != nil {
		t.Fatal(err)
	}
}

// handledAt recule les échéances réglées de tous les agents, comme si le réglage datait d'alors.
func handledAt(s *Service, at time.Time) {
	s.updatePurgeState(func(st *agentPurgeState) {
		for _, p := range knownAgents() {
			st.Handled[p.key] = at.Unix()
		}
	})
}

func TestPurgeScheduleSettings(t *testing.T) {
	s, file, _ := scheduleHome(t)
	// Reprise de l'ancien réglage « à la fermeture » : rien ne s'active, l'agent non coché reste à l'écart.
	cfg, _ := config.Load()
	cfg.ClosePurgeAgents = []string{"codex", "claude-code"}
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	s.AgentPurgeTick(time.Date(2027, 1, 5, 3, 0, 30, 0, time.Local))
	if st := s.AgentPurgeStatus(); st.Freq != PurgeNever || len(st.Agents) != 3 || !exists(file["codex"]) {
		t.Fatalf("reprise : %+v", st)
	}
	setSchedule(t, s, "", PurgeWeekly)
	if a := planOf(s, "claude-code"); a.Freq != PurgeWeekly || a.Override != "" || a.NextUnix == 0 {
		t.Errorf("un agent suit le rythme global : %+v", a)
	}
	if a := planOf(s, "claude-desktop"); a.Freq != PurgeNever || a.NextUnix != 0 {
		t.Errorf("l'agent jamais coché devait rester sur « jamais » : %+v", a)
	}
	// Un agent s'écarte du global, le global change, puis l'agent y revient.
	setSchedule(t, s, "codex", PurgeMonthly)
	setSchedule(t, s, "", PurgeDaily)
	if a := planOf(s, "codex"); a.Freq != PurgeMonthly || planOf(s, "claude-code").Freq != PurgeDaily {
		t.Errorf("l'écart devait tenir : %+v", a)
	}
	setSchedule(t, s, "codex", "")
	if a := planOf(s, "codex"); a.Freq != PurgeDaily || a.Override != "" {
		t.Errorf("retour au global : %+v", a)
	}
	if planOf(s, "gemini") != nil {
		t.Error("un agent absent du poste n'a pas à être planifié")
	}
	for _, c := range [][2]string{{"", "horaire"}, {"", ""}, {"codex", "horaire"}, {"fantome", PurgeDaily}} {
		if s.SetAgentPurgeSchedule(c[0], c[1]) == nil {
			t.Errorf("réglage invalide admis : %q", c)
		}
	}
}

func TestPurgeSchedulePerAgent(t *testing.T) {
	s, file, refill := scheduleHome(t)
	setSchedule(t, s, "", PurgeDaily)
	setSchedule(t, s, "codex", PurgeMonthly)
	setSchedule(t, s, "claude-desktop", PurgeNever)
	night := time.Date(2027, 1, 5, 3, 0, 30, 0, time.Local) // un mardi
	handledAt(s, night.AddDate(0, 0, -1))

	// Nuit ordinaire : seul l'agent quotidien est purgé, une seule fois.
	if !s.AgentPurgeTick(night) || exists(file["claude-code"]) || !exists(file["codex"]) || !exists(file["claude-desktop"]) {
		t.Fatal("seul Claude Code devait être purgé")
	}
	if r := s.AgentPurgeStatus().Report; r == nil || r.Trigger != PurgeAuto || len(r.Agents) != 1 {
		t.Errorf("rapport : %+v", r)
	}
	refill()
	if s.AgentPurgeTick(night.Add(time.Minute)) || !exists(file["claude-code"]) {
		t.Error("une seule purge par échéance")
	}
	// Le 1er du mois : les deux échéances tombent la même nuit, un seul rapport.
	first := time.Date(2027, 2, 1, 3, 0, 30, 0, time.Local)
	handledAt(s, first.AddDate(0, 0, -1))
	if !s.AgentPurgeTick(first) || exists(file["claude-code"]) || exists(file["codex"]) || !exists(file["claude-desktop"]) {
		t.Fatal("Claude Code et Codex devaient être purgés")
	}
	if r := s.AgentPurgeStatus().Report; len(r.Agents) != 2 || r.Files != 2 {
		t.Errorf("rapport commun : %+v", r)
	}
}

// Toutes les 30 minutes : en plein jour, une fois par créneau, sans alerte au réveil du poste, et sans
// toucher ni aux sessions ouvertes ni au rapport quand il n'y a rien à effacer.
func TestPurgeScheduleHalfHour(t *testing.T) {
	s, file, refill := scheduleHome(t)
	home := filepath.Dir(filepath.Dir(file["codex"]))
	pid, start := 4242, uint64(134000000000000000)
	listProcs = func() ([]procInfo, error) {
		return []procInfo{{pid: pid, ppid: 1, path: "C:/x/claude.exe", start: start}}, nil
	}
	c := filepath.Join(home, ".claude")
	mustWrite(t, filepath.Join(c, "sessions", "4242.json"), fmt.Sprintf(`{"pid":%d,"sessionId":%q,"procStart":"%d","startedAt":%d}`, pid, liveID, start, time.Now().UnixMilli()))
	live, dead := filepath.Join(c, "projects", "P", liveID+".jsonl"), filepath.Join(c, "projects", "P", deadID+".jsonl")
	gemini := filepath.Join(home, ".gemini", "tmp", "h", "shell_history")
	mustWrite(t, live, "x")
	mustWrite(t, dead, "x")
	mustWrite(t, gemini, "x")
	age(t, dead, time.Hour)
	age(t, gemini, time.Hour) // session Gemini peut-être ouverte : invisible, donc gardée
	setSchedule(t, s, "", PurgeHalfHour)
	setSchedule(t, s, "claude-desktop", PurgeNever)

	noon := time.Date(2027, 1, 5, 14, 0, 30, 0, time.Local)
	handledAt(s, noon.Add(-10*time.Minute))
	if !s.AgentPurgeTick(noon) || exists(file["codex"]) || exists(dead) || !exists(file["claude-desktop"]) {
		t.Fatal("le créneau de 14 h devait purger Codex et la session terminée")
	}
	if !exists(live) || !exists(gemini) {
		t.Fatal("une session peut-être ouverte a été effacée")
	}
	refill()
	if s.AgentPurgeTick(noon.Add(29*time.Minute)) || !exists(file["codex"]) {
		t.Error("une seule purge par créneau")
	}
	if !s.AgentPurgeTick(noon.Add(30*time.Minute)) || exists(file["codex"]) {
		t.Error("le créneau de 14 h 30 devait purger")
	}
	// Passage à vide : le rapport utile reste.
	rep := s.AgentPurgeStatus().Report
	if !s.AgentPurgeTick(noon.Add(60*time.Minute)) || s.AgentPurgeStatus().Report.Files != rep.Files || rep.Files == 0 {
		t.Error("un passage sans rien à effacer ne doit pas remplacer le rapport")
	}
	// Poste en veille plusieurs jours : aucune alerte, le passage suivant fait le travail.
	refill()
	if !s.AgentPurgeTick(noon.AddDate(0, 0, 3)) || len(s.missedAgents()) != 0 || exists(file["codex"]) {
		t.Error("au réveil : purge directe, sans alerte")
	}
}

func TestPurgeScheduleMissed(t *testing.T) {
	s, file, refill := scheduleHome(t)
	setSchedule(t, s, "", PurgeDaily)
	setSchedule(t, s, "codex", PurgeWeekly)
	setSchedule(t, s, "claude-desktop", PurgeNever)
	// Poste éteint du jeudi 7 au lundi 11 janvier : une échéance manquée par agent, rien d'effacé de jour.
	handledAt(s, time.Date(2027, 1, 7, 12, 0, 0, 0, time.Local))
	morning := time.Date(2027, 1, 11, 9, 0, 0, 0, time.Local)
	if !s.AgentPurgeTick(morning) || !exists(file["claude-code"]) || !exists(file["codex"]) {
		t.Fatal("au réveil : signaler, ne pas effacer")
	}
	at := func(d int) int64 { return time.Date(2027, 1, d, 3, 0, 0, 0, time.Local).Unix() }
	if a, b := planOf(s, "claude-code"), planOf(s, "codex"); a.MissedUnix != at(11) || b.MissedUnix != at(10) {
		t.Errorf("échéances manquées : %+v %+v", a, b)
	}
	if s.AgentPurgeTick(morning.Add(time.Minute)) {
		t.Error("l'alerte ne doit pas être relancée chaque minute")
	}
	// Purger un agent à la main règle SON échéance, pas celle des autres.
	if _, err := s.PurgeAgents([]string{"codex"}, PurgeManual); err != nil {
		t.Fatal(err)
	}
	if planOf(s, "codex").MissedUnix != 0 || planOf(s, "claude-code").MissedUnix == 0 {
		t.Error("seule l'échéance de Codex devait être réglée")
	}
	// Non : plus d'alerte jusqu'à la prochaine échéance.
	s.DismissMissedPurge()
	if s.AgentPurgeTick(morning.Add(2*time.Minute)) || len(s.missedAgents()) != 0 || !exists(file["claude-code"]) {
		t.Error("après un refus, on attend la prochaine échéance")
	}
	// Oui : seuls les agents en retard sont purgés.
	refill()
	s.AgentPurgeTick(morning.AddDate(0, 0, 1))
	rep, err := s.RunMissedPurge()
	if err != nil || rep.Trigger != PurgeMissed || rep.Files != 1 || exists(file["claude-code"]) || !exists(file["codex"]) || len(s.missedAgents()) != 0 {
		t.Errorf("purge acceptée : %+v (%v)", rep, err)
	}
	// Repasser sur « jamais » éteint l'alerte.
	s.AgentPurgeTick(morning.AddDate(0, 0, 2))
	setSchedule(t, s, "", PurgeNever)
	if len(s.missedAgents()) != 0 {
		t.Error("plus de rythme, plus d'alerte")
	}
}
