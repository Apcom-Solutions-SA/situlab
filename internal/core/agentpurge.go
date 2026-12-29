// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

package core

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"situlab/internal/config"
)

// Purge des données des AGENTS IA de ce poste (refondue en 1.25.4).
//
// Un agent n'efface rien de lui-même : sessions, caches, journaux et espaces de travail s'accumulent. La
// purge travaille FICHIER PAR FICHIER, si bien que le rapport dit exactement combien de fichiers et
// d'octets sont partis. Trois choses restent en place : le login, les réglages de l'utilisateur
// (agentprofiles.go) et les sessions en cours (agentlive.go). Geste local, ni PIN ni réseau ; la lecture
// seule le bloque comme toute suppression. Réservé à la fenêtre : ni le démon ni MCP ne l'exposent.

// Déclencheurs d'une purge, tels qu'ils figurent au rapport.
const (
	PurgeManual = "manual" // bouton de la fenêtre
	PurgeAuto   = "auto"   // échéance planifiée
	PurgeMissed = "missed" // échéance manquée, acceptée par l'utilisateur
)

// ErrPurgeBusy : une purge est déjà en cours.
var ErrPurgeBusy = errors.New("une purge est déjà en cours")

type purgeFile struct {
	path  string
	rel   string
	size  int64
	mod   time.Time
	owner string // voir liveGuard.holds
}

// purgePlan : ce qu'une purge effacerait pour un agent, et ce qu'elle laisse.
type purgePlan struct {
	files        []purgeFile
	dirs         []string // dossiers à retirer s'ils sont vides, enfants avant parents
	bytes        int64
	keptBytes    int64 // login et réglages
	sessionBytes int64 // sessions en cours
	sessionFiles int
	top          map[string]*AgentEntry
	dirsSeen     []string // zones présentes sur ce poste
	guard        liveGuard
}

// AgentEntry : une entrée de premier niveau, pour l'aperçu avant purge.
type AgentEntry struct {
	Zone         string `json:"zone"`
	Name         string `json:"name"`
	IsDir        bool   `json:"is_dir"`
	WipeBytes    int64  `json:"wipe_bytes"`
	WipeFiles    int    `json:"wipe_files"`
	KeptBytes    int64  `json:"kept_bytes"`
	SessionBytes int64  `json:"session_bytes"`
}

// AgentInfo : état d'un agent IA sur ce poste, pour l'interface.
type AgentInfo struct {
	Key           string   `json:"key"`
	Name          string   `json:"name"`
	Dir           string   `json:"dir"`  // dossier principal
	Dirs          []string `json:"dirs"` // tous les dossiers présents
	Present       bool     `json:"present"`
	PurgeBytes    int64    `json:"purge_bytes"`
	PurgeFiles    int      `json:"purge_files"`
	KeptBytes     int64    `json:"kept_bytes"`
	SessionBytes  int64    `json:"session_bytes"`
	Sessions      int      `json:"sessions"`
	Running       bool     `json:"running"`
	LastPurgeUnix int64    `json:"last_purge_unix,omitempty"`
	Note          string   `json:"note"`
}

// AgentPurgeProgress : avancement d'une purge, poussé vers l'interface ("agentpurge:progress").
// Phase ∈ "scan" | "run" | "done" (agent terminé). Les compteurs portent sur l'agent en cours.
type AgentPurgeProgress struct {
	Key        string `json:"key"`
	Name       string `json:"name"`
	Phase      string `json:"phase"`
	Trigger    string `json:"trigger"`
	Entry      string `json:"entry"`
	Files      int    `json:"files"`
	TotalFiles int    `json:"total_files"`
	Freed      int64  `json:"freed"`
	TotalBytes int64  `json:"total_bytes"`
}

