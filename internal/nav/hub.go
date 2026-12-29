// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

package nav

import (
	"context"
	"crypto/ecdsa"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"situlab/internal/journal"
)

// PairAnswer est la réponse de l'utilisateur à la fenêtre d'appairage.
type PairAnswer int

const (
	PairRefused PairAnswer = iota
	PairExpired
	PairConfirmed
)

// PairRequest est ce que la fenêtre d'appairage montre. Les noms sont déclarés par le navigateur.
type PairRequest struct {
	Code      string `json:"code"`
	Profile   string `json:"profile"`
	Browser   string `json:"browser"`
	Extension string `json:"extension"`
	Replaces  bool   `json:"replaces"` // ce profil était appairé avec une autre clé
}

// Env relie le dialogue au reste de SituLab.
type Env struct {
	Version   string
	Dir       string // dossier de configuration
	DeviceKey []byte // signe nav.json ; vide : règle par défaut, aucun navigateur
	Declare   bool   // déclarer l'hôte natif à Chromium (faux pour une instance isolée)

	Unlocked  func() bool
	PINSet    func() bool
	VerifyPIN func(string) (bool, error)
	AskPIN    func(context.Context, PairRequest) (string, PairAnswer)
	Project   func(origin string) (repo, spoke string)
	Log       func(journal.Entry)
	Changed   func() // l'écran des réglages est à rafraîchir
}

// Refus d'appairage : au troisième en dix minutes, plus de fenêtre pendant dix minutes.
const (
	pairMisses = 3
	pairWindow = 10 * time.Minute
)

// recentFact : temps pendant lequel un fait rapporté par l'extension est rattaché à une ligne déjà écrite.
const recentFact = time.Minute

// Hub tient les liaisons, l'appairage, les demandes d'agents et les partages. Il vit dans l'instance de
// SituLab qui sert le démon.
type Hub struct {
	env   Env
	shelf *shelf

	keyMu sync.Mutex
	key   *ecdsa.PrivateKey

	mu       sync.Mutex
	store    *store
	links    map[*link]bool
	requests []*request
	pairing  bool
	misses   []time.Time
	barred   time.Time // trop de refus : pas de fenêtre avant cette heure
	seen     []sighting
	declErr  error
	closed   bool
	serving  sync.WaitGroup
}

// request est une demande de page, en cours ou à peine terminée.
type request struct {
	link   *link
	agent  string
	place  string
	facts  []string
	cancel context.CancelCauseFunc
	ended  time.Time
}

// sighting est un partage ou un appairage récent, déjà inscrit au journal.
type sighting struct {
	link *link
	what string
	at   time.Time
}

// New prépare le dialogue. Rien n'est servi ni déclaré avant Start.
func New(env Env) *Hub {
	h := &Hub{env: env, shelf: newShelf(env.Dir), links: map[*link]bool{}, closed: true}
	h.store, _ = openStore(env.Dir, env.DeviceKey)
	return h
}

// Start ouvre le dialogue : cette instance sert désormais le démon.
func (h *Hub) Start() {
	st, tampered := openStore(h.env.Dir, h.env.DeviceKey)
	h.mu.Lock()
	h.store, h.closed = st, false
	h.mu.Unlock()
	h.shelf.reset()
	if tampered {
		h.log(journal.Entry{Actor: "auto", Op: "nav.policy", Target: storeFile, Err: "réglages du navigateur non reconnus : appairages retirés, règle par défaut"})
	}
	h.applyDeclaration()
	h.changed()
}

// Close coupe toutes les liaisons, attend leur fin et oublie les partages. Plus rien n'est écrit ensuite.
func (h *Hub) Close() {
	h.mu.Lock()
	h.closed = true
	links := h.linkList()
	h.mu.Unlock()
	for _, l := range links {
		_ = l.conn.Close()
	}
	h.serving.Wait()
	h.shelf.reset()
}

