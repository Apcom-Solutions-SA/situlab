// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

package nav

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"

	"situlab/internal/journal"
)

// Côté agents : ce que la CLI et le MCP demandent. Ce sont des lectures : ni PIN, ni déverrouillage.

// Caller identifie le demandeur. Son nom vient de SituLab, pas de l'agent.
type Caller struct {
	Actor   string // surface : cli ou mcp
	Agent   string
	Project string
	Reason  string
}

// PageQuery est une demande de page.
type PageQuery struct {
	URL     string `json:"url,omitempty"`
	Tab     *int64 `json:"tab,omitempty"`
	Content string `json:"content,omitempty"` // vue | diagnostic
	Image   string `json:"image,omitempty"`   // auto | oui | non
	Full    bool   `json:"full,omitempty"`
	Profile string `json:"profile,omitempty"`
	Inline  bool   `json:"inline,omitempty"` // image dans la réponse plutôt que dans un fichier
}

// BrowserView est un navigateur appairé et son état.
type BrowserView struct {
	Browser
	Connected bool `json:"connected"`
}

// Status est l'état du dialogue.
type Status struct {
	Policy   string        `json:"policy"`
	Session  string        `json:"session"`
	Open     bool          `json:"open"`
	Browsers []BrowserView `json:"browsers"`
	Waiting  bool          `json:"waiting"` // une extension est là, sans être appairée
	Shares   int           `json:"shares"`
	Notice   string        `json:"notice,omitempty"` // la déclaration à Chromium a échoué
}

// Status décrit la règle, la session et les navigateurs.
func (h *Hub) Status() Status {
	st := h.state()
	out := Status{Policy: st.Policy, Session: st.Session, Open: h.gate() == nil, Browsers: []BrowserView{}, Shares: h.shelf.count()}
	h.mu.Lock()
	if h.declErr != nil {
		out.Notice = "SituLab n'a pas pu se déclarer au navigateur : " + h.declErr.Error()
	}
	h.mu.Unlock()
	out.Waiting = h.waiting()
	live := h.connected()
	for _, b := range h.data().browsers() {
		out.Browsers = append(out.Browsers, BrowserView{Browser: b, Connected: live[b.ID] != nil})
	}
	sort.Slice(out.Browsers, func(i, j int) bool {
		a, b := out.Browsers[i], out.Browsers[j]
		if a.Connected != b.Connected {
			return a.Connected
		}
		return a.LastLink.After(b.LastLink)
	})
	return out
}

// waiting dit si une extension reliée attend son appairage.
func (h *Hub) waiting() bool {
	h.mu.Lock()
	links := h.linkList()
	h.mu.Unlock()
	for _, l := range links {
		if x := l.greeting(); x != nil && !l.isProven() && !h.knows(x) {
			return true
		}
	}
	return false
}

func (h *Hub) connected() map[string]*link {
	h.mu.Lock()
	links := h.linkList()
	h.mu.Unlock()
	out := map[string]*link{}
	for _, l := range links {
		if l.isProven() {
			out[l.profile()] = l
		}
	}
	return out
}

// choose désigne le navigateur : celui demandé, le seul relié, ou le dernier utilisé.
func (h *Hub) choose(profile string) (*link, error) {
	if err := h.gate(); err != nil {
		return nil, err
	}
	known, live := h.data().browsers(), h.connected()
	if len(known) == 0 {
		return nil, fail(CodeNotPaired, "Aucun navigateur appairé : l'utilisateur doit charger l'extension SituLab et l'appairer.")
	}
	if profile = strings.TrimSpace(profile); profile != "" {
		var found []Browser
		for _, b := range known {
			if b.ID == profile || strings.EqualFold(b.Name, profile) {
				found = append(found, b)
			}
		}
		if len(found) != 1 {
			return nil, fail(CodeBadParams, "Profil inconnu ou ambigu : « "+clean(profile, 80)+" ». Choix : "+names(known)+".")
		}
		if l := live[found[0].ID]; l != nil {
			return l, nil
		}
		return nil, fail(CodeUnreachable, "« "+found[0].Name+" » n'est pas relié : le navigateur est fermé, ou l'extension arrêtée.")
	}
	var linked []Browser
	var last Browser
	for _, b := range known {
		if live[b.ID] == nil {
			continue
		}
		linked = append(linked, b)
		if b.LastUsed.After(last.LastUsed) {
			last = b
		}
	}
	switch {
	case len(linked) == 0:
		return nil, fail(CodeUnreachable, "Aucun navigateur relié : le navigateur est fermé, ou l'extension arrêtée.")
	case len(linked) == 1:
		return live[linked[0].ID], nil
	case last.ID != "":
		return live[last.ID], nil
	}
	return nil, fail(CodeBadParams, "Plusieurs navigateurs sont reliés, précisez le profil. Choix : "+names(linked)+".")
}