// AgentPurgeResult : le bilan d'un agent.
type AgentPurgeResult struct {
	Key          string   `json:"key"`
	Name         string   `json:"name"`
	Files        int      `json:"files"` // fichiers réellement supprimés
	Freed        int64    `json:"freed"` // octets réellement libérés
	KeptBytes    int64    `json:"kept_bytes"`
	Sessions     int      `json:"sessions"`
	SessionFiles int      `json:"session_files"`
	SessionBytes int64    `json:"session_bytes"`
	LockedFiles  int      `json:"locked_files"`
	LockedBytes  int64    `json:"locked_bytes"`
	Locked       []string `json:"locked,omitempty"` // quelques exemples
}

// AgentPurgeReport : le rapport d'une purge, conservé jusqu'à la suivante.
type AgentPurgeReport struct {
	WhenUnix   int64              `json:"when_unix"`
	Trigger    string             `json:"trigger"`
	DurationMs int64              `json:"duration_ms"`
	Files      int                `json:"files"`
	Freed      int64              `json:"freed"`
	Status     string             `json:"status"`            // ok | partial | failed
	Stopped    bool               `json:"stopped,omitempty"` // interrompue par la fermeture de SituLab
	Agents     []AgentPurgeResult `json:"agents"`
}

// SetAgentPurgeProgress enregistre le relais d'avancement des purges (posé une fois au démarrage).
func (s *Service) SetAgentPurgeProgress(fn func(AgentPurgeProgress)) { s.agProg = fn }

func (s *Service) emitAgentPurge(ev AgentPurgeProgress) {
	if s.agProg != nil {
		s.agProg(ev)
	}
}

func findAgent(key string) (agentProfile, bool) {
	for _, p := range knownAgents() {
		if p.key == key {
			return p, true
		}
	}
	return agentProfile{}, false
}

// --- Dates de dernière purge (sidecar, hors config.json et hors signature de politique) --------------

func agentPurgesFile() string { return filepath.Join(config.Dir(), "agent_purges.json") }

func loadAgentPurges() map[string]int64 {
	m := map[string]int64{}
	if b, err := os.ReadFile(agentPurgesFile()); err == nil {
		_ = json.Unmarshal(b, &m)
	}
	return m
}

func saveAgentPurges(m map[string]int64) { writeSidecar(agentPurgesFile(), m) }

// writeSidecar écrit un petit état JSON de façon atomique (best-effort).
func writeSidecar(path string, v any) {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil || os.MkdirAll(config.Dir(), 0o700) != nil {
		return
	}
	tmp := path + ".tmp"
	if os.WriteFile(tmp, b, 0o600) == nil {
		_ = os.Rename(tmp, path)
	}
}

// --- Inventaire --------------------------------------------------------------------------------------

// zoneRoot valide une zone : dossier réel (pas un lien), sous le profil utilisateur sans être le profil,
// ou bien espace de travail posé directement dans le dossier temporaire. Sinon "" : on n'y touche pas.
func zoneRoot(z purgeZone) string {
	home, err := os.UserHomeDir()
	if z.dir == "" || err != nil || home == "" || !filepath.IsAbs(z.dir) {
		return ""
	}
	dir := filepath.Clean(z.dir)
	st, err := os.Lstat(dir)
	if err != nil || !st.IsDir() {
		return ""
	}
	rel, err := filepath.Rel(filepath.Clean(home), dir)
	under := err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
	if !under && (!z.temp || !strings.HasPrefix(strings.ToLower(filepath.Base(dir)), "claude")) {
		return ""
	}
	return dir
}

// produced : cette entrée de premier niveau est-elle produite par l'agent ? Dans le doute, non.
func (z purgeZone) produced(name string) bool {
	return z.all || slices.ContainsFunc(z.made, func(m string) bool {
		if p, ok := strings.CutSuffix(m, "*"); ok {
			return strings.HasPrefix(strings.ToLower(name), strings.ToLower(p))
		}
		return strings.EqualFold(m, name)
	})
}

func (p agentProfile) plan(now time.Time, auto bool) *purgePlan {
	pl := &purgePlan{top: map[string]*AgentEntry{}, guard: guardFor(p.key, now, auto)}
	for _, z := range p.zones() {
		if root := zoneRoot(z); root != "" {
			pl.dirsSeen = append(pl.dirsSeen, root)
			pl.scanRoot(z, root)
		}
	}
	return pl
}

func (pl *purgePlan) scanRoot(z purgeZone, root string) {
	ents, err := os.ReadDir(root)
	if err != nil {
		return
	}
	for _, e := range ents {
		name := e.Name()
		top := &AgentEntry{Zone: z.label, Name: name, IsDir: e.IsDir()}
		pl.top[root+"|"+name] = top
		full := filepath.Join(root, name)
		if z.produced(name) {
			pl.visit(z, top, full, name, e, "")
			continue
		}
		size, _ := treeSize(full, e)
		for _, w := range z.wipe {
			head, sub, _ := strings.Cut(w, "/")
			// Un dossier réel seulement : derrière un lien, ce serait la source de l'utilisateur.
			if !e.IsDir() || !strings.EqualFold(head, name) || pl.guard.running {
				continue
			}
			path := filepath.Join(full, sub)
			if st, err := os.Lstat(path); err == nil && st.IsDir() {
				before := pl.bytes
				pl.walk(z, top, path, name+"/"+sub, ownShared)
				pl.dirs = append(pl.dirs, path)
				size -= pl.bytes - before
			}
		}
		top.KeptBytes += size
		pl.keptBytes += size
	}
}

// visit classe une entrée. owner : la session terminée (ou le contenu partagé) à qui appartient ce qu'on
// visite ; "" tant qu'on est dans les fichiers communs.
func (pl *purgePlan) visit(z purgeZone, top *AgentEntry, full, rel string, e os.DirEntry, owner string) {
	if z.claude {
		hold, own := pl.claudeVerdict(z, full, rel, e)
		if hold {
			size, n := treeSize(full, e)
			pl.hold(top, size, n)
			return
		}
		if own != "" {
			owner = own
		}
	}
	info, err := e.Info()
	if err != nil {
		return
	}
	if e.IsDir() {
		pl.walk(z, top, full, rel, owner)
		// Un dossier commun vide peut servir à la session ouverte : on ne retire que ce qui est à nous.
		if owner != "" || !pl.guard.running || info.ModTime().Before(pl.guard.since) {
			pl.dirs = append(pl.dirs, full)
		}
		return
	}
	f := purgeFile{path: full, rel: z.label + "/" + rel, size: info.Size(), mod: info.ModTime(), owner: owner}
	if !info.Mode().IsRegular() {
		f.size = 0 // lien ou jonction : seul le lien part, jamais sa cible (os.Remove ne la suit pas)
	}
	if pl.guard.holds(f) {
		pl.hold(top, f.size, 1)
		return
	}
	pl.files = append(pl.files, f)
	pl.bytes += f.size
	top.WipeBytes += f.size
	top.WipeFiles++
}

func (pl *purgePlan) walk(z purgeZone, top *AgentEntry, dir, rel, owner string) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range ents {
		pl.visit(z, top, filepath.Join(dir, e.Name()), rel+"/"+e.Name(), e, owner)
	}
}

func (pl *purgePlan) hold(top *AgentEntry, size int64, files int) {
	top.SessionBytes += size
	pl.sessionBytes += size
	pl.sessionFiles += files
}

// claudeVerdict : hold = appartient à une session ouverte, on garde tout ; owner = à qui l'entrée
// appartient, si on le sait. Ni l'un ni l'autre : fichier commun, jugé à sa date.
func (pl *purgePlan) claudeVerdict(z purgeZone, full, rel string, e os.DirEntry) (hold bool, owner string) {
	g := pl.guard
	if id := sessionIDOf(e.Name()); id != "" {
		// Un Claude Code non identifié tourne : une session inconnue mais active peut être la sienne.
		return g.owners[id] || (g.orphan && !newestIn(full).Before(g.since)), id
	}
	parts := strings.Split(strings.ToLower(rel), "/")
	switch {
	case z.temp:
		if len(parts) == 2 && parts[0] == "s" && e.IsDir() {
			own := normPath(full)
			return g.owners[own] || (!g.scratchKnown && !newestIn(full).Before(g.since)), own
		}
	case len(parts) == 2 && parts[0] == "sessions":
		if pid := leadingInt(parts[1]); pid > 0 {
			return g.pids[pid], pidOwner(pid)
		}
	case len(parts) == 3 && parts[0] == "projects" && parts[2] == "memory":
		// Mémoire du projet, commune à tous les arbres de travail d'un dépôt : on ne sait pas quelle
		// session s'en sert, donc une seule session ouverte suffit à la garder.
		return g.running, ownShared
	}
	return false, ""
}

