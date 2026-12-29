// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

package ipc

import (
	"encoding/json"
	"errors"
	"net"
	"sync"
	"time"
)

// Canal durable (1.26). Une opération déclarée dans ListenStreams garde la connexion pour elle : après
// l'accord du démon, les deux côtés échangent des messages librement, sans délai d'inactivité et avec leurs
// propres bornes. Les autres opérations gardent la requête et la réponse, bornées par maxFrame.

// Stream décrit une opération à canal durable.
type Stream struct {
	Slots  int // canaux simultanés
	MaxIn  int // taille maximale d'un message reçu par le démon
	MaxOut int // taille maximale d'un message envoyé par le démon
	Serve  func(Request, *Channel)

	mu   sync.Mutex
	used int
}

func (st *Stream) take() bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.used >= st.Slots {
		return false
	}
	st.used++
	return true
}

func (st *Stream) release() {
	st.mu.Lock()
	st.used--
	st.mu.Unlock()
}

// Channel échange des messages sur une connexion ouverte. Une seule goroutine lit ; plusieurs peuvent écrire.
type Channel struct {
	c             net.Conn
	maxIn, maxOut int
	wmu           sync.Mutex
}

// Read attend le message suivant. Une erreur signifie que l'autre côté est parti.
func (ch *Channel) Read() ([]byte, error) { return readFrameMax(ch.c, ch.maxIn) }

// Write envoie un message entier. Un envoi interrompu ferme le canal : la suite serait illisible.
func (ch *Channel) Write(b []byte) error {
	ch.wmu.Lock()
	defer ch.wmu.Unlock()
	_ = ch.c.SetWriteDeadline(time.Now().Add(writeTimeout))
	err := writeFrameMax(ch.c, b, ch.maxOut)
	if err != nil && !errors.Is(err, ErrFrameTooLarge) {
		_ = ch.c.Close()
	}
	return err
}

// Close coupe le canal ; un Read en attente se termine.
func (ch *Channel) Close() error { return ch.c.Close() }

func (s *Server) stream(c net.Conn, st *Stream, req Request) {
	answer := func(r Response) bool {
		b, _ := json.Marshal(r)
		_ = c.SetWriteDeadline(time.Now().Add(writeTimeout))
		return writeFrame(c, b) == nil
	}
	if !st.take() {
		answer(Response{Err: "trop de connexions simultanées pour cette opération", Kind: "generic"})
		return
	}
	defer st.release()
	_ = c.SetReadDeadline(time.Time{})
	if answer(Response{OK: true}) {
		st.Serve(req, &Channel{c: c, maxIn: st.MaxIn, maxOut: st.MaxOut})
	}
}

// Open lance une opération à canal durable. En cas de succès, la connexion du client devient le canal :
// fermer l'un ferme l'autre. maxIn et maxOut sont vus du client.
func (cl *Client) Open(req Request, maxIn, maxOut int) (*Channel, error) {
	resp, err := cl.Call(req)
	if err != nil {
		return nil, err
	}
	if !resp.OK {
		return nil, errors.New(resp.Err)
	}
	return &Channel{c: cl.c, maxIn: maxIn, maxOut: maxOut}, nil
}
