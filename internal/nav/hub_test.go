// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

package nav

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"situlab/internal/journal"
)

// --- Ouverture et appairage ---

func TestNothingBeforeProof(t *testing.T) {
	b := newBench(t)
	x := b.extension(profileA, nil)
	if _, e := x.ask(methodProve, map[string]string{"preuve": "x"}); e == nil || e.Code != CodeNotPaired {
		t.Errorf("prouver avant bonjour : %v", e)
	}
	x.hello()
	if x.lab.Paired || x.lab.Proof != "" || x.lab.State != nil {
		t.Error("un inconnu ne reçoit ni preuve ni état")
	}
	for _, m := range []string{methodShare, methodJournal, methodProject, "autre"} {
		if _, e := x.ask(m, packet("https://exemple.ch/", "x")); e == nil || e.Code != CodeNotPaired {
			t.Errorf("%s avant la preuve : %v", m, e)
		}
	}
	if _, e := x.ask(methodProve, x.proof(roleExtension)); e == nil || e.Code != CodeNotPaired {
		t.Errorf("prouver sans appairage : %v", e)
	}
	if _, e := x.ask(methodHello, x.greeting()); e == nil {
		t.Error("un second bonjour doit être refusé")
	}
	if n := b.hub.shelf.count(); n != 0 {
		t.Errorf("%d partage gardé avant la preuve", n)
	}
}

func TestHelloRefusals(t *testing.T) {
	b := newBench(t)
	for name, c := range map[string]struct {
		field string
		value any
		code  string
	}{
		"version":   {"protocole", 2, CodeIncompatible},
		"extension": {"extension", map[string]string{"id": "autre"}, CodeRefused},
		"nonce":     {"nonce", "court", CodeBadParams},
		"clé":       {"clePublique", "AAAA", CodeBadParams},
		"profil":    {"profil", map[string]string{"id": "a|b|c|d|e|f"}, CodeBadParams},
	} {
		x := b.extension(profileA, nil)
		g := x.greeting()
		g[c.field] = c.value
		if _, e := x.ask(methodHello, g); e == nil || e.Code != c.code {
			t.Errorf("%s : %v, attendu %s", name, e, c.code)
		}
	}
}

func TestPairThenReconnect(t *testing.T) {
	b := newBench(t)
	var shown PairRequest
	b.ask = func(_ context.Context, r PairRequest) (string, PairAnswer) {
		shown = r
		return "123456", PairConfirmed
	}
	x := b.extension(profileA, nil)
	x.pair()
	if want := pairingCode(x.public, x.lab.Key, x.nonce, x.lab.Nonce); shown.Code != want || shown.Browser != "Grand-Désert 159" || shown.Replaces {
		t.Errorf("fenêtre : %+v, code attendu %s", shown, want)
	}
	stolen := x.proof(roleExtension)

	y := b.extension(profileA, x.key)
	y.hello()
	if !y.lab.Paired || !verify(y.lab.Key, y.lab.Proof, proofText(roleSituLab, profileA, y.nonce, y.lab.Nonce)) || y.lab.State == nil {
		t.Fatal("un navigateur connu reçoit la preuve et l'état")
	}
	if y.lab.Nonce == x.lab.Nonce {
		t.Error("le nonce doit changer à chaque connexion")
	}
	if _, e := y.ask(methodProve, stolen); e == nil || e.Code != CodeRefused {
		t.Errorf("preuve rejouée d'une autre connexion : %v", e)
	}
	if _, e := y.ask(methodProve, y.proof(roleSituLab)); e == nil || e.Code != CodeRefused {
		t.Errorf("preuve au mauvais rôle : %v", e)
	}
	if _, e := y.ask(methodProve, y.proof(roleExtension)); e != nil {
		t.Fatalf("prouver : %v", e)
	}
	select { // la liaison précédente du même profil s'efface
	case <-x.closed:
	case <-time.After(5 * time.Second):
		t.Error("l'ancienne liaison est restée ouverte")
	}

	z := b.extension(profileA, nil) // même profil, autre clé
	z.hello()
	if z.lab.Paired || z.lab.Proof != "" {
		t.Error("une autre clé ne doit pas être reconnue")
	}
}

