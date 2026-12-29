// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

package core

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"situlab/internal/config"
	"situlab/internal/journal"
	"situlab/internal/nav"
)

// La fiche AGENTS.md à la source (1.26) a trois parties : la documentation de SituLab, le navigateur de ce
// poste, et « Notre collaboration ». SituLab tient les deux premières à jour. La troisième appartient à
// l'utilisateur et à ses agents : elle est reprise telle quelle.
const (
	docNavHead    = "## Navigateur de ce poste"
	docNotesHead  = "## Notre collaboration"
	docNotesIntro = "_Cette section est la nôtre : notes de travail entre moi et mon assistant"
	docStateName  = "agents_doc.json"
)

// docNotesNotes : la mention sous le titre de la section, pour la fiche à la source puis pour une copie déposée
// ailleurs. Les suivantes sont celles d'avant la 1.26 : elles sont remplacées, jamais ce qui les suit.
var docNotesNotes = []string{
	docNotesIntro + ", qui peut la compléter ici même. SituLab met à jour tout ce qui précède, et garde cette section telle quelle._",
	docNotesIntro + ", qui peut la compléter ici même. Ce fichier est une copie : SituLab ne la met pas à jour._",
	docNotesIntro + ". Mon IA peut la compléter ; je peux l'éditer dans SituLab (Agent IA)._",
	docNotesIntro + ". Mon IA peut la compléter ; je peux l'éditer dans SituLab (le menu Agent IA)._",
}

var docVersionRe = regexp.MustCompile(`Version : \*\*([^*]+)\*\*`)

// AgentsDocStatus décrit la fiche et sa dernière mise à jour.
type AgentsDocStatus struct {
	Exists  bool      `json:"exists"`
	Version string    `json:"version"`
	Updated time.Time `json:"updated,omitzero"`
	What    []string  `json:"what,omitempty"`
	Checked time.Time `json:"checked,omitzero"` // par ce processus
	Err     string    `json:"err,omitempty"`
}

type agentsDocState struct {
	Updated time.Time `json:"updated"`
	What    []string  `json:"what"`
	Sum     string    `json:"sum"` // empreinte des parties tenues par SituLab, telles qu'écrites
}

func agentsDocStatePath() string { return filepath.Join(config.Dir(), docStateName) }

func readAgentsDocState() (st agentsDocState) {
	if b, err := os.ReadFile(agentsDocStatePath()); err == nil {
		_ = json.Unmarshal(b, &st)
	}
	return st
}

// SyncAgentsDoc met la fiche à jour si elle a changé. Elle ne crée une fiche absente que si create le demande :
// sans dépôt voulu par l'utilisateur, ou après son effacement, il n'y a rien à tenir à jour. browser est nil si
// l'état du navigateur est inconnu : ce qu'en dit la fiche reste en place.
func (s *Service) SyncAgentsDoc(actor, doc string, browser *nav.Status, create bool) (changed bool, err error) {
	s.docMu.Lock()
	defer s.docMu.Unlock()
	old, err := os.ReadFile(config.AgentsDocPath())
	missing := errors.Is(err, fs.ErrNotExist)
	if missing && !create {
		return false, nil
	}
	var what []string
	if err == nil || missing {
		what, err = s.writeAgentsDoc(string(old), doc, browser, missing)
	}
	s.docChecked = time.Now()
	msg := ""
	if err != nil {
		msg = err.Error()
	}
	if s.jnl != nil && (len(what) > 0 || msg != "" && msg != s.docErr) { // une panne qui dure ne laisse qu'une ligne
		s.jnl.Log(journal.Entry{Time: time.Now(), Actor: actor, Op: "agents.doc", Target: "AGENTS.md", OK: err == nil, Err: msg, Detail: what, Keep: true})
	}
	s.docErr = msg
	return err == nil && len(what) > 0, err
}

