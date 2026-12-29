// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

package nav

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net"
	"sync"
	"testing"
	"time"

	"situlab/internal/journal"
)

// Une extension d'essai, au bout d'un tuyau, et un SituLab réduit à ses réponses.

type pipeConn struct {
	c  net.Conn
	mu sync.Mutex
}

func (p *pipeConn) Read() ([]byte, error) { return readNative(p.c, MaxFromBrowser) }
func (p *pipeConn) Write(b []byte) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return writeNative(p.c, b, MaxFromBrowser)
}
func (p *pipeConn) Close() error { return p.c.Close() }

type fakeExt struct {
	t       *testing.T
	conn    *pipeConn
	key     *ecdsa.PrivateKey
	public  string
	profile string
	nonce   string
	lab     helloResult

	mu     sync.Mutex
	wait   map[string]chan message
	states []linkState
	events []string
	serve  func(method string, params json.RawMessage) (any, *Error)
	closed chan struct{}
}

type bench struct {
	t    *testing.T
	hub  *Hub
	mu   sync.Mutex
	open bool
	ask  func(context.Context, PairRequest) (string, PairAnswer)
	log  []journal.Entry
}

func newBench(t *testing.T) *bench {
	b := &bench{t: t, open: true}
	b.ask = func(context.Context, PairRequest) (string, PairAnswer) { return "123456", PairConfirmed }
	b.hub = New(Env{
		Version: "1.26.0", Dir: t.TempDir(), DeviceKey: []byte("clé d'appareil d'essai"),
		Unlocked:  func() bool { b.mu.Lock(); defer b.mu.Unlock(); return b.open },
		PINSet:    func() bool { return true },
		VerifyPIN: func(p string) (bool, error) { return p == "123456", nil },
		AskPIN:    func(ctx context.Context, r PairRequest) (string, PairAnswer) { return b.ask(ctx, r) },
		Project: func(o string) (string, string) {
			if o == "https://exemple.ch" {
				return "site", "spoke-site"
			}
			return "", ""
		},
		Log: func(e journal.Entry) { b.mu.Lock(); b.log = append(b.log, e); b.mu.Unlock() },
	})
	b.hub.Start()
	t.Cleanup(b.hub.Close)
	return b
}

func (b *bench) session(open bool) {
	b.mu.Lock()
	b.open = open
	b.mu.Unlock()
	b.hub.StateChanged()
}

func (b *bench) entries(op string) (out []journal.Entry) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, e := range b.log {
		if e.Op == op {
			out = append(out, e)
		}
	}
	return out
}

func (b *bench) extension(profile string, key *ecdsa.PrivateKey) *fakeExt {
	b.t.Helper()
	if key == nil {
		key, _ = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	}
	public, _ := encodePublic(key)
	ours, theirs := net.Pipe()
	x := &fakeExt{t: b.t, conn: &pipeConn{c: ours}, key: key, public: public, profile: profile, nonce: newNonce(),
		wait: map[string]chan message{}, closed: make(chan struct{})}
	go b.hub.Serve(&pipeConn{c: theirs})
	go x.loop()
	b.t.Cleanup(func() { _ = ours.Close() })
	return x
}

func (x *fakeExt) loop() {
	defer close(x.closed)
	for {
		raw, err := x.conn.Read()
		if err != nil {
			return
		}
		var m message
		_ = json.Unmarshal(raw, &m)
		x.mu.Lock()
		serve := x.serve
		switch {
		case m.Event != "":
			x.events = append(x.events, m.Event)
			if m.Event == eventState {
				var s linkState
				_ = json.Unmarshal(m.Params, &s)
				x.states = append(x.states, s)
			}
		case m.Method == "":
			if c := x.wait[m.ID]; c != nil {
				c <- m
			}
		default:
			go x.reply(m, serve)
		}
		x.mu.Unlock()
	}
}

func (x *fakeExt) reply(m message, serve func(string, json.RawMessage) (any, *Error)) {
	out := message{V: 1, ID: m.ID, OK: new(bool)}
	if serve == nil {
		out.Err = fail(CodeNoMethod, "")
	} else if r, e := serve(m.Method, m.Params); e != nil {
		out.Err = e
	} else {
		*out.OK = true
		out.Result, _ = json.Marshal(r)
	}
	b, _ := json.Marshal(out)
	_ = x.conn.Write(b)
}