func TestPairingRefusalsAndLimits(t *testing.T) {
	b := newBench(t)
	windows, answer, pin := 0, PairRefused, "123456"
	b.ask = func(context.Context, PairRequest) (string, PairAnswer) {
		windows++
		return pin, answer
	}
	x := b.extension(profileA, nil)
	x.hello()
	if _, e := x.ask(methodPair, x.proof(roleSituLab)); e == nil || e.Code != CodeRefused || windows != 0 {
		t.Fatalf("mauvaise preuve : %v, %d fenêtre", e, windows)
	}
	try := func(want string) {
		t.Helper()
		if _, e := x.ask(methodPair, x.proof(roleExtension)); e == nil || e.Code != want {
			t.Fatalf("appairage : %v, attendu %s", e, want)
		}
	}
	try(CodeRefused)
	answer = PairExpired
	try(CodeExpired)
	answer, pin = PairConfirmed, "000000"
	try(CodeRefused) // PIN faux : le démon revérifie, quoi qu'en dise la fenêtre
	pin = "123456"
	try(CodeRefused)
	if windows != 3 {
		t.Errorf("%d fenêtres, attendu 3 : après trois échecs, plus aucune", windows)
	}
	b.hub.mu.Lock()
	b.hub.barred = time.Now()
	b.hub.mu.Unlock()
	if _, e := x.ask(methodPair, x.proof(roleExtension)); e != nil {
		t.Errorf("après l'attente : %v", e)
	}
	if n := len(b.entries("nav.pair")); n != 4 {
		t.Errorf("%d lignes nav.pair, attendu 4", n)
	}
}

func TestPairingOneAtATimeAndAbandon(t *testing.T) {
	b := newBench(t)
	shown, gone := make(chan struct{}), make(chan struct{})
	b.ask = func(ctx context.Context, _ PairRequest) (string, PairAnswer) {
		close(shown)
		<-ctx.Done()
		close(gone)
		return "", PairExpired
	}
	x, y := b.extension(profileA, nil), b.extension(profileB, nil)
	x.hello()
	y.hello()
	go func() { _, _ = x.ask(methodPair, x.proof(roleExtension)) }()
	<-shown
	if _, e := y.ask(methodPair, y.proof(roleExtension)); e == nil || e.Code != CodeBusy {
		t.Errorf("second appairage : %v", e)
	}
	_ = x.conn.Close()
	select {
	case <-gone:
	case <-time.After(5 * time.Second):
		t.Fatal("le navigateur parti, la fenêtre doit se fermer")
	}
	if n := len(b.hub.data().browsers()); n != 0 {
		t.Errorf("%d navigateur enregistré sans accord", n)
	}
}

// La pastille « Web » de la fenêtre se lit dans Status : à appairer, relié, puis absent.
func TestWaitingForPairing(t *testing.T) {
	b := newBench(t)
	var changes atomic.Int32
	b.hub.env.Changed = func() { changes.Add(1) }
	if b.hub.Status().Waiting {
		t.Fatal("sans extension, rien n'attend")
	}
	x := b.extension(profileA, nil)
	x.hello()
	until(t, "à appairer", func() bool { return b.hub.Status().Waiting && changes.Load() > 0 })
	if _, e := x.ask(methodPair, x.proof(roleExtension)); e != nil {
		t.Fatal(e)
	}
	until(t, "relié", func() bool {
		st := b.hub.Status()
		return !st.Waiting && len(st.Browsers) == 1 && st.Browsers[0].Connected
	})
	n := changes.Load()
	_ = x.conn.Close()
	until(t, "absent", func() bool {
		st := b.hub.Status()
		return !st.Waiting && !st.Browsers[0].Connected && changes.Load() > n
	})

	y := b.extension(profileB, nil) // un second navigateur vient, puis repart sans s'appairer
	y.hello()
	until(t, "second à appairer", func() bool { return b.hub.Status().Waiting })
	n = changes.Load()
	_ = y.conn.Close()
	until(t, "second reparti", func() bool { return !b.hub.Status().Waiting && changes.Load() > n })
}

