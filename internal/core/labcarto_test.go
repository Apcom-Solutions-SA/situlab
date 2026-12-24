// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

package core

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"situlab/internal/config"
	"situlab/internal/keyring"
)

// fakeLab simule la surface backup de lab.apcom (contrat 2.3) : POST/GET/liste des blobs + GET /pepper
// + PUT/GET /key. Stockage opaque en mémoire — il ne déchiffre jamais rien (comme le vrai lab).
type fakeLab struct {
	mu      sync.Mutex
	pepper  string            // base64
	wrapped []byte            // BK enveloppée (opaque) ; nil = aucune déposée
	blobs   map[string][]byte // id → blob opaque
	next    int
	noKey   bool // true = simule un lab < 2.3 (pas d'endpoints /pepper /key → 404)
}

func newFakeLab() *fakeLab {
	p := make([]byte, 32)
	_, _ = rand.Read(p)
	return &fakeLab{pepper: base64.StdEncoding.EncodeToString(p), blobs: map[string][]byte{}}
}

func (f *fakeLab) handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		p := r.URL.Path
		switch {
		case p == "/api/espace/backup/pepper" && r.Method == http.MethodGet:
			if f.noKey {
				http.Error(w, `{"error":"unsupported"}`, http.StatusNotFound)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]string{"pepper": f.pepper})
		case p == "/api/espace/backup/key" && r.Method == http.MethodPut:
			if f.noKey {
				http.Error(w, `{"error":"unsupported"}`, http.StatusNotFound)
				return
			}
			b := make([]byte, r.ContentLength)
			_, _ = r.Body.Read(b)
			// lecture robuste (ContentLength peut manquer) :
			if len(b) == 0 {
				buf := make([]byte, 0)
				tmp := make([]byte, 4096)
				for {
					n, err := r.Body.Read(tmp)
					buf = append(buf, tmp[:n]...)
					if err != nil {
						break
					}
				}
				b = buf
			}
			f.wrapped = append([]byte(nil), b...)
			w.WriteHeader(http.StatusNoContent)
		case p == "/api/espace/backup/key" && r.Method == http.MethodGet:
			if f.noKey || f.wrapped == nil {
				http.Error(w, `{"error":"not found"}`, http.StatusNotFound)
				return
			}
			_, _ = w.Write(f.wrapped)
		case p == "/api/espace/backup" && r.Method == http.MethodPost:
			buf := make([]byte, 0)
			tmp := make([]byte, 4096)
			for {
				n, err := r.Body.Read(tmp)
				buf = append(buf, tmp[:n]...)
				if err != nil {
					break
				}
			}
			f.next++
			id := strconv.Itoa(f.next)
			f.blobs[id] = buf
			_ = json.NewEncoder(w).Encode(map[string]any{"id": f.next, "name": r.URL.Query().Get("name"), "size": len(buf)})
		case p == "/api/espace/backup" && r.Method == http.MethodGet:
			items := []map[string]any{}
			for id, b := range f.blobs {
				items = append(items, map[string]any{"id": id, "name": "reglages-" + id, "size": len(b)})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"keep": 10, "backups": items})
		case strings.HasPrefix(p, "/api/espace/backup/") && r.Method == http.MethodGet:
			id := strings.TrimPrefix(p, "/api/espace/backup/")
			b, ok := f.blobs[id]
			if !ok {
				http.Error(w, `{"error":"not found"}`, http.StatusNotFound)
				return
			}
			_, _ = w.Write(b)
		default:
			http.Error(w, `{"error":"bad"}`, http.StatusBadRequest)
		}
	})
}

// newCartoTestService monte un Service isolé (dossier temporaire) avec un PIN défini, une connexion
// WebDAV pointant sur le faux lab (secret injecté au trousseau), la sauvegarde lab active, une instance
// git et un dépôt local déclarés — assez pour une cartographie non triviale.
func newCartoTestService(t *testing.T, labURL, pin string) *Service {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("AppData", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("SITULAB_CONFIG_DIR", dir)
	s, err := New("test")
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err := s.SetPIN("", pin); err != nil {
		t.Fatalf("SetPIN: %v", err)
	}
	dek, err := s.sessionDEK()
	if err != nil {
		t.Fatalf("sessionDEK: %v", err)
	}
	defer zero(dek)
	kr, err := keyring.Load()
	if err != nil {
		t.Fatalf("keyring.Load: %v", err)
	}
	if err := kr.SetToken(dek, sftpKeyID("lab"), labURL, nil, "jeton-webdav-xyz"); err != nil {
		t.Fatalf("SetToken lab: %v", err)
	}
	cur, _ := config.Load()
	cur.SFTPConns = []config.SFTPConn{{Name: "lab", Host: labURL, User: "lig", Auth: "password", Proto: "webdav", RootDir: "/"}}
	cur.Instances = []config.Instance{{Name: "atelier", URL: "https://git.apcom.app", Provider: "forgejo", Role: "atelier"}}
	cur.LocalRepos = []string{"C:/work/SituLab"}
	cur.SettingsBackup = &config.SettingsBackupCfg{Enabled: true, Conn: "lab"}
	if err := cur.Save(); err != nil {
		t.Fatalf("config.Save: %v", err)
	}
	return s
}

// TestLabCartoRoundTrip : le cœur du modèle 1.25.0. Dépose la clé enveloppée (PIN+poivre), pousse une
// cartographie scellée sous la BK, puis la récupère avec le PIN source → config appliquée + plan de
// reconnexion. Vérifie aussi les deux refus (mauvais PIN, clé absente) et que le blob ne porte AUCUN
// secret.
func TestLabCartoRoundTrip(t *testing.T) {
	lab := newFakeLab()
	srv := httptest.NewServer(lab.handler())
	defer srv.Close()

	const pin = "135790"
	s := newCartoTestService(t, srv.URL, pin)

	// Dépôt de la BK enveloppée (on tient le PIN).
	if err := s.uploadWrappedBackupKey(pin); err != nil {
		t.Fatalf("uploadWrappedBackupKey: %v", err)
	}
	if lab.wrapped == nil {
		t.Fatal("la BK enveloppée aurait dû être déposée sur le lab")
	}
	if cfg := s.SettingsBackupCfg(); !cfg.KeyUp {
		t.Fatal("KeyUp devrait être vrai après dépôt de la clé")
	}

	// Push de la cartographie.
	res, err := s.LabBackupPush("lab", "", true)
	if err != nil {
		t.Fatalf("LabBackupPush: %v", err)
	}
	if res.Skipped || res.ID == "" {
		t.Fatalf("push inattendu: %+v", res)
	}

	// Le blob stocké ne doit contenir AUCUN secret en clair (ni le jeton WebDAV, ni rien de lisible).
	blob := lab.blobs[res.ID]
	if len(blob) == 0 {
		t.Fatal("blob vide côté lab")
	}
	if strings.Contains(string(blob), "jeton-webdav-xyz") || strings.Contains(string(blob), "atelier") {
		t.Fatal("le blob ne doit rien exposer en clair (il est scellé)")
	}

	// Récupération avec le bon PIN → plan de reconnexion.
	plan, err := s.LabBackupRestore("lab", res.ID, pin)
	if err != nil {
		t.Fatalf("LabBackupRestore: %v", err)
	}
	var gotGit, gotRepo bool
	for _, it := range plan.Reconnect {
		if it.Kind == "git" && it.Name == "atelier" {
			gotGit = true
		}
	}
	for _, rp := range plan.Repos {
		if rp.Path == "C:/work/SituLab" {
			gotRepo = true
		}
	}
	if !gotGit {
		t.Fatalf("l'instance git « atelier » devrait figurer parmi les connexions à recoller : %+v", plan.Reconnect)
	}
	if !gotRepo {
		t.Fatalf("le dépôt local devrait figurer dans le plan de re-clone : %+v", plan.Repos)
	}
	// La connexion WebDAV d'amorce (« lab »), qui A son secret, ne doit PAS être proposée à la reconnexion.
	for _, it := range plan.Reconnect {
		if it.Kind == "sftp" && it.Name == "lab" {
			t.Fatal("la connexion lab d'amorce (secret présent) ne doit pas être listée à reconnecter")
		}
	}

	// Mauvais PIN → refus net.
	if _, err := s.LabBackupRestore("lab", res.ID, "000000"); err == nil {
		t.Fatal("un PIN source incorrect doit faire échouer la récupération")
	}

	// Clé de récupération absente → message explicite.
	lab.mu.Lock()
	lab.wrapped = nil
	lab.mu.Unlock()
	if _, err := s.LabBackupRestore("lab", res.ID, pin); err == nil {
		t.Fatal("sans clé enveloppée sur le lab, la récupération doit échouer")
	}
}

// TestLabCartoKeyUnsupported : contre un lab < 2.3 (pas d'endpoints /pepper /key), le dépôt de la clé
// enveloppée échoue proprement (pas de panique) et la récupération refuse clairement.
func TestLabCartoKeyUnsupported(t *testing.T) {
	lab := newFakeLab()
	lab.noKey = true
	srv := httptest.NewServer(lab.handler())
	defer srv.Close()

	const pin = "246802"
	s := newCartoTestService(t, srv.URL, pin)

	// Le push de cartographie fonctionne quand même (POST /backup existe).
	res, err := s.LabBackupPush("lab", "", true)
	if err != nil {
		t.Fatalf("LabBackupPush: %v", err)
	}
	// Mais récupérer échoue : pas de poivre/clé.
	if _, err := s.LabBackupRestore("lab", res.ID, pin); err == nil {
		t.Fatal("sans endpoints /pepper /key, la récupération doit refuser")
	}
}

// TestBackupKeyStable : la BK est générée une fois et reste stable (mêmes octets aux appels suivants).
func TestBackupKeyStable(t *testing.T) {
	lab := newFakeLab()
	srv := httptest.NewServer(lab.handler())
	defer srv.Close()
	s := newCartoTestService(t, srv.URL, "112358")
	dek, err := s.sessionDEK()
	if err != nil {
		t.Fatalf("sessionDEK: %v", err)
	}
	defer zero(dek)
	a, err := s.backupKeyHex(dek)
	if err != nil {
		t.Fatalf("backupKeyHex: %v", err)
	}
	b, err := s.backupKeyHex(dek)
	if err != nil {
		t.Fatalf("backupKeyHex 2: %v", err)
	}
	if a != b {
		t.Fatal("la clé de backup doit être stable entre deux appels")
	}
	if len(a) != 64 {
		t.Fatalf("BK hex attendue sur 64 caractères (32 octets), got %d", len(a))
	}
}