func names(list []Browser) string {
	out := make([]string, 0, len(list))
	for _, b := range list {
		out = append(out, b.Name+" ("+b.ID+")")
	}
	return strings.Join(out, ", ")
}

// Tab est un onglet déjà autorisé par l'utilisateur.
type Tab struct {
	Tab     int64  `json:"onglet"`
	URL     string `json:"adresse"`
	Title   string `json:"titre"`
	Content string `json:"contenu"`
	Shown   bool   `json:"affiche"`
}

// Tabs liste les onglets déjà partagés. Les autres ne sont pas mentionnés.
func (h *Hub) Tabs(profile string) ([]Tab, error) {
	l, err := h.choose(profile)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeoutCause(context.Background(), shortTimeout, fail(CodeExpired, "Le navigateur n'a pas répondu à temps."))
	defer cancel()
	raw, err := l.ask(ctx, methodTabs, struct{}{})
	if shut := h.gate(); shut != nil {
		return nil, shut
	}
	if err != nil {
		return nil, err
	}
	tabs := []Tab{}
	if json.Unmarshal(raw, &tabs) != nil {
		return nil, fail(CodeInternal, "Réponse illisible du navigateur.")
	}
	if len(tabs) > 500 {
		tabs = tabs[:500]
	}
	m := &masker{}
	for i := range tabs {
		t := &tabs[i]
		m.all(&t.URL, &t.Title)
		t.Title = clean(t.Title, 300)
		if t.Content != ContentDiagnostic {
			t.Content = ContentView
		}
	}
	h.used(l)
	return tabs, nil
}

func (q *PageQuery) check(who *Caller) error {
	who.Agent, who.Project, who.Reason = clean(who.Agent, 60), clean(who.Project, 60), clean(who.Reason, 240)
	if who.Agent == "" {
		who.Agent = "Agent"
	}
	if who.Reason == "" {
		return fail(CodeBadParams, "La raison est obligatoire : l'utilisateur la lit avant d'accepter.")
	}
	if (q.URL == "") == (q.Tab == nil) {
		return fail(CodeBadParams, "Indiquez soit une adresse, soit un onglet.")
	}
	if q.URL != "" {
		u, err := webURL(q.URL)
		if err != nil {
			return err
		}
		q.URL = u.String()
	}
	if q.Full {
		q.Content = ContentDiagnostic
	}
	switch q.Content {
	case "":
		q.Content = ContentView
	case ContentView, ContentDiagnostic:
	default:
		return fail(CodeBadParams, "Contenu inconnu.")
	}
	switch q.Image {
	case "":
		q.Image = "auto"
	case "auto", "oui", "non":
	default:
		return fail(CodeBadParams, "Choix d'image inconnu.")
	}
	return nil
}

// Page demande une page au navigateur. L'utilisateur décide là-bas ; ctx porte la patience de l'agent.
func (h *Hub) Page(ctx context.Context, who Caller, q PageQuery) (*Packet, error) {
	start := time.Now()
	if err := q.check(&who); err != nil {
		return nil, err
	}
	target := place(q.URL)
	e := journal.Entry{Time: start, Actor: who.Actor, Op: "nav.page", Target: target, Intent: who.Reason}
	if q.Tab != nil {
		e.Target = "onglet partagé"
	}
	l, err := h.choose(q.Profile)
	var p *Packet
	var facts []string
	if err == nil {
		p, facts, err = h.fetch(ctx, l, who, q, target)
	}

	by := "Pour " + who.Agent
	if who.Project != "" {
		by += ", projet " + who.Project
	}
	e.DurMs = time.Since(start).Milliseconds()
	var fault *Error
	switch {
	case err == nil:
		e.OK, e.Target, e.Status = true, place(p.URL), partialStatus(p)
		e.Detail = p.summary()
	case errors.As(err, &fault) && fault.Code == CodeExpired:
		e.OK, e.Status, e.Err = true, journal.StatusMissed, fault.Message
	default:
		e.Err = err.Error()
	}
	e.Detail = append(e.Detail, by)
	if l != nil {
		e.Detail = append(e.Detail, "Navigateur : "+l.greeting().Profile.Name)
	}
	for _, f := range facts {
		if f != e.Err {
			e.Detail = append(e.Detail, "Extension : "+f)
		}
	}
	h.log(e)
	if err != nil {
		return nil, err
	}
	h.used(l)
	return h.hand(p, q.Inline)
}