func TestRevoke(t *testing.T) {
	b := newBench(t)
	x := b.extension(profileA, nil)
	x.pair()
	if err := b.hub.Revoke(profileA); err != nil {
		t.Fatal(err)
	}
	until(t, "revoque", func() bool {
		x.mu.Lock()
		defer x.mu.Unlock()
		return x.events[len(x.events)-1] == eventRevoked
	})
	if _, e := x.ask(methodShare, packet("https://exemple.ch/", "x")); e == nil || e.Code != CodeNotPaired {
		t.Errorf("partage après révocation : %v", e)
	}
	if _, err := b.hub.Tabs(""); codeOf(err) != CodeNotPaired {
		t.Errorf("onglets après révocation : %v", err)
	}
	if _, e := x.ask(methodPair, x.proof(roleExtension)); e != nil { // l'extension réappaire sur la même liaison
		t.Errorf("nouvel appairage : %v", e)
	}
}

// --- Règle et session ---

func TestPolicyAndSession(t *testing.T) {
	for _, c := range []struct {
		policy string
		open   bool
		want   string
	}{
		{PolicyAlways, true, ""}, {PolicyAlways, false, ""},
		{PolicyUnlocked, true, ""}, {PolicyUnlocked, false, CodeLocked},
		{PolicyNever, true, CodeForbidden}, {PolicyNever, false, CodeForbidden},
	} {
		b := newBench(t)
		x := b.extension(profileA, nil)
		x.handle(func(string, json.RawMessage) (any, *Error) { return packet("https://exemple.ch/", "bonjour"), nil })
		x.pair()
		if err := b.hub.SetPolicy(c.policy, "123456"); err != nil {
			t.Fatal(err)
		}
		b.session(c.open)
		want := linkState{Session: map[bool]string{true: "ouverte", false: "verrouillee"}[c.open], Policy: c.policy}
		until(t, "état envoyé", func() bool { s := x.sent(); return s[len(s)-1] == want })

		_, err := b.hub.Page(t.Context(), who, query("https://exemple.ch/"))
		_, listErr := b.hub.Shares(0)
		got := []string{codeOf(err), codeOf(listErr), ""}
		if _, e := x.ask(methodShare, packet("https://exemple.ch/", "x")); e != nil {
			got[2] = e.Code
		}
		for i, g := range got {
			if g != c.want {
				t.Errorf("%s, session ouverte %v, essai %d : %q, attendu %q", c.policy, c.open, i, g, c.want)
			}
		}
	}
}

// --- Demandes d'agents ---

func TestPageJournalsOneLine(t *testing.T) {
	b := newBench(t)
	x := b.extension(profileA, nil)
	var asked map[string]any
	x.handle(func(_ string, p json.RawMessage) (any, *Error) {
		_ = json.Unmarshal(p, &asked)
		_, _ = x.ask(methodJournal, map[string]any{"id": "1", "genre": "lecture", "hote": "exemple.ch",
			"adresse": "https://exemple.ch/arrivee", "agent": "Claude Code", "texte": "Vue : 12 mots"})
		out := packet("https://exemple.ch/arrivee?jeton=secret123", "password: hunter2222 et https://moi:motdepasse@hote.ch/")
		out["partiel"] = "Onglet en arrière-plan"
		return out, nil
	})
	x.pair()
	p, err := b.hub.Page(t.Context(), who, PageQuery{URL: "https://exemple.ch/depart?id=9", Full: true})
	if err != nil {
		t.Fatal(err)
	}
	if asked["contenu"] != "diagnostic" || asked["complet"] != true || asked["raison"] != who.Reason || asked["adresse"] != "https://exemple.ch/depart?id=9" {
		t.Errorf("demande transmise : %v", asked)
	}
	if strings.Contains(p.View.Text, "hunter2222") || strings.Contains(p.View.Text, "motdepasse") || p.Masking.Total < 3 {
		t.Errorf("masquage : %q, %+v", p.View.Text, p.Masking)
	}
	if p.Warning == "" {
		t.Error("l'avertissement doit accompagner le paquet")
	}
	if p.View.Image == nil {
		t.Fatal("image attendue")
	}
	if st, err := os.Stat(*p.View.Image); err != nil || st.Size() != 4 {
		t.Errorf("image sur disque : %v", err)
	}
	lines := b.entries("nav.page")
	if len(lines) != 1 {
		t.Fatalf("%d lignes, attendu 1 : %+v", len(lines), lines)
	}
	e, text := lines[0], strings.Join(lines[0].Detail, " | ")
	if e.Target != "exemple.ch/arrivee" || e.Status != journal.StatusPartial || !e.Keep || e.Intent != who.Reason ||
		!strings.Contains(text, "Extension : Vue : 12 mots") || strings.Contains(text, "secret123") {
		t.Errorf("ligne : %+v", e)
	}
}

