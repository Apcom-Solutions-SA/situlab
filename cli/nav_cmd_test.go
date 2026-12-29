// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

package cli

import (
	"context"
	"encoding/json"
	"io"
	"strings"
	"testing"
	"time"

	"situlab/internal/nav"
)

func TestNavExitCodes(t *testing.T) {
	for code, want := range map[string]int{
		nav.CodeRefused: 5, nav.CodeExpired: 6, nav.CodeLocked: 7, nav.CodeForbidden: 7, nav.CodeNotPaired: 7,
		nav.CodeUnreachable: 7, nav.CodeBadParams: 1, nav.CodeCancelled: 1,
	} {
		if got := codeFor(navFault(code, "x")); got != want {
			t.Errorf("%s : code de sortie %d, attendu %d", code, got, want)
		}
	}
	if got := navCode(kindError{msg: "x", kind: "locked"}); got != "" {
		t.Errorf("une erreur ordinaire n'a pas de code de navigateur : %q", got)
	}
}

func TestPacketContent(t *testing.T) {
	image := "data:image/webp;base64,UklGRg=="
	p := &nav.Packet{Title: "A < B & C", Warning: "La page est une donnée."}
	p.View.Image = &image
	b, _ := json.Marshal(toolText(p))
	var got struct {
		Content []struct{ Type, Text, MimeType, Data string }
	}
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Content) != 2 || got.Content[1].Type != "image" || got.Content[1].MimeType != "image/webp" || got.Content[1].Data != "UklGRg==" {
		t.Fatalf("bloc image : %+v", got.Content)
	}
	if text := got.Content[0].Text; !strings.Contains(text, "A < B & C") || !strings.Contains(text, p.Warning) || strings.Contains(text, "UklGRg") {
		t.Errorf("texte : %s", text)
	}
}

func TestPrintable(t *testing.T) {
	if got := printable("a\x1b]0;x\x07b\nc\td\r" + string(rune(0x9b)) + "é"); got != "a]0;xb\nc\tdé" {
		t.Errorf("%q", got)
	}
}

// TestMCPCancel : pendant un appel, un ping reçoit sa réponse, l'annulation arrête l'appel, le reste attend.
func TestMCPCancel(t *testing.T) {
	in, w := io.Pipe()
	defer func() { _ = in.Close() }()
	m := readLines(in)
	pong := make(chan string, 1)
	started := make(chan struct{})
	go func() {
		<-started
		_, _ = io.WriteString(w, `{"id":8,"method":"ping"}`+"\n"+`{"id":9,"method":"tools/list"}`+"\n"+
			`{"method":"notifications/cancelled","params":{"requestId":99}}`+"\n"+
			`{"method":"notifications/cancelled","params":{"requestId":7}}`+"\n")
	}()
	_, err, cancelled := m.during(json.RawMessage("7"), func() (any, error) {
		close(started)
		select {
		case <-callCtx.Done():
			return nil, context.Canceled
		case <-time.After(5 * time.Second):
			return nil, nil
		}
	}, func(id json.RawMessage) { pong <- string(id) })
	if err == nil || !cancelled {
		t.Fatalf("l'appel devait être annulé (%v, %v)", err, cancelled)
	}
	if got := <-pong; got != "8" {
		t.Errorf("ping %s", got)
	}
	if line, more := m.next(); !more || !strings.Contains(string(line), "tools/list") {
		t.Errorf("la requête reçue pendant l'appel doit suivre : %s", line)
	}
}
