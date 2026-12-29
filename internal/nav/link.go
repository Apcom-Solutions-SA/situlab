// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

package nav

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"sync"
	"time"
)

// Conn est la connexion d'un relais : des messages entiers, dans les deux sens.
type Conn interface {
	Read() ([]byte, error)
	Write([]byte) error
	Close() error
}

// hello est ce que l'extension annonce en ouvrant la liaison.
type hello struct {
	Protocol  int `json:"protocole"`
	Extension struct {
		ID      string `json:"id"`
		Version string `json:"version"`
	} `json:"extension"`
	Browser struct {
		Name    string `json:"nom"`
		Version string `json:"version"`
	} `json:"navigateur"`
	Profile struct {
		ID   string `json:"id"`
		Name string `json:"nom"`
	} `json:"profil"`
	Key   string `json:"clePublique"`
	Nonce string `json:"nonce"`

	labNonce string
	labKey   string
}

// link est la liaison avec un navigateur, de son premier message à sa coupure.
type link struct {
	hub  *Hub
	conn Conn
	done chan struct{}  // fermé quand la liaison tombe
	work sync.WaitGroup // appairage en cours : la fin de la liaison l'attend

	stateMu sync.Mutex // un seul évènement d'état à la fois : le dernier envoyé est le plus récent

	mu      sync.Mutex
	hello   *hello
	proven  bool // la preuve de l'extension a été vérifiée
	closed  bool
	waiting map[string]chan message
}

func (l *link) isProven() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.proven && !l.closed
}

func (l *link) setProven(on bool) {
	l.mu.Lock()
	l.proven = on
	l.mu.Unlock()
}

func (l *link) greeting() *hello {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.hello
}

// profile rend l'identifiant du profil, vide avant « bonjour ».
func (l *link) profile() string {
	if h := l.greeting(); h != nil {
		return h.Profile.ID
	}
	return ""
}

func (l *link) send(m message) error {
	m.V = protocolVersion
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	return l.conn.Write(b)
}

func (l *link) event(name string, params any) error {
	b, err := json.Marshal(params)
	if err != nil {
		return err
	}
	return l.send(message{Event: name, Params: b})
}

// pushState envoie l'état du moment. Calculé sous le verrou, il ne peut pas être dépassé par un plus ancien.
func (l *link) pushState() {
	l.stateMu.Lock()
	defer l.stateMu.Unlock()
	if l.isProven() {
		_ = l.event(eventState, l.hub.state())
	}
}

func (l *link) answer(id string, result any, err error) {
	m := message{ID: id, OK: new(bool)}
	if err == nil {
		m.Result, err = json.Marshal(result)
	}
	if err != nil {
		var e *Error
		if !errors.As(err, &e) {
			e = fail(CodeInternal, "Erreur interne de SituLab.")
		}
		m.Result, m.Err = nil, e
	}
	*m.OK = m.Err == nil
	_ = l.send(m)
}

// ask pose une requête à l'extension et attend sa réponse.
func (l *link) ask(ctx context.Context, method string, params any) (json.RawMessage, error) {
	raw, err := json.Marshal(params)
	if err != nil {
		return nil, err
	}
	id, reply := newID(), make(chan message, 1)
	l.mu.Lock()
	if l.closed || !l.proven {
		l.mu.Unlock()
		return nil, errLinkDown()
	}
	l.waiting[id] = reply
	l.mu.Unlock()
	defer func() {
		l.mu.Lock()
		delete(l.waiting, id)
		l.mu.Unlock()
	}()
	if err := l.send(message{ID: id, Method: method, Params: raw}); err != nil {
		return nil, errLinkDown()
	}
	select {
	case m := <-reply:
		if *m.OK {
			return m.Result, nil
		}
		e := fail(CodeInternal, "Le navigateur a refusé sans explication.")
		if m.Err != nil {
			if knownCodes[m.Err.Code] {
				e.Code = m.Err.Code
			}
			if text := clean(m.Err.Message, 300); text != "" {
				e.Message = text
			}
		}
		return nil, e
	case <-l.done:
		return nil, errLinkDown()
	case <-ctx.Done():
		return nil, context.Cause(ctx)
	}
}

func errLinkDown() *Error { return fail(CodeUnreachable, "La liaison avec le navigateur est coupée.") }

// run lit la liaison jusqu'à sa coupure.
func (l *link) run() {
	silent := time.AfterFunc(helloTimeout, func() {
		if l.greeting() == nil {
			_ = l.conn.Close()
		}
	})
	defer silent.Stop()
	for {
		b, err := l.conn.Read()
		if err != nil {
			return
		}
		if m, ok := parseMessage(b); ok {
			l.receive(m)
		}
	}
}