func TestPageFailures(t *testing.T) {
	b := newBench(t)
	page := func(q PageQuery) string {
		_, err := b.hub.Page(t.Context(), who, q)
		return codeOf(err)
	}
	ok := query("https://exemple.ch/")
	if got := page(ok); got != CodeNotPaired {
		t.Errorf("sans navigateur : %s", got)
	}
	x := b.extension(profileA, nil)
	x.pair()
	x.handle(func(string, json.RawMessage) (any, *Error) { return nil, fail(CodeRefused, "L'utilisateur a refusé.") })
	if got := page(ok); got != CodeRefused {
		t.Errorf("refus : %s", got)
	}
	x.handle(func(string, json.RawMessage) (any, *Error) { return nil, fail("inventé", "") })
	if got := page(ok); got != CodeInternal {
		t.Errorf("code inconnu : %s", got)
	}
	seven := int64(7)
	for name, q := range map[string]PageQuery{
		"rien": {}, "les deux": {URL: ok.URL, Tab: &seven}, "contenu": {URL: ok.URL, Content: "tout"}, "image": {URL: ok.URL, Image: "peut-être"},
	} {
		if got := page(q); got != CodeBadParams {
			t.Errorf("%s : %s", name, got)
		}
	}
	for _, u := range []string{"file:///c:/secret", "chrome://settings", "exemple.ch", "javascript:alert(1)"} {
		if got := page(query(u)); got != CodeBadURL {
			t.Errorf("%s : %s", u, got)
		}
	}
	mute := who
	mute.Reason = "  "
	if _, err := b.hub.Page(t.Context(), mute, ok); codeOf(err) != CodeBadParams {
		t.Errorf("sans raison : %v", err)
	}
	_ = x.conn.Close()
	until(t, "liaison tombée", func() bool { return len(b.hub.connected()) == 0 })
	if got := page(ok); got != CodeUnreachable {
		t.Errorf("navigateur fermé : %s", got)
	}
}

func TestPageWithdrawsQuestion(t *testing.T) {
	defer func(d time.Duration) { pageTimeout = d }(pageTimeout)
	for name, c := range map[string]struct {
		stop func(b *bench, cancel context.CancelFunc)
		want string
	}{
		"agent interrompu": {func(_ *bench, cancel context.CancelFunc) { cancel() }, CodeCancelled},
		"délai dépassé":    {nil, CodeExpired},
		"verrouillage":     {func(b *bench, _ context.CancelFunc) { b.session(false) }, CodeLocked},
		"révocation":       {func(b *bench, _ context.CancelFunc) { _ = b.hub.Revoke(profileA) }, CodeNotPaired},
	} {
		pageTimeout = 5 * time.Second
		if c.stop == nil {
			pageTimeout = 50 * time.Millisecond
		}
		b := newBench(t)
		x := b.extension(profileA, nil)
		x.pair()
		ctx, cancel := context.WithCancel(t.Context())
		asked, withdrawn, release := make(chan string, 1), make(chan string, 1), make(chan struct{})
		x.handle(func(m string, p json.RawMessage) (any, *Error) {
			var q struct {
				ID string `json:"demande"`
			}
			_ = json.Unmarshal(p, &q)
			if m == methodCancel {
				withdrawn <- q.ID
				return map[string]bool{"annulee": true}, nil
			}
			asked <- q.ID
			if c.stop != nil {
				c.stop(b, cancel)
			}
			<-release
			return packet("https://exemple.ch/", "trop tard"), nil
		})
		if _, err := b.hub.Page(ctx, who, query("https://exemple.ch/")); codeOf(err) != c.want {
			t.Errorf("%s : %v, attendu %s", name, err, c.want)
		}
		if c.want == CodeCancelled || c.want == CodeExpired {
			select {
			case id := <-withdrawn:
				if id != <-asked {
					t.Errorf("%s : la mauvaise demande est retirée", name)
				}
			case <-time.After(5 * time.Second):
				t.Errorf("%s : la question reste à l'écran", name)
			}
		}
		if e := b.entries("nav.page"); len(e) != 1 || (c.want == CodeExpired) != (e[0].Status == journal.StatusMissed) {
			t.Errorf("%s : journal %+v", name, e)
		}
		cancel()
		close(release)
	}
}