// writeAgentsDoc écrit la fiche si son contenu change, et dit ce qui a changé.
func (s *Service) writeAgentsDoc(old, doc string, browser *nav.Status, missing bool) ([]string, error) {
	general, notes, whole := splitAgentsDoc(old)
	if !whole {
		notes = s.AgentNotes()
	}
	_, browserSec, _ := strings.Cut(general, "\n"+docNavHead)
	if browser != nil {
		browserSec = agentsDocBrowser(*browser)
	}
	head := agentsDocHead(doc, browserSec)
	text := joinAgentsDoc(head, docNotesNotes[0], notes)
	if text == old {
		return nil, nil
	}
	st := readAgentsDocState()
	what := agentsDocChanges(general, head, missing)
	// SituLab ne reconnaît pas ce qu'il va remplacer (texte modifié à la main, section de l'utilisateur
	// introuvable, fiche d'avant la 1.26) : rien ne se perd, l'ancien fichier est gardé à côté.
	if !whole || st.Sum != docSum(general) {
		name, err := keepAgentsDoc(old)
		if err != nil {
			return nil, err
		}
		if name != "" {
			what = append(what, "Ancien fichier gardé dans "+name)
		}
	}
	// Un agent a pu enregistrer une note entre-temps : on repart de ce qu'il vient d'écrire.
	if now, err := os.ReadFile(config.AgentsDocPath()); err == nil && string(now) != old {
		return s.writeAgentsDoc(string(now), doc, browser, false)
	}
	if missing {
		if err := os.MkdirAll(config.Dir(), 0o700); err != nil {
			return nil, err
		}
	}
	if err := replaceFile(config.AgentsDocPath(), []byte(text)); err != nil {
		return nil, err
	}
	if b, err := json.Marshal(agentsDocState{Updated: time.Now(), What: what, Sum: docSum(head)}); err == nil {
		_ = replaceFile(agentsDocStatePath(), b)
	}
	return what, nil
}

// keepAgentsDoc garde un exemplaire daté de la fiche, sans jamais en écraser un autre, et rend son nom.
func keepAgentsDoc(text string) (string, error) {
	if strings.TrimSpace(text) == "" {
		return "", nil
	}
	for at := time.Now(); ; at = at.Add(time.Millisecond) { // nom déjà pris : le suivant
		name := "AGENTS.precedent-" + at.Format("20060102-150405.000") + ".md"
		path := filepath.Join(config.Dir(), name)
		if _, err := os.Lstat(path); err != nil {
			return name, replaceFile(path, []byte(text))
		}
	}
}

// AgentsDocText compose une copie de la fiche à déposer dans un autre dossier. Elle ne nomme pas les navigateurs
// de ce poste : ce dossier peut être partagé.
func (s *Service) AgentsDocText(doc string) string {
	s.docMu.Lock()
	defer s.docMu.Unlock()
	b, _ := os.ReadFile(config.AgentsDocPath())
	_, notes, whole := splitAgentsDoc(string(b))
	if !whole {
		notes = s.AgentNotes()
	}
	return joinAgentsDoc(agentsDocHead(doc, ""), docNotesNotes[1], notes)
}

// AgentsDocStatus décrit la fiche. Sans trace de mise à jour, la date du fichier en tient lieu.
func (s *Service) AgentsDocStatus() AgentsDocStatus {
	s.docMu.Lock()
	defer s.docMu.Unlock()
	fi, err := os.Stat(config.AgentsDocPath())
	if err != nil || fi.IsDir() {
		return AgentsDocStatus{}
	}
	b, _ := os.ReadFile(config.AgentsDocPath())
	st := readAgentsDocState()
	if st.Updated.IsZero() {
		st.Updated = fi.ModTime()
	}
	return AgentsDocStatus{Exists: true, Version: docVersion(string(b)), Updated: st.Updated, What: st.What, Checked: s.docChecked, Err: s.docErr}
}

// DeleteAgentsDoc retire la fiche. Si l'utilisateur y a des notes, un exemplaire est gardé. Idempotent.
func (s *Service) DeleteAgentsDoc() error {
	s.docMu.Lock()
	defer s.docMu.Unlock()
	if b, err := os.ReadFile(config.AgentsDocPath()); err == nil {
		if _, notes, whole := splitAgentsDoc(string(b)); !whole || notes != "" {
			if _, err := keepAgentsDoc(string(b)); err != nil {
				return err
			}
		}
	}
	if err := os.Remove(config.AgentsDocPath()); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	_ = os.Remove(agentsDocStatePath())
	s.docErr = ""
	return nil
}