func (l *link) receive(m message) {
	if m.Method == "" {
		l.mu.Lock()
		reply := l.waiting[m.ID]
		delete(l.waiting, m.ID)
		l.mu.Unlock()
		if reply != nil {
			reply <- m
		}
		return
	}
	switch m.Method {
	case methodHello:
		result, err := l.greet(m.Params)
		l.answer(m.ID, result, err)
		if err == nil && !l.hub.knows(l.greeting()) {
			l.hub.changed() // à appairer
		}
	case methodProve:
		b, err := l.prove(m.Params)
		if err != nil {
			l.answer(m.ID, nil, err)
			return
		}
		l.setProven(true) // avant la réponse : l'extension peut enchaîner aussitôt
		l.answer(m.ID, struct{}{}, nil)
		l.hub.linked(l, b)
	case methodPair:
		l.work.Go(func() { // attend l'utilisateur : la lecture continue, et voit la coupure
			result, b, err := l.pair(m.Params)
			if err == nil {
				l.setProven(true)
			}
			l.answer(m.ID, result, err)
			if err == nil {
				l.hub.linked(l, b)
			}
		})
	default:
		if !l.isProven() {
			l.answer(m.ID, nil, fail(CodeNotPaired, "Ce navigateur n'est pas appairé."))
			return
		}
		result, err := l.hub.serve(l, m.Method, m.Params)
		l.answer(m.ID, result, err)
	}
}

type helloResult struct {
	SituLab struct {
		Version string `json:"version"`
	} `json:"situlab"`
	Key    string     `json:"clePublique"`
	Nonce  string     `json:"nonce"`
	Paired bool       `json:"appaire"`
	Proof  string     `json:"preuve,omitempty"`
	State  *linkState `json:"etat,omitempty"`
}

// greet répond à « bonjour ». Une connexion n'en accepte qu'un : ses nonces ne servent que pour elle.
func (l *link) greet(raw json.RawMessage) (any, error) {
	if l.greeting() != nil {
		return nil, fail(CodeBadParams, "Liaison déjà ouverte.")
	}
	var h hello
	if json.Unmarshal(raw, &h) != nil {
		return nil, fail(CodeBadParams, "Présentation illisible.")
	}
	if h.Protocol != protocolVersion {
		who := "SituLab"
		if h.Protocol < protocolVersion {
			who = "l'extension"
		}
		return nil, fail(CodeIncompatible, "Versions trop éloignées : mettez "+who+" à jour.")
	}
	if h.Extension.ID != ExtensionID {
		return nil, fail(CodeRefused, "Extension inconnue.")
	}
	if _, err := parsePublic(h.Key); err != nil || !validID(h.Profile.ID) || !validNonce(h.Nonce) {
		return nil, fail(CodeBadParams, "Présentation incomplète.")
	}
	h.Extension.Version = clean(h.Extension.Version, 40)
	h.Browser.Name, h.Browser.Version = clean(h.Browser.Name, 60), clean(h.Browser.Version, 40)
	h.Profile.Name = clean(h.Profile.Name, 60)
	if h.Browser.Name == "" {
		h.Browser.Name = "Navigateur"
	}
	if h.Profile.Name == "" {
		h.Profile.Name = "Profil sans nom"
	}

	public, err := l.hub.publicKey()
	if err != nil {
		return nil, err
	}
	h.labKey, h.labNonce = public, newNonce()
	r := helloResult{Key: public, Nonce: h.labNonce, Paired: l.hub.knows(&h)}
	r.SituLab.Version = l.hub.env.Version
	if r.Paired {
		if r.Proof, err = l.hub.prove(&h); err != nil {
			return nil, err
		}
		st := l.hub.state()
		r.State = &st
	}
	l.mu.Lock()
	l.hello = &h
	l.mu.Unlock()
	return r, nil
}

type proofParams struct {
	Proof string `json:"preuve"`
}

// checkProof vérifie que l'autre côté détient la clé annoncée dans « bonjour ».
func (l *link) checkProof(raw json.RawMessage) (*hello, error) {
	h := l.greeting()
	if h == nil {
		return nil, fail(CodeBadParams, "La liaison commence par « bonjour ».")
	}
	var p proofParams
	if json.Unmarshal(raw, &p) != nil || !verify(h.Key, p.Proof, proofText(roleExtension, h.Profile.ID, h.Nonce, h.labNonce)) {
		return nil, fail(CodeRefused, "Preuve invalide.")
	}
	return h, nil
}

// prove traite « prouver » : la clé est d'abord comparée au profil enregistré, puis la preuve vérifiée.
func (l *link) prove(raw json.RawMessage) (Browser, error) {
	h := l.greeting()
	if h == nil || !l.hub.knows(h) {
		return Browser{}, fail(CodeNotPaired, "Ce navigateur n'est pas appairé.")
	}
	if _, err := l.checkProof(raw); err != nil {
		return Browser{}, err
	}
	b, _ := l.hub.data().find(h.Profile.ID)
	return b, nil
}

type pairResult struct {
	Proof string    `json:"preuve"`
	State linkState `json:"etat"`
}

func (l *link) pair(raw json.RawMessage) (any, Browser, error) {
	h, err := l.checkProof(raw)
	if err != nil {
		return nil, Browser{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), pairTimeout)
	defer cancel()
	go func() { // le navigateur parti, la fenêtre n'a plus d'objet
		select {
		case <-l.done:
			cancel()
		case <-ctx.Done():
		}
	}()
	b, err := l.hub.approve(ctx, h)
	if err != nil {
		return nil, Browser{}, err
	}
	proof, err := l.hub.prove(h)
	if err != nil {
		return nil, Browser{}, err
	}
	return pairResult{Proof: proof, State: l.hub.state()}, b, nil
}

func sameKey(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }
