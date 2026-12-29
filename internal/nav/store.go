// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

package nav

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

// Règle du dialogue, réglée par l'utilisateur.
const (
	PolicyAlways   = "toujours"
	PolicyUnlocked = "deverrouille"
	PolicyNever    = "jamais"
)

const (
	storeFile   = "nav.json"
	maxBrowsers = 20
)

// Browser est un navigateur appairé. Aucun champ n'est secret.
type Browser struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Browser   string    `json:"browser"`
	Version   string    `json:"browser_version,omitempty"`
	Extension string    `json:"extension,omitempty"`
	Key       string    `json:"key"`
	PairedAt  time.Time `json:"paired_at"`
	LastLink  time.Time `json:"last_link,omitzero"`
	LastUsed  time.Time `json:"last_used,omitzero"`
}

type storeData struct {
	Policy   string    `json:"policy"`
	Browsers []Browser `json:"browsers"`
	Sig      string    `json:"sig"`
}

// store garde la règle et les navigateurs appairés dans nav.json, à part de config.json : une version plus
// ancienne de SituLab, qui réécrit config.json, ne peut ni les perdre ni en fausser la signature.
//
// La règle et les clés sont signées par la clé d'appareil. Un fichier modifié hors de SituLab ne peut donc
// ni ouvrir le dialogue en permanence, ni ajouter un navigateur sans PIN. Limite : un programme du même compte
// peut supprimer le fichier, ou remettre une ancienne copie signée.
type store struct {
	mu     sync.Mutex
	path   string
	device []byte
	data   storeData
}

func openStore(dir string, device []byte) (st *store, tampered bool) {
	st = &store{path: filepath.Join(dir, storeFile), device: device}
	st.data.Policy = PolicyUnlocked
	b, err := os.ReadFile(st.path)
	if err != nil {
		return st, !errors.Is(err, os.ErrNotExist)
	}
	var d storeData
	readable := json.Unmarshal(b, &d) == nil && validPolicy(d.Policy)
	if readable && len(device) > 0 && hmac.Equal([]byte(d.Sig), []byte(st.mac(d))) {
		st.data = d
		return st, false
	}
	if readable && d.Policy == PolicyNever {
		st.data.Policy = PolicyNever // le choix le plus strict reste acquis
	}
	return st, len(device) > 0 // sans clé d'appareil, le fichier n'est ni jugé ni réécrit
}

var errNoDevice = errors.New("la clé de ce poste est illisible : relancez SituLab")

func validPolicy(p string) bool {
	return p == PolicyAlways || p == PolicyUnlocked || p == PolicyNever
}

// mac couvre ce qui décide d'un accès : la règle, et chaque couple profil et clé.
func (st *store) mac(d storeData) string {
	pairs := make([][2]string, 0, len(d.Browsers))
	for _, b := range d.Browsers {
		pairs = append(pairs, [2]string{b.ID, b.Key})
	}
	sort.Slice(pairs, func(i, j int) bool { return pairs[i][0] < pairs[j][0] })
	text, _ := json.Marshal([]any{"situlab-nav", d.Policy, pairs})
	m := hmac.New(sha256.New, st.device)
	_, _ = m.Write(text)
	return hex.EncodeToString(m.Sum(nil))
}

// change applique une modification et l'enregistre. Si l'écriture échoue, rien ne change.
func (st *store) change(edit func(*storeData)) error {
	if len(st.device) == 0 {
		return errNoDevice
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	d := storeData{Policy: st.data.Policy, Browsers: append([]Browser(nil), st.data.Browsers...)}
	edit(&d)
	d.Sig = st.mac(d)
	b, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return err
	}
	if err := writePrivate(st.path, b); err != nil {
		return err
	}
	st.data = d
	return nil
}

func (st *store) policy() string {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.data.Policy
}

func (st *store) setPolicy(p string) error {
	return st.change(func(d *storeData) { d.Policy = p })
}

func (st *store) browsers() []Browser {
	st.mu.Lock()
	defer st.mu.Unlock()
	return append([]Browser(nil), st.data.Browsers...)
}

func (st *store) find(id string) (Browser, bool) {
	for _, b := range st.browsers() {
		if b.ID == id {
			return b, true
		}
	}
	return Browser{}, false
}

// put ajoute un navigateur, ou remplace celui de même profil. Au-delà de la borne, le plus anciennement
// relié s'efface.
func (st *store) put(b Browser) error {
	return st.change(func(d *storeData) {
		kept := d.Browsers[:0]
		for _, x := range d.Browsers {
			if x.ID != b.ID {
				kept = append(kept, x)
			}
		}
		for len(kept) >= maxBrowsers {
			old := 0
			for i := range kept {
				if kept[i].LastLink.Before(kept[old].LastLink) {
					old = i
				}
			}
			kept = append(kept[:old], kept[old+1:]...)
		}
		d.Browsers = append(kept, b)
	})
}

func (st *store) remove(id string) error {
	return st.change(func(d *storeData) {
		for i := range d.Browsers {
			if d.Browsers[i].ID == id {
				d.Browsers = append(d.Browsers[:i], d.Browsers[i+1:]...)
				return
			}
		}
	})
}

// touch met à jour les champs d'affichage d'un navigateur connu, au mieux.
func (st *store) touch(id string, edit func(*Browser)) {
	if _, ok := st.find(id); !ok {
		return
	}
	_ = st.change(func(d *storeData) {
		for i := range d.Browsers {
			if d.Browsers[i].ID == id {
				edit(&d.Browsers[i])
			}
		}
	})
}
