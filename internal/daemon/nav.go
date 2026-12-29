// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

package daemon

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"

	"situlab/internal/ipc"
	"situlab/internal/nav"
)

// UseNav confie au démon le dialogue avec le navigateur. À appeler avant Serve.
func (d *Daemon) UseNav(h *nav.Hub) { d.nav = h }

var errNoNav = errors.New("le dialogue avec le navigateur n'est pas disponible ici")

// navStreams : les opérations qui tiennent la connexion. Une demande de page attend l'utilisateur, se retire
// si l'agent s'en va, et sa réponse peut dépasser la borne des autres opérations.
func (d *Daemon) navStreams() map[string]*ipc.Stream {
	if d.nav == nil {
		return nil
	}
	return map[string]*ipc.Stream{
		OpNavRelay: {Slots: nav.MaxRelays, MaxIn: nav.MaxFromBrowser, MaxOut: nav.MaxToBrowser,
			Serve: func(_ ipc.Request, ch *ipc.Channel) { d.nav.Serve(ch) }},
		OpNavPage:      {Slots: 8, MaxIn: 1 << 10, MaxOut: nav.MaxPacket, Serve: navReply(d.navPage)},
		OpNavShareRead: {Slots: 8, MaxIn: 1 << 10, MaxOut: nav.MaxPacket, Serve: navReply(d.navShare)},
	}
}

// navReply sert une demande : son contexte s'arrête quand le client part, et la réponse est un seul message.
func navReply(run func(context.Context, ipc.Request, Args) (*nav.Packet, error)) func(ipc.Request, *ipc.Channel) {
	return func(req ipc.Request, ch *ipc.Channel) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		go func() {
			_, _ = ch.Read() // le client n'envoie plus rien : toute fin de lecture est un départ
			cancel()
		}()
		var a Args
		var p *nav.Packet
		err := json.Unmarshal(req.Args, &a)
		if err == nil && a.Nav != nil {
			p, err = run(ctx, req, a)
		} else {
			err = errors.New("paramètres illisibles")
		}
		resp := ipc.Response{OK: err == nil}
		if err == nil {
			resp.Data, err = plainJSON(p)
		}
		if err != nil {
			resp = ipc.Response{Err: err.Error(), Kind: kindOf(err)}
		}
		b, err := plainJSON(resp)
		if err == nil {
			err = ch.Write(b)
		}
		if errors.Is(err, ipc.ErrFrameTooLarge) {
			b, _ = plainJSON(ipc.Response{Err: "page trop volumineuse pour être transmise", Kind: "nav:" + nav.CodeInternal})
			_ = ch.Write(b)
		}
	}
}

// plainJSON écrit du JSON sans échapper < > & : une page en est pleine, et la réponse en serait gonflée.
func plainJSON(v any) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	err := enc.Encode(v)
	return bytes.TrimSpace(b.Bytes()), err
}

func navCaller(req ipc.Request, a Args) nav.Caller {
	actor := req.Actor
	if actor == "" {
		actor = "cli"
	}
	return nav.Caller{Actor: actor, Agent: a.Nav.Agent, Project: a.Nav.Project, Reason: a.Intent}
}

// Le dialogue tient lui-même le journal : une ligne par demande et par lecture, complétée par l'extension.
func (d *Daemon) navPage(ctx context.Context, req ipc.Request, a Args) (*nav.Packet, error) {
	return d.nav.Page(ctx, navCaller(req, a), a.Nav.PageQuery)
}

func (d *Daemon) navShare(_ context.Context, req ipc.Request, a Args) (*nav.Packet, error) {
	return d.nav.ReadShare(a.Nav.Share, navCaller(req, a), a.Nav.Inline)
}

// navDispatch sert les opérations courtes.
func (d *Daemon) navDispatch(op string, a Args) (any, error) {
	if d.nav == nil {
		return nil, errNoNav
	}
	switch op {
	case OpNavStatus:
		return d.nav.Status(), nil
	case OpNavTabs:
		profile := ""
		if a.Nav != nil {
			profile = a.Nav.Profile
		}
		return d.nav.Tabs(profile)
	case OpNavShares:
		return d.nav.Shares(a.Limit)
	}
	return nil, errNoNav // opération à canal durable, appelée comme une requête simple
}