// splitAgentsDoc sépare ce que tient SituLab des notes de l'utilisateur. whole est faux si leur section manque.
func splitAgentsDoc(text string) (general, notes string, whole bool) {
	text = "\n" + strings.ReplaceAll(strings.TrimPrefix(text, "\xef\xbb\xbf"), "\r\n", "\n")
	general, rest, whole := strings.Cut(text, "\n"+docNotesHead)
	if !whole {
		return strings.TrimSpace(general), "", false
	}
	_, rest, _ = strings.Cut(rest, "\n") // fin de la ligne de titre
	rest = strings.TrimSpace(rest)
	for _, note := range docNotesNotes {
		if after, ok := strings.CutPrefix(rest, note); ok {
			rest = after
			break
		}
	}
	return strings.TrimSpace(general), strings.TrimSpace(rest), true
}

func agentsDocHead(doc, browserSec string) string {
	head := strings.TrimSpace(strings.ReplaceAll(doc, "\r\n", "\n"))
	if browserSec = strings.TrimSpace(browserSec); browserSec != "" {
		head += "\n\n" + docNavHead + "\n\n" + browserSec
	}
	return head
}

func joinAgentsDoc(head, note, notes string) string {
	return head + "\n\n" + docNotesHead + " (maintenue avec mon IA)\n\n" + note + "\n\n" + strings.TrimSpace(notes) + "\n"
}

// agentsDocBrowser dit à l'agent quel navigateur est appairé. L'état du moment n'y est pas : il change trop
// souvent, « nav status » le donne.
func agentsDocBrowser(st nav.Status) string {
	if len(st.Browsers) == 0 {
		return ""
	}
	if st.Policy == nav.PolicyNever {
		return "L'utilisateur a fermé le dialogue avec le navigateur : ne lui demande pas de page."
	}
	list := make([]string, 0, len(st.Browsers))
	for _, b := range st.Browsers {
		list = append(list, "« "+b.Name+" » ("+b.Browser.Browser+")")
	}
	slices.Sort(list)
	return "Appairé avec SituLab : " + strings.Join(list, ", ") + ".\n" +
		"Relié en ce moment ? `situlab nav status --output json` (`browsers[].connected`), ou l'outil MCP `nav_status`.\n" +
		"Mode d'emploi : « Dialogue avec le navigateur », plus haut."
}

// agentsDocChanges dit en clair ce qui distingue l'ancienne fiche de la nouvelle.
func agentsDocChanges(old, head string, missing bool) []string {
	if missing {
		return []string{"Fiche créée, version " + docVersion(head)}
	}
	var out []string
	oldDoc, oldNav, _ := strings.Cut(old, "\n"+docNavHead)
	newDoc, newNav, _ := strings.Cut(head, "\n"+docNavHead)
	if a, b := docVersion(oldDoc), docVersion(newDoc); a != b {
		if a == "" {
			a = "inconnue"
		}
		out = append(out, "Version "+a+" remplacée par "+b)
	} else if strings.TrimSpace(oldDoc) != strings.TrimSpace(newDoc) {
		out = append(out, "Documentation de SituLab")
	}
	if strings.TrimSpace(oldNav) != strings.TrimSpace(newNav) {
		out = append(out, "Navigateur de ce poste")
	}
	if len(out) == 0 {
		out = append(out, "Mise en forme")
	}
	return out
}

func docVersion(text string) string {
	if m := docVersionRe.FindStringSubmatch(text); m != nil {
		return m[1]
	}
	return ""
}

func docSum(text string) string {
	h := sha256.Sum256([]byte(strings.TrimSpace(text)))
	return hex.EncodeToString(h[:])
}

// replaceFile écrit à côté puis renomme : un agent ne lit jamais un fichier à moitié écrit. Son erreur ne cite
// pas le fichier provisoire, au nom changeant : la même panne garde le même texte.
func replaceFile(path string, data []byte) (err error) {
	defer func() {
		if pe, ok := errors.AsType[*fs.PathError](err); ok {
			err = pe.Err
		} else if le, ok := errors.AsType[*os.LinkError](err); ok {
			err = le.Err
		}
		if err != nil {
			err = fmt.Errorf("écriture de %s impossible : %w", filepath.Base(path), err)
		}
	}()
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	_, err = tmp.Write(data)
	if e := tmp.Close(); err == nil {
		err = e
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
	}
	return err
}
