// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

package nav

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// --- Cryptographie ---

func TestVectors(t *testing.T) {
	raw, err := os.ReadFile("testdata/vecteurs.json")
	if err != nil {
		t.Fatal(err)
	}
	var v map[string]string
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	textExt := proofText(roleExtension, v["profil"], v["nonceExtension"], v["nonceSitulab"])
	textLab := proofText(roleSituLab, v["profil"], v["nonceExtension"], v["nonceSitulab"])
	if textExt != v["texteExtension"] || textLab != v["texteSitulab"] {
		t.Fatal("texte signé différent du protocole")
	}
	if !verify(v["cleExtension"], v["preuveExtension"], textExt) || !verify(v["cleSitulab"], v["preuveSitulab"], textLab) {
		t.Fatal("les preuves des vecteurs doivent être acceptées")
	}
	for name, ok := range map[string]bool{
		"rôle échangé":    verify(v["cleExtension"], v["preuveExtension"], textLab),
		"clé échangée":    verify(v["cleSitulab"], v["preuveExtension"], textExt),
		"preuve échangée": verify(v["cleExtension"], v["preuveSitulab"], textExt),
		"preuve tronquée": verify(v["cleExtension"], v["preuveExtension"][:80], textExt),
		"preuve vide":     verify(v["cleExtension"], "", textExt),
	} {
		if ok {
			t.Errorf("%s : acceptée à tort", name)
		}
	}
	if got := pairingCode(v["cleExtension"], v["cleSitulab"], v["nonceExtension"], v["nonceSitulab"]); got != v["code"] {
		t.Errorf("code = %s, attendu %s", got, v["code"])
	}
}

func TestParsePublicRefusesBadPoints(t *testing.T) {
	off := make([]byte, 65)
	off[0], off[64] = 4, 7
	for name, s := range map[string]string{
		"hors de la courbe": b64.EncodeToString(off), "vide": "", "court": b64.EncodeToString(off[:64]),
		"infini": b64.EncodeToString([]byte{0}), "remplissage": b64.EncodeToString(off) + "=",
	} {
		if _, err := parsePublic(s); err == nil {
			t.Errorf("%s : clé acceptée à tort", name)
		}
	}
}

func TestKeySurvivesAndHeals(t *testing.T) {
	dir := t.TempDir()
	first, err := loadKey(dir)
	if err != nil {
		t.Fatal(err)
	}
	again, err := loadKey(dir)
	if err != nil || !first.Equal(again) {
		t.Fatalf("la clé doit être relue à l'identique (%v)", err)
	}
	if err := os.WriteFile(filepath.Join(dir, keyFile), []byte("illisible"), 0o600); err != nil {
		t.Fatal(err)
	}
	fresh, err := loadKey(dir)
	if err != nil || first.Equal(fresh) {
		t.Fatalf("un fichier illisible doit donner une clé neuve (%v)", err)
	}
}

// --- Cadrage et enveloppe ---

type slowReader struct{ r io.Reader }

func (s slowReader) Read(p []byte) (int, error) { return s.r.Read(p[:1]) }

func TestNativeFraming(t *testing.T) {
	var b strings.Builder
	for _, s := range []string{"un", "", "trois"} {
		if err := writeNative(&b, []byte(s), 10); err != nil {
			t.Fatal(err)
		}
	}
	r := slowReader{strings.NewReader(b.String())} // collés, puis lus octet par octet
	for _, want := range []string{"un", "", "trois"} {
		if got, err := readNative(r, 10); err != nil || string(got) != want {
			t.Fatalf("lu %q (%v), attendu %q", got, err, want)
		}
	}
	if _, err := readNative(r, 10); !errors.Is(err, io.EOF) {
		t.Errorf("fin attendue, obtenu %v", err)
	}
	if err := writeNative(io.Discard, make([]byte, 11), 10); !errors.Is(err, errNativeSize) {
		t.Errorf("message trop long écrit : %v", err)
	}
	head := func(n uint32, rest string) io.Reader {
		return strings.NewReader(string(binary.LittleEndian.AppendUint32(nil, n)) + rest)
	}
	if _, err := readNative(head(11, ""), 10); !errors.Is(err, errNativeSize) {
		t.Errorf("message trop long lu : %v", err)
	}
	if _, err := readNative(head(5, "ab"), 10); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Errorf("message coupé : %v", err)
	}
}