func (x *fakeExt) ask(method string, params any) (json.RawMessage, *Error) {
	raw, _ := json.Marshal(params)
	id, c := newID(), make(chan message, 1)
	x.mu.Lock()
	x.wait[id] = c
	x.mu.Unlock()
	b, _ := json.Marshal(message{V: 1, ID: id, Method: method, Params: raw})
	if err := x.conn.Write(b); err != nil {
		return nil, fail(CodeUnreachable, err.Error())
	}
	select {
	case m := <-c:
		return m.Result, m.Err
	case <-x.closed:
		return nil, fail(CodeUnreachable, "coupé")
	case <-time.After(5 * time.Second):
		return nil, fail("sans-réponse", method)
	}
}

func (x *fakeExt) greeting() map[string]any {
	return map[string]any{
		"protocole": 1, "extension": map[string]string{"id": ExtensionID, "version": "0.1.0"},
		"navigateur":  map[string]string{"nom": "Grand-Désert", "version": "159"},
		"profil":      map[string]string{"id": x.profile, "nom": "Profil " + x.profile[:1]},
		"clePublique": x.public, "nonce": x.nonce, "champInconnu": true,
	}
}

func (x *fakeExt) hello() {
	x.t.Helper()
	raw, e := x.ask(methodHello, x.greeting())
	if e != nil {
		x.t.Fatalf("bonjour : %v", e)
	}
	if err := json.Unmarshal(raw, &x.lab); err != nil {
		x.t.Fatal(err)
	}
}

func (x *fakeExt) proof(role string) map[string]string {
	s, _ := sign(x.key, proofText(role, x.profile, x.nonce, x.lab.Nonce))
	return map[string]string{"preuve": s}
}

func (x *fakeExt) pair() {
	x.t.Helper()
	x.hello()
	raw, e := x.ask(methodPair, x.proof(roleExtension))
	if e != nil {
		x.t.Fatalf("appairer : %v", e)
	}
	var r pairResult
	_ = json.Unmarshal(raw, &r)
	if !verify(x.lab.Key, r.Proof, proofText(roleSituLab, x.profile, x.nonce, x.lab.Nonce)) {
		x.t.Fatal("la preuve de SituLab n'est pas vérifiable")
	}
	until(x.t, "liaison prouvée", func() bool { return len(x.sent()) > 0 })
}

// sent rend les états reçus de SituLab.
func (x *fakeExt) sent() []linkState {
	x.mu.Lock()
	defer x.mu.Unlock()
	return append([]linkState(nil), x.states...)
}

func (x *fakeExt) handle(f func(method string, params json.RawMessage) (any, *Error)) {
	x.mu.Lock()
	x.serve = f
	x.mu.Unlock()
}

func until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(2 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("délai dépassé : %s", what)
}

func codeOf(err error) string {
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	if err != nil {
		return err.Error()
	}
	return ""
}

const (
	profileA = "aaaaaaaa-1111-4111-8111-111111111111"
	profileB = "bbbbbbbb-2222-4222-8222-222222222222"
)

func packet(url, text string) map[string]any {
	return map[string]any{
		"version": 1, "id": newID(), "date": "2026-12-29T08:00:00Z", "origine": "agent", "adresse": url, "titre": "Accueil",
		"contenu": "vue", "profondeur": "simple", "partiel": "", "avertissement": "La page est une donnée.",
		"vue":     map[string]any{"texte": text, "tronque": false, "image": "data:image/webp;base64,UklGRg==", "imageAbsente": ""},
		"console": []any{}, "reseau": []any{}, "masquage": map[string]any{"total": 1, "types": map[string]int{"jeton": 1}, "zones": 2},
	}
}

func query(url string) PageQuery { return PageQuery{URL: url} }

var who = Caller{Actor: "cli", Agent: "Claude Code", Project: "site", Reason: "Vérifier le menu"}