// Forget est Close, avec retrait de la déclaration : les données de SituLab vont être effacées.
func (h *Hub) Forget() {
	h.Close()
	if h.env.Declare {
		_ = undeclare(h.env.Dir)
	}
	h.mu.Lock()
	h.store = &store{path: h.store.path, device: h.env.DeviceKey, data: storeData{Policy: PolicyUnlocked}}
	h.mu.Unlock()
	h.keyMu.Lock()
	h.key = nil
	h.keyMu.Unlock()
}

func (h *Hub) linkList() []*link {
	out := make([]*link, 0, len(h.links))
	for l := range h.links {
		out = append(out, l)
	}
	return out
}

func (h *Hub) data() *store {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.store
}

func (h *Hub) changed() {
	if h.env.Changed != nil {
		h.env.Changed()
	}
}

func (h *Hub) log(e journal.Entry) {
	if h.env.Log == nil {
		return
	}
	if e.Time.IsZero() {
		e.Time = time.Now()
	}
	e.Keep = true
	h.env.Log(e)
}

func (h *Hub) applyDeclaration() {
	if !h.env.Declare {
		return
	}
	var err error
	if h.data().policy() == PolicyNever {
		err = undeclare(h.env.Dir)
	} else {
		var replaced string
		if replaced, err = declare(h.env.Dir); err == nil && replaced != "" {
			h.log(journal.Entry{Actor: "auto", Op: "nav.policy", Target: HostName, OK: true, Detail: []string{"Déclaration remplacée, elle désignait " + clean(replaced, 300)}})
		}
	}
	h.mu.Lock()
	h.declErr = err
	h.mu.Unlock()
}

// --- État et règle ---

type linkState struct {
	Session string `json:"session"`
	Policy  string `json:"politique"`
}

func (h *Hub) state() linkState {
	st := linkState{Session: "verrouillee", Policy: h.data().policy()}
	if h.env.Unlocked() {
		st.Session = "ouverte"
	}
	return st
}

// gate applique la règle du côté de SituLab, sans attendre que l'extension refuse.
func (h *Hub) gate() error {
	switch st := h.state(); {
	case st.Policy == PolicyNever:
		return fail(CodeForbidden, "Le réglage de SituLab interdit le dialogue avec le navigateur (Réglages, Navigateur).")
	case st.Policy == PolicyUnlocked && st.Session != "ouverte":
		return fail(CodeLocked, "SituLab est verrouillé : l'utilisateur doit le déverrouiller sur le poste.")
	}
	return nil
}

// StateChanged est à appeler à chaque verrouillage, déverrouillage ou changement de règle.
func (h *Hub) StateChanged() {
	shut := h.gate()
	h.mu.Lock()
	links := h.linkList()
	if shut != nil {
		for _, r := range h.requests {
			if r.cancel != nil {
				r.cancel(shut)
			}
		}
	}
	h.mu.Unlock()
	for _, l := range links {
		go l.pushState() // un relais lent ne retarde pas les autres
	}
	h.changed()
}

// SetPolicy change la règle. Seul le choix « toujours » demande le PIN.
func (h *Hub) SetPolicy(policy, pin string) error {
	if !validPolicy(policy) {
		return fail(CodeBadParams, "Réglage inconnu.")
	}
	st := h.data()
	before := st.policy()
	if policy == before {
		return nil
	}
	if policy == PolicyAlways {
		if ok, err := h.env.VerifyPIN(pin); err != nil {
			return err
		} else if !ok {
			return errors.New("PIN incorrect")
		}
	}
	if err := st.setPolicy(policy); err != nil {
		return err
	}
	h.log(journal.Entry{Actor: "fenetre", Op: "nav.policy", Target: policy, OK: true, Detail: []string{"Réglage précédent : " + before}})
	h.StateChanged()
	h.applyDeclaration()
	h.changed()
	return nil
}

// --- Identité ---

func (h *Hub) secret() (*ecdsa.PrivateKey, error) {
	h.keyMu.Lock()
	defer h.keyMu.Unlock()
	if h.key == nil {
		key, err := loadKey(h.env.Dir)
		if err != nil {
			return nil, fail(CodeInternal, "La clé de SituLab pour le navigateur est indisponible.")
		}
		h.key = key
	}
	return h.key, nil
}