func TestParseMessage(t *testing.T) {
	for in, want := range map[string]bool{
		`{"v":1,"id":"a","methode":"bonjour"}`:       true,
		`{"v":1,"id":"a","ok":true}`:                 true,
		`{"v":1,"id":"a","methode":"x","inconnu":3}`: true,
		`{"v":2,"id":"a","methode":"bonjour"}`:       false,
		`{"id":"a","methode":"bonjour"}`:             false,
		`{"v":1,"methode":"bonjour"}`:                false,
		`{"v":1,"id":"a"}`:                           false,
		`{"v":1,"evenement":"etat"}`:                 false,
		`{"v":1,"id":7,"methode":"x"}`:               false,
		`[]`:                                         false,
		``:                                           false,
		`{"v":1`:                                     false,
	} {
		if _, ok := parseMessage([]byte(in)); ok != want {
			t.Errorf("%s : %v, attendu %v", in, ok, want)
		}
	}
}

func TestHostCall(t *testing.T) {
	for _, c := range []struct {
		args          []string
		host, allowed bool
	}{
		{[]string{"chrome-extension://nhlfemdnijmaphadoaaamkeleoaipokg/", "--parent-window=0"}, true, true},
		{[]string{"chrome-extension://nhlfemdnijmaphadoaaamkeleoaipokg"}, true, false},
		{[]string{"chrome-extension://aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa/"}, true, false},
		{[]string{"nav", "status"}, false, false},
		{nil, false, false},
	} {
		if host, allowed := HostCall(c.args); host != c.host || allowed != c.allowed {
			t.Errorf("%v : %v %v", c.args, host, allowed)
		}
	}
}

func TestRelayStopsWithEitherEnd(t *testing.T) {
	for _, side := range []string{"navigateur", "démon"} {
		inR, inW := io.Pipe()
		outR, outW := io.Pipe()
		ours, theirs := net.Pipe()
		end := make(chan error, 1)
		go func() { end <- Relay(inR, outW, &pipeConn{c: theirs}) }()
		daemon := &pipeConn{c: ours}
		go func() { _ = writeNative(inW, []byte("aller"), 100) }()
		if b, err := daemon.Read(); err != nil || string(b) != "aller" {
			t.Fatalf("aller : %q %v", b, err)
		}
		go func() { _ = daemon.Write([]byte("retour")) }()
		if b, err := readNative(outR, 100); err != nil || string(b) != "retour" {
			t.Fatalf("retour : %q %v", b, err)
		}
		if side == "navigateur" {
			_ = inW.Close()
		} else {
			_ = ours.Close()
		}
		select {
		case err := <-end:
			if err != nil {
				t.Errorf("%s fermé : %v", side, err)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s fermé : le relais ne s'arrête pas", side)
		}
	}
}

// --- Règle, magasin et partages ---

func TestAlwaysNeedsPIN(t *testing.T) {
	b := newBench(t)
	if b.hub.Status().Policy != PolicyUnlocked {
		t.Fatal("par défaut : seulement déverrouillé")
	}
	if err := b.hub.SetPolicy(PolicyAlways, "000000"); err == nil {
		t.Error("« toujours » sans le bon PIN")
	}
	if err := b.hub.SetPolicy(PolicyNever, ""); err != nil {
		t.Errorf("un choix plus strict ne demande pas le PIN : %v", err)
	}
	if err := b.hub.SetPolicy("autre", "123456"); err == nil {
		t.Error("réglage inconnu accepté")
	}
}

func TestStoreRefusesForgery(t *testing.T) {
	b := newBench(t)
	b.extension(profileA, nil).pair()
	path := filepath.Join(b.hub.env.Dir, storeFile)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	reopen := func(content string) *store {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		st, _ := openStore(b.hub.env.Dir, b.hub.env.DeviceKey)
		return st
	}
	if st := reopen(string(raw)); len(st.browsers()) != 1 {
		t.Fatal("un fichier intact doit être relu")
	}
	if st := reopen(strings.Replace(string(raw), `"deverrouille"`, `"toujours"`, 1)); st.policy() != PolicyUnlocked || len(st.browsers()) != 0 {
		t.Error("règle élargie à la main : elle doit être ignorée")
	}
	if st := reopen(strings.Replace(string(raw), profileA, profileB, 1)); len(st.browsers()) != 0 {
		t.Error("navigateur ajouté à la main : il doit être ignoré")
	}
	if st := reopen(strings.Replace(string(raw), `"deverrouille"`, `"jamais"`, 1)); st.policy() != PolicyNever {
		t.Error("« jamais » doit rester acquis")
	}
	if st := reopen("{"); st.policy() != PolicyUnlocked || len(st.browsers()) != 0 {
		t.Error("fichier illisible : réglages par défaut attendus")
	}
}

func TestStoreWithoutDeviceKey(t *testing.T) {
	b := newBench(t)
	b.extension(profileA, nil).pair()
	path := filepath.Join(b.hub.env.Dir, storeFile)
	before, _ := os.ReadFile(path)
	st, tampered := openStore(b.hub.env.Dir, nil)
	if tampered || st.policy() != PolicyUnlocked || len(st.browsers()) != 0 {
		t.Errorf("sans clé d'appareil : règle par défaut et aucun navigateur attendus (%v, %d)", tampered, len(st.browsers()))
	}
	if err := st.setPolicy(PolicyAlways); err == nil {
		t.Error("sans clé d'appareil, rien ne doit s'enregistrer")
	}
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Error("les appairages enregistrés doivent rester intacts")
	}
}