func leadingInt(s string) int {
	n := 0
	for _, c := range s {
		if c < '0' || c > '9' {
			break
		}
		n = n*10 + int(c-'0')
	}
	return n
}

// treeSize : poids et nombre de fichiers d'une entrée, sans suivre les liens.
func treeSize(path string, e os.DirEntry) (size int64, files int) {
	if !e.IsDir() {
		if info, err := e.Info(); err == nil && info.Mode().IsRegular() {
			return info.Size(), 1
		}
		return 0, 1
	}
	_ = filepath.WalkDir(path, func(_ string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		files++
		if info, e := d.Info(); e == nil && info.Mode().IsRegular() {
			size += info.Size()
		}
		return nil
	})
	return size, files
}

// newestIn : date de la dernière activité sous un dossier.
func newestIn(dir string) time.Time {
	var last time.Time
	_ = filepath.WalkDir(dir, func(_ string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if info, e := d.Info(); e == nil && info.ModTime().After(last) {
			last = info.ModTime()
		}
		return nil
	})
	return last
}

func (p agentProfile) info(purges map[string]int64, now time.Time) AgentInfo {
	pl := p.plan(now, false)
	out := AgentInfo{
		Key: p.key, Name: p.name, Note: p.note, Dirs: pl.dirsSeen, Present: len(pl.dirsSeen) > 0,
		PurgeBytes: pl.bytes, PurgeFiles: len(pl.files), KeptBytes: pl.keptBytes, SessionBytes: pl.sessionBytes,
		Sessions: pl.guard.sessions, Running: pl.guard.running, LastPurgeUnix: purges[p.key],
	}
	if zs := p.zones(); len(zs) > 0 {
		out.Dir = zs[0].dir
	}
	return out
}

// Agents liste les agents connus, avec ce qu'une purge libérerait et ce qu'elle garderait. Lecture seule.
func (s *Service) Agents() []AgentInfo {
	purges := loadAgentPurges()
	profs := knownAgents()
	out := make([]AgentInfo, 0, len(profs))
	for _, p := range profs {
		out = append(out, p.info(purges, time.Now()))
	}
	return out
}

