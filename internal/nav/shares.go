// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

package nav

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"crypto/rand"
	"encoding/hex"
)

// Bornes des partages reçus : le plus ancien part en premier.
const (
	maxShares     = 20
	maxShareBytes = 64 << 20
	shareTTL      = 24 * time.Hour
	imageDir      = "nav"
)

var idRe = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9-]{7,79}$")

func validID(s string) bool { return idRe.MatchString(s) }

func newID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

type share struct {
	packet   *Packet
	size     int
	browser  string
	received time.Time
	readers  []string
}

// ShareView décrit un partage reçu, sans son contenu.
type ShareView struct {
	ID       string    `json:"id"`
	URL      string    `json:"url"`
	Title    string    `json:"title"`
	Content  string    `json:"content"`
	Partial  string    `json:"partial,omitempty"`
	Image    bool      `json:"image"`
	Browser  string    `json:"browser"`
	Received time.Time `json:"received_at"`
	ReadBy   []string  `json:"read_by,omitempty"`
}

type imageFile struct {
	path string
	at   time.Time
}

// shelf garde les partages en mémoire. Seule une image demandée par la CLI touche le disque.
type shelf struct {
	mu    sync.Mutex
	dir   string
	list  []*share // du plus ancien au plus récent
	files map[string]imageFile
	timer *time.Timer
	now   func() time.Time
}

func newShelf(dir string) *shelf {
	return &shelf{
		dir: filepath.Join(dir, imageDir), files: map[string]imageFile{},
		now: func() time.Time { return time.Now().Round(0) }, // heure du poste : une mise en veille compte
	}
}

func (s *shelf) add(p *Packet, size int, browser string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.drop(func(x *share) bool { return x.packet.ID == p.ID }) // le même partage, renvoyé
	s.list = append(s.list, &share{packet: p, size: size, browser: browser, received: s.now()})
	s.sweep()
	s.later()
}

// later applique la borne de durée le moment venu, même si plus rien n'arrive. Vérifié chaque quart d'heure :
// une mise en veille suspend les minuteries.
func (s *shelf) later() {
	if s.timer != nil {
		return
	}
	s.timer = time.AfterFunc(15*time.Minute, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.timer = nil
		s.sweep()
		if len(s.list)+len(s.files) > 0 {
			s.later()
		}
	})
}

// sweep applique les trois bornes ; le partage qui vient d'arriver reste toujours.
func (s *shelf) sweep() {
	limit := s.now().Add(-shareTTL)
	s.drop(func(x *share) bool { return x.received.Before(limit) })
	total := 0
	for _, x := range s.list {
		total += x.size
	}
	for len(s.list) > 1 && (len(s.list) > maxShares || total > maxShareBytes) {
		first := s.list[0]
		total -= first.size
		s.drop(func(x *share) bool { return x == first })
	}
	for len(s.files) > 0 {
		oldest := ""
		for id, f := range s.files {
			if oldest == "" || f.at.Before(s.files[oldest].at) {
				oldest = id
			}
		}
		if len(s.files) <= maxShares && !s.files[oldest].at.Before(limit) {
			return
		}
		s.unlink(oldest)
	}
}

func (s *shelf) drop(match func(*share) bool) (n int) {
	kept := make([]*share, 0, len(s.list))
	for _, x := range s.list {
		if match(x) {
			s.unlink(x.packet.ID)
			n++
		} else {
			kept = append(kept, x)
		}
	}
	s.list = kept
	return n
}

func (s *shelf) unlink(id string) {
	if f, ok := s.files[id]; ok {
		_ = os.Remove(f.path)
		delete(s.files, id)
	}
}

func (s *shelf) views(limit int) []ShareView {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sweep()
	out := []ShareView{}
	for i := len(s.list) - 1; i >= 0 && (limit <= 0 || len(out) < limit); i-- {
		x := s.list[i]
		out = append(out, ShareView{
			ID: x.packet.ID, URL: x.packet.URL, Title: x.packet.Title, Content: x.packet.Content,
			Partial: x.packet.Partial, Image: x.packet.image != nil, Browser: x.browser,
			Received: x.received, ReadBy: append([]string(nil), x.readers...),
		})
	}
	return out
}

// read rend un partage entier et note qui l'a lu. « last » désigne le plus récent.
func (s *shelf) read(id, reader string) (*Packet, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sweep()
	for i := len(s.list) - 1; i >= 0; i-- {
		x := s.list[i]
		if id != "last" && x.packet.ID != id {
			continue
		}
		known := false
		for _, r := range x.readers {
			known = known || r == reader
		}
		if !known && len(x.readers) < 10 {
			x.readers = append(x.readers, reader)
		}
		return x.packet, true
	}
	return nil, false
}

func (s *shelf) remove(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.drop(func(x *share) bool { return id == "" || x.packet.ID == id }) > 0
}

func (s *shelf) count() int { return len(s.views(0)) }

// saveImage écrit l'image d'un paquet pour la CLI et rend son chemin. Le fichier part avec le partage, au
// bout de 24 heures ou au démarrage suivant.
func (s *shelf) saveImage(p *Packet) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	path := filepath.Join(s.dir, p.ID+p.image.ext)
	if f, ok := s.files[p.ID]; ok {
		if _, err := os.Stat(f.path); err == nil {
			return f.path, nil
		}
	}
	if err := writePrivate(path, p.image.bytes); err != nil {
		return "", err
	}
	s.files[p.ID] = imageFile{path: path, at: s.now()}
	s.sweep()
	s.later()
	return path, nil
}

// reset oublie tout et vide le dossier d'images, y compris ce qu'un arrêt brutal y aurait laissé.
func (s *shelf) reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.list, s.files = nil, map[string]imageFile{}
	if strings.HasSuffix(s.dir, imageDir) {
		_ = os.RemoveAll(s.dir)
	}
}