func (h *Hub) publicKey() (string, error) {
	key, err := h.secret()
	if err != nil {
		return "", err
	}
	return encodePublic(key)
}

func (h *Hub) prove(x *hello) (string, error) {
	key, err := h.secret()
	if err != nil {
		return "", err
	}
	return sign(key, proofText(roleSituLab, x.Profile.ID, x.Nonce, x.labNonce))
}

// knows dit si ce profil est appairé avec cette clé publique.
func (h *Hub) knows(x *hello) bool {
	b, ok := h.data().find(x.Profile.ID)
	return ok && sameKey(b.Key, x.Key)
}

// --- Liaisons ---

// Serve tient une liaison jusqu'à sa coupure.
func (h *Hub) Serve(c Conn) {
	l := &link{hub: h, conn: c, done: make(chan struct{}), waiting: map[string]chan message{}}
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		_ = c.Close()
		return
	}
	h.links[l] = true
	h.serving.Add(1)
	h.mu.Unlock()
	defer h.serving.Done()

	l.run()

	_ = c.Close()
	l.mu.Lock()
	was := l.proven
	l.closed = true
	l.mu.Unlock()
	close(l.done)
	l.work.Wait()
	h.mu.Lock()
	delete(h.links, l)
	h.mu.Unlock()
	if was {
		h.data().touch(l.profile(), func(b *Browser) { b.LastLink = time.Now() })
	}
	if was || l.greeting() != nil {
		h.changed()
	}
}

// linked ouvre le service d'un navigateur prouvé. Une liaison plus ancienne du même profil s'efface.
func (h *Hub) linked(l *link, b Browser) {
	x := l.greeting()
	h.mu.Lock()
	var old []*link
	for o := range h.links {
		if o != l && o.profile() == b.ID && o.isProven() {
			old = append(old, o)
		}
	}
	h.mu.Unlock()
	for _, o := range old {
		_ = o.conn.Close()
	}
	h.data().touch(b.ID, func(b *Browser) {
		b.LastLink = time.Now()
		b.Name, b.Browser, b.Version, b.Extension = x.Profile.Name, x.Browser.Name, x.Browser.Version, x.Extension.Version
	})
	l.setProven(true)
	if !h.knows(x) { // révoqué dans l'intervalle
		h.expel(l)
		return
	}
	l.pushState() // l'état a pu changer depuis « bonjour »
	h.changed()
}

func (h *Hub) expel(l *link) {
	if l.isProven() {
		_ = l.event(eventRevoked, struct{}{})
	}
	l.setProven(false)
}