// AgentPurgePreview détaille, entrée par entrée, ce qui partirait et ce qui resterait. Lecture seule.
func (s *Service) AgentPurgePreview(key string) ([]AgentEntry, error) {
	p, ok := findAgent(key)
	if !ok {
		return nil, errors.New("agent inconnu")
	}
	pl := p.plan(time.Now(), false)
	out := make([]AgentEntry, 0, len(pl.top))
	for _, e := range pl.top {
		out = append(out, *e)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].WipeBytes != out[j].WipeBytes {
			return out[i].WipeBytes > out[j].WipeBytes
		}
		if out[i].Zone != out[j].Zone {
			return out[i].Zone < out[j].Zone
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

// --- Exécution ---------------------------------------------------------------------------------------

// PurgeAgents purge les agents demandés, l'un après l'autre, et renvoie le rapport (conservé). Un fichier
// qu'un programme tient ouvert n'est pas un échec : il est compté à part. Irréversible.
func (s *Service) PurgeAgents(keys []string, trigger string) (AgentPurgeReport, error) {
	if err := s.assertWritable(); err != nil {
		return AgentPurgeReport{}, err
	}
	want := map[string]bool{}
	for _, k := range keys {
		if _, ok := findAgent(k); !ok {
			return AgentPurgeReport{}, errors.New("agent inconnu : " + k)
		}
		want[k] = true
	}
	if len(want) == 0 {
		return AgentPurgeReport{}, errors.New("aucun agent à purger")
	}
	if !s.agPurgeMu.TryLock() {
		return AgentPurgeReport{}, ErrPurgeBusy
	}
	defer s.agPurgeMu.Unlock()

	start := time.Now()
	rep := AgentPurgeReport{WhenUnix: start.Unix(), Trigger: trigger}
	purges := loadAgentPurges()
	for _, p := range knownAgents() {
		if !want[p.key] || s.agStop.Load() {
			continue
		}
		s.emitAgentPurge(AgentPurgeProgress{Key: p.key, Name: p.name, Phase: "scan", Trigger: trigger})
		pl := p.plan(time.Now(), trigger == PurgeAuto)
		if len(pl.dirsSeen) == 0 {
			continue
		}
		r := s.runPlan(p, pl, trigger)
		rep.Agents = append(rep.Agents, r)
		rep.Files += r.Files
		rep.Freed += r.Freed
		purges[p.key] = time.Now().Unix()
		saveAgentPurges(purges)
	}
	rep.Stopped = s.agStop.Load()
	rep.DurationMs = time.Since(start).Milliseconds()
	rep.Status = rep.outcome()
	s.storePurgeReport(rep)
	return rep, nil
}

// StopAgentPurge interrompt la purge en cours entre deux fichiers (SituLab se ferme). Sans retour.
func (s *Service) StopAgentPurge() { s.agStop.Store(true) }

// guardEvery : pendant une longue purge, on revérifie à ce rythme qui a ouvert ou repris une session.
const guardEvery = 3 * time.Second

func (s *Service) runPlan(p agentProfile, pl *purgePlan, trigger string) AgentPurgeResult {
	r := AgentPurgeResult{
		Key: p.key, Name: p.name, KeptBytes: pl.keptBytes, Sessions: pl.guard.sessions,
		SessionFiles: pl.sessionFiles, SessionBytes: pl.sessionBytes,
	}
	ev := AgentPurgeProgress{Key: p.key, Name: p.name, Phase: "run", Trigger: trigger, TotalFiles: len(pl.files), TotalBytes: pl.bytes}
	last := time.Time{}
	tick := func(entry string) {
		if time.Since(last) < 80*time.Millisecond {
			return
		}
		last = time.Now()
		ev.Entry, ev.Files, ev.Freed = entry, r.Files, r.Freed
		s.emitAgentPurge(ev)
	}
	var guard liveGuard
	var checked time.Time
	remove := func(f purgeFile) bool {
		if time.Since(checked) > guardEvery { // dès le premier fichier : l'inventaire a pu durer
			guard, checked = guardFor(p.key, time.Now(), trigger == PurgeAuto), time.Now()
		}
		// Session ouverte ou reprise depuis l'inventaire, ou fichier écrit entre-temps : on n'y touche plus.
		if st, err := os.Lstat(f.path); err == nil && (st.ModTime().After(f.mod) || guard.holds(f)) {
			r.SessionFiles++
			r.SessionBytes += st.Size()
			return true
		} else if os.IsNotExist(err) {
			return true // déjà parti sans nous : ni compté, ni signalé
		}
		if os.Remove(f.path) != nil {
			return false
		}
		r.Files++
		r.Freed += f.size
		return true
	}
	var again []purgeFile
	for _, f := range pl.files {
		if s.agStop.Load() {
			break
		}
		tick(f.rel)
		if !remove(f) {
			again = append(again, f)
		}
	}
	if len(again) > 0 {
		time.Sleep(300 * time.Millisecond) // un antivirus ou un indexeur relâche vite le fichier
		for _, f := range again {
			if !remove(f) {
				r.LockedFiles++
				r.LockedBytes += f.size
				if len(r.Locked) < 5 {
					r.Locked = append(r.Locked, f.rel)
				}
			}
		}
	}
	for _, d := range pl.dirs {
		_ = os.Remove(d) // n'aboutit que si le dossier est vide
	}
	ev.Phase, ev.Entry, ev.Files, ev.Freed = "done", "", r.Files, r.Freed
	s.emitAgentPurge(ev)
	return r
}