func TestHeaderMasking(t *testing.T) {
	m := &masker{}
	for _, c := range [][3]string{
		{"X-Api-Key", "abc123", maskMark}, {"Content-Type", "text/html", "text/html"}, {"Cookie", maskMark, maskMark}, {"X-Vide", "", ""},
	} {
		if got := m.header(c[0], c[1]); got != c[2] {
			t.Errorf("%s : %q, attendu %q", c[0], got, c[2])
		}
	}
	if m.total != 1 {
		t.Errorf("%d masquage compté, attendu 1", m.total)
	}
}

func TestPlaceHidesSecrets(t *testing.T) {
	if got := place("https://exemple.ch/api/token=abcdef123?x=1"); strings.Contains(got, "abcdef") || !strings.HasPrefix(got, "exemple.ch/api/") {
		t.Errorf("lieu : %s", got)
	}
	m := &masker{}
	masked := m.text("https://exemple.ch/api/token=abcdef123")
	if place(masked) != place("https://exemple.ch/api/token=abcdef123") {
		t.Error("l'adresse masquée et l'adresse reçue doivent désigner le même lieu")
	}
}

func TestShelfBounds(t *testing.T) {
	s := newShelf(t.TempDir())
	now := time.Now()
	s.now = func() time.Time { return now }
	add := func(id string, size int) { s.add(&Packet{ID: id}, size, "") }
	for i := range 25 {
		add(string(rune('a'+i)), 1)
	}
	if v := s.views(0); len(v) != maxShares || v[0].ID != "y" || v[len(v)-1].ID != "f" {
		t.Errorf("nombre : %d", len(v))
	}
	if v := s.views(3); len(v) != 3 {
		t.Errorf("limite : %d", len(v))
	}
	add("gros1", 40<<20)
	add("gros2", 40<<20)
	if v := s.views(0); len(v) != 1 || v[0].ID != "gros2" {
		t.Errorf("taille : %+v", v)
	}
	now = now.Add(shareTTL + time.Second)
	if v := s.views(0); len(v) != 0 {
		t.Errorf("durée : %+v", v)
	}
}

func TestStartClearsImages(t *testing.T) {
	b := newBench(t)
	left := filepath.Join(b.hub.shelf.dir, "reste.webp")
	if err := writePrivate(left, []byte("x")); err != nil {
		t.Fatal(err)
	}
	b.hub.Start()
	if _, err := os.Stat(left); !os.IsNotExist(err) {
		t.Error("une image d'une session précédente doit être effacée au démarrage")
	}
}

func TestCleanAndOrigin(t *testing.T) {
	raw := "  a\n\tb" + string(rune(0x202e)) + "c" + string(rune(0)) + " " + strings.Repeat("é", 50)
	if got := clean(raw, 10); got != "a bc ééééé" {
		t.Errorf("clean : %q", got)
	}
	for in, want := range map[string]string{
		"https://Exemple.CH/page?x=1": "https://exemple.ch", "http://localhost:3000": "http://localhost:3000",
		"https://exemple.ch:443/": "https://exemple.ch", "http://[::1]:8080/a": "http://[::1]:8080",
		"ftp://exemple.ch": "", "exemple.ch": "", "https://moi@exemple.ch": "", "https://é.ch": "",
	} {
		if got, ok := Origin(in); got != want || ok != (want != "") {
			t.Errorf("Origin(%q) = %q, %v", in, got, ok)
		}
	}
}