func (h *Hub) fetch(ctx context.Context, l *link, who Caller, q PageQuery, target string) (*Packet, []string, error) {
	ctx, stop := context.WithTimeoutCause(ctx, pageTimeout, fail(CodeExpired, "Pas de réponse à temps dans le navigateur."))
	defer stop()
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	r := &request{link: l, agent: who.Agent, place: target, cancel: cancel}
	h.mu.Lock()
	h.requests = append(h.recentRequests(), r)
	h.mu.Unlock()

	id := newID()
	params := map[string]any{
		"demande": id, "agent": Agent{Name: who.Agent, Project: who.Project}, "raison": who.Reason,
		"contenu": q.Content, "image": q.Image, "complet": q.Full,
	}
	if q.Tab != nil {
		params["onglet"] = *q.Tab
	} else {
		params["adresse"] = q.URL
	}
	raw, err := l.ask(ctx, methodPage, params)
	if ctx.Err() != nil {
		go func() { // l'agent n'attend plus : la question se retire de l'écran
			ctx, cancel := context.WithTimeout(context.Background(), shortTimeout)
			defer cancel()
			_, _ = l.ask(ctx, methodCancel, map[string]string{"demande": id})
		}()
	}

	h.mu.Lock()
	r.ended, r.cancel = time.Now(), nil
	facts := r.facts
	h.mu.Unlock()
	// Verrouillé pendant la lecture : rien n'est remis, même si la réponse est arrivée.
	if shut := h.gate(); shut != nil {
		return nil, facts, shut
	}
	if err != nil {
		var fault *Error
		if !errors.As(err, &fault) {
			fault = fail(CodeCancelled, "Demande annulée par l'agent.")
		}
		return nil, facts, fault
	}
	p, err := parsePacket(raw)
	if err != nil {
		return nil, facts, err
	}
	return p, facts, nil
}

// hand prépare un paquet pour son lecteur, avec l'image dans un fichier privé ou dans la réponse.
func (h *Hub) hand(p *Packet, inline bool) (*Packet, error) {
	if p.image == nil {
		return p, nil
	}
	out := *p
	at := ""
	if inline {
		at = p.image.dataURL()
	} else {
		var err error
		if at, err = h.shelf.saveImage(p); err != nil {
			out.View.NoImage = "SituLab n'a pas pu écrire l'image."
			return &out, nil
		}
	}
	out.View.Image = &at
	return &out, nil
}

// Shares liste les partages reçus, récents d'abord.
func (h *Hub) Shares(limit int) ([]ShareView, error) {
	if err := h.gate(); err != nil {
		return nil, err
	}
	return h.shelf.views(limit), nil
}

// ReadShare rend un partage entier. « last » désigne le plus récent.
func (h *Hub) ReadShare(id string, who Caller, inline bool) (*Packet, error) {
	if err := h.gate(); err != nil {
		return nil, err
	}
	name := clean(who.Agent, 60)
	if name == "" {
		name = "Agent"
	}
	p, ok := h.shelf.read(id, name)
	if !ok {
		return nil, fail(CodeBadParams, "Partage inconnu, effacé ou expiré.")
	}
	h.log(journal.Entry{Actor: who.Actor, Op: "nav.share", Target: place(p.URL), OK: true, Intent: clean(who.Reason, 240), Detail: []string{"Lu par " + name}})
	h.changed()
	return h.hand(p, inline)
}

// DropShare efface un partage ; vide, tous.
func (h *Hub) DropShare(id string) {
	if h.shelf.remove(id) {
		h.changed()
	}
}
