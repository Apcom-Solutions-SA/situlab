// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

package cli

import (
	"errors"
	"os"
	"testing"
	"time"

	"situlab/internal/config"
	"situlab/internal/core"
	"situlab/internal/daemon"
	"situlab/internal/ipc"
)

func TestMain(m *testing.M) {
	launch = func() error { return errors.New("SituLab ne se lance pas depuis un test") }
	os.Exit(m.Run())
}

// Un serveur MCP vit plus longtemps que la fenêtre qui le servait : il doit retrouver la suivante.
func TestRemoteReconnects(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("AppData", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("SITULAB_CONFIG_DIR", dir)
	if config.Dir() != dir {
		t.Skipf("dossier de configuration non isolé : %s", config.Dir())
	}
	svc, err := core.New("test")
	if err != nil {
		t.Fatal(err)
	}
	serve := func() *ipc.Server {
		t.Helper()
		srv, err := daemon.New(svc, stubPrompter{}).Serve(ipc.SocketPath())
		if err != nil {
			t.Fatal(err)
		}
		return srv
	}
	r := newRemote()
	first := serve()
	if _, err := r.PINSet(); err != nil {
		t.Fatalf("premier appel : %v", err)
	}
	first.Close()
	_ = r.cl.Close() // la fenêtre qui servait a disparu
	if _, err := r.PINSet(); err == nil {
		t.Fatal("sans démon, l'appel devait échouer")
	}
	defer serve().Close()
	if _, err := r.PINSet(); err != nil {
		t.Fatalf("après la relance : %v", err)
	}
	old := r.cl
	r.last = time.Now().Add(-staleAfter - time.Second)
	if _, err := r.PINSet(); err != nil || r.cl == old {
		t.Errorf("connexion ancienne : réouverture attendue (err=%v)", err)
	}
}