// approve ouvre la fenêtre d'appairage et enregistre le navigateur une fois le PIN vérifié.
func (h *Hub) approve(ctx context.Context, x *hello) (Browser, error) {
	if !h.env.PINSet() {
		return Browser{}, fail(CodeRefused, "Aucun PIN dans SituLab : créez-en un avant d'appairer ce navigateur.")
	}
	if h.data().policy() == PolicyNever {
		return Browser{}, fail(CodeForbidden, "Le réglage de SituLab interdit le dialogue avec le navigateur.")
	}
	now := time.Now()
	h.mu.Lock()
	if wait := h.barred.Sub(now); wait > 0 {
		h.mu.Unlock()
		return Browser{}, fail(CodeRefused, fmt.Sprintf("Trop de refus : réessayez dans %d min.", int(wait.Minutes())+1))
	}
	if h.pairing {
		h.mu.Unlock()
		return Browser{}, fail(CodeBusy, "Un appairage est déjà en cours dans SituLab.")
	}
	h.pairing = true
	h.mu.Unlock()

	known, had := h.data().find(x.Profile.ID)
	pin, answer := h.env.AskPIN(ctx, PairRequest{
		Code:    pairingCode(x.Key, x.labKey, x.Nonce, x.labNonce),
		Profile: x.Profile.Name, Browser: strings.TrimSpace(x.Browser.Name + " " + x.Browser.Version),
		Extension: x.Extension.Version, Replaces: had && !sameKey(known.Key, x.Key),
	})
	b := Browser{
		ID: x.Profile.ID, Name: x.Profile.Name, Browser: x.Browser.Name, Version: x.Browser.Version,
		Extension: x.Extension.Version, Key: x.Key, PairedAt: time.Now(), LastLink: time.Now(),
	}
	var err error
	switch {
	case ctx.Err() != nil || answer == PairExpired:
		err = fail(CodeExpired, "Pas de réponse à temps dans SituLab.")
	case answer != PairConfirmed:
		err = fail(CodeRefused, "Appairage refusé dans SituLab.")
	default:
		if ok, verr := h.env.VerifyPIN(pin); verr != nil || !ok {
			err = fail(CodeRefused, "Le PIN n'a pas été accepté dans SituLab.")
		} else if serr := h.data().put(b); serr != nil {
			err = fail(CodeInternal, "SituLab n'a pas pu enregistrer l'appairage.")
		}
	}

	h.mu.Lock()
	h.pairing = false
	h.countMiss(err != nil)
	h.mu.Unlock()
	e := journal.Entry{Actor: "navigateur", Op: "nav.pair", Target: x.Profile.Name, OK: err == nil, Detail: []string{x.Browser.Name + " " + x.Browser.Version + ", extension " + x.Extension.Version}}
	if err != nil {
		e.Err = err.Error()
	} else {
		h.see(nil, "liaison")
	}
	h.log(e)
	return b, err
}

// countMiss tient le compte des appairages non aboutis : refusés, expirés ou abandonnés par le navigateur.
func (h *Hub) countMiss(missed bool) {
	if !missed {
		h.misses = nil
		return
	}
	now := time.Now()
	recent := []time.Time{now}
	for _, t := range h.misses {
		if now.Sub(t) < pairWindow {
			recent = append(recent, t)
		}
	}
	if h.misses = recent; len(recent) >= pairMisses {
		h.misses, h.barred = nil, now.Add(pairWindow)
	}
}

// Revoke retire un navigateur, avec effet immédiat.
func (h *Hub) Revoke(id string) error {
	b, ok := h.data().find(id)
	if !ok {
		return fail(CodeBadParams, "Navigateur inconnu.")
	}
	if err := h.data().remove(id); err != nil {
		return err
	}
	gone := fail(CodeNotPaired, "L'appairage de ce navigateur vient d'être retiré.")
	h.mu.Lock()
	links := h.linkList()
	for _, r := range h.requests {
		if r.cancel != nil && r.link.profile() == id {
			r.cancel(gone)
		}
	}
	h.mu.Unlock()
	for _, l := range links {
		if l.profile() == id {
			h.expel(l)
		}
	}
	h.log(journal.Entry{Actor: "fenetre", Op: "nav.revoke", Target: b.Name, OK: true, Detail: []string{b.Browser + " " + b.Version}})
	h.changed()
	return nil
}

// --- Requêtes de l'extension ---

func (h *Hub) serve(l *link, method string, raw json.RawMessage) (any, error) {
	switch method {
	case methodShare:
		return struct{}{}, h.deposit(l, raw)
	case methodJournal:
		h.fact(l, raw)
		return struct{}{}, nil
	case methodProject:
		if err := h.gate(); err != nil {
			return nil, err
		}
		var p struct {
			Origin string `json:"origine"`
		}
		_ = json.Unmarshal(raw, &p)
		var out struct {
			Repo  string `json:"depot,omitempty"`
			Spoke string `json:"spoke,omitempty"`
		}
		if o, ok := Origin(p.Origin); ok && h.env.Project != nil {
			out.Repo, out.Spoke = h.env.Project(o)
		}
		return out, nil
	}
	return nil, fail(CodeNoMethod, "Méthode inconnue.")
}

func (h *Hub) deposit(l *link, raw json.RawMessage) error {
	if err := h.gate(); err != nil {
		return err
	}
	p, err := parsePacket(raw)
	if err != nil {
		return err
	}
	p.Origin, p.Agent = originShare, nil
	name := l.greeting().Profile.Name
	h.shelf.add(p, len(raw), name)
	h.used(l)
	h.see(l, place(p.URL))
	h.log(journal.Entry{
		Actor: "navigateur", Op: "nav.share", Target: place(p.URL), OK: true, Status: partialStatus(p),
		Detail: append(p.summary(), "Navigateur : "+name),
	})
	h.changed()
	return nil
}

func (h *Hub) see(l *link, what string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.seen = append(h.recentSeen(), sighting{link: l, what: what, at: time.Now()})
}

func (h *Hub) recentSeen() []sighting {
	kept := h.seen[:0]
	for _, s := range h.seen {
		if time.Since(s.at) < recentFact {
			kept = append(kept, s)
		}
	}
	h.seen = kept
	return kept
}

// fact reçoit le point de vue de l'extension. Il complète la ligne de SituLab quand elle existe ; sinon il
// en forme une.
func (h *Hub) fact(l *link, raw json.RawMessage) {
	var f struct {
		Kind  string `json:"genre"`
		Host  string `json:"hote"`
		URL   string `json:"adresse"`
		Agent string `json:"agent"`
		Text  string `json:"texte"`
	}
	if json.Unmarshal(raw, &f) != nil {
		return
	}
	m := &masker{}
	where, text, agent := place(f.URL), clean(m.text(f.Text), 300), clean(f.Agent, 60)
	e := journal.Entry{Actor: "navigateur", Target: where, OK: f.Kind != "refus"}
	switch f.Kind {
	case "lecture", "refus":
		if h.attach(l, agent, where, text) {
			return
		}
		e.Op = "nav.page"
	case "partage", "liaison":
		e.Op = "nav.share"
		what := where
		if f.Kind == "liaison" {
			e.Op, what, e.Target = "nav.pair", "liaison", l.greeting().Profile.Name
		}
		h.mu.Lock()
		known := false
		for _, s := range h.recentSeen() {
			known = known || (s.what == what && (s.link == nil || s.link == l))
		}
		h.mu.Unlock()
		if known {
			return
		}
	default:
		return
	}
	if e.OK {
		e.Detail = []string{text}
	} else {
		e.Err = text
	}
	if agent != "" {
		e.Detail = append(e.Detail, "Agent : "+agent)
	}
	h.log(e)
}

// attach rattache un fait à la demande qu'il concerne : même navigateur, même agent, même page, ou la seule
// en cours pour cet agent (la page a pu rediriger).
func (h *Hub) attach(l *link, agent, where, text string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	var same []*request
	for _, r := range h.recentRequests() {
		if r.link == l && r.agent == agent {
			same = append(same, r)
		}
	}
	for _, r := range same {
		if r.place == where || len(same) == 1 {
			if r.ended.IsZero() {
				r.facts = append(r.facts, text)
			}
			return true
		}
	}
	return false
}

func (h *Hub) recentRequests() []*request {
	kept := h.requests[:0]
	for _, r := range h.requests {
		if r.ended.IsZero() || time.Since(r.ended) < recentFact {
			kept = append(kept, r)
		}
	}
	h.requests = kept
	return kept
}

func (h *Hub) used(l *link) {
	h.data().touch(l.profile(), func(b *Browser) { b.LastUsed = time.Now() })
}

func partialStatus(p *Packet) string {
	if p.Partial != "" {
		return journal.StatusPartial
	}
	return ""
}

// summary dit ce qui a été transmis, sans rien du contenu.
func (p *Packet) summary() []string {
	what := "Vue"
	if p.Content == ContentDiagnostic {
		what = fmt.Sprintf("Vue et diagnostic (console %d, réseau %d)", len(p.Console), len(p.Network))
	}
	if p.image != nil {
		what += ", image"
	}
	out := []string{what, fmt.Sprintf("Éléments masqués : %d", p.Masking.Total)}
	if p.Partial != "" {
		out = append(out, "Partiel : "+p.Partial)
	}
	return out
}