func TestChooseBrowser(t *testing.T) {
	b := newBench(t)
	x, y := b.extension(profileA, nil), b.extension(profileB, nil)
	x.pair()
	y.pair()
	for _, e := range []*fakeExt{x, y} {
		e.handle(func(string, json.RawMessage) (any, *Error) {
			return []Tab{{Tab: 1, URL: "https://" + e.profile[:1] + ".ch/", Title: "T"}}, nil
		})
	}
	first := func(profile string) string {
		tabs, err := b.hub.Tabs(profile)
		if err != nil {
			return codeOf(err)
		}
		return tabs[0].URL
	}
	if _, err := b.hub.Tabs(""); codeOf(err) != CodeBadParams || !strings.Contains(err.Error(), profileA) || !strings.Contains(err.Error(), profileB) {
		t.Errorf("deux navigateurs, aucun utilisé : %v", err)
	}
	for _, c := range [][2]string{{profileB, "https://b.ch/"}, {"", "https://b.ch/"}, {"profil A", "https://a.ch/"}, {"inconnu", CodeBadParams}} {
		if got := first(c[0]); got != c[1] {
			t.Errorf("profil %q : %s, attendu %s", c[0], got, c[1])
		}
	}
}

// --- Partages et projets ---

func TestSharesFlow(t *testing.T) {
	b := newBench(t)
	x := b.extension(profileA, nil)
	x.pair()
	sent := packet("https://exemple.ch/page?x=1", "bonjour")
	for range 2 { // un renvoi du même partage ne le double pas
		if _, e := x.ask(methodShare, sent); e != nil {
			t.Fatal(e)
		}
	}
	_, _ = x.ask(methodJournal, map[string]any{"genre": "partage", "adresse": "https://exemple.ch/page", "texte": "Vue"})
	list, err := b.hub.Shares(0)
	if err != nil || len(list) != 1 || list[0].Title != "Accueil" || !list[0].Image {
		t.Fatalf("liste : %+v %v", list, err)
	}
	p, err := b.hub.ReadShare("last", who, true)
	if err != nil || p.Agent != nil || p.Origin != "partage" || !strings.HasPrefix(*p.View.Image, "data:image/webp;base64,") {
		t.Fatalf("lecture : %+v %v", p, err)
	}
	if _, err := os.Stat(b.hub.shelf.dir); !os.IsNotExist(err) {
		t.Error("une lecture MCP ne doit rien écrire sur le disque")
	}
	p, err = b.hub.ReadShare(list[0].ID, who, false)
	if err != nil {
		t.Fatal(err)
	}
	file := *p.View.Image
	if _, err := os.Stat(file); err != nil {
		t.Fatal(err)
	}
	if list, _ = b.hub.Shares(0); len(list[0].ReadBy) != 1 || list[0].ReadBy[0] != "Claude Code" {
		t.Errorf("lecteurs : %v", list[0].ReadBy)
	}
	if n := len(b.entries("nav.share")); n != 4 {
		t.Errorf("%d lignes de partage, attendu 4 (deux dépôts, deux lectures, aucun doublon de l'extension)", n)
	}
	b.session(false)
	if _, err := b.hub.ReadShare("last", who, false); codeOf(err) != CodeLocked {
		t.Errorf("partage lisible session verrouillée : %v", err)
	}
	b.session(true)
	b.hub.DropShare(list[0].ID)
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Error("l'image doit partir avec le partage")
	}
	if _, err := b.hub.ReadShare("last", who, false); codeOf(err) != CodeBadParams {
		t.Errorf("partage effacé : %v", err)
	}
}

func TestProjectAndUnknownMethod(t *testing.T) {
	b := newBench(t)
	x := b.extension(profileA, nil)
	x.pair()
	if raw, e := x.ask(methodProject, map[string]string{"origine": "https://exemple.ch"}); e != nil || string(raw) != `{"depot":"site","spoke":"spoke-site"}` {
		t.Errorf("projet connu : %s %v", raw, e)
	}
	if raw, e := x.ask(methodProject, map[string]string{"origine": "https://autre.ch"}); e != nil || string(raw) != "{}" {
		t.Errorf("projet inconnu : %s %v", raw, e)
	}
	if _, e := x.ask("inconnue", nil); e == nil || e.Code != CodeNoMethod {
		t.Errorf("méthode inconnue : %v", e)
	}
}
