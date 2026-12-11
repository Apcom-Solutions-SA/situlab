// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

package main

import (
	"encoding/base64"
	"strings"
	"time"

	"situlab/internal/core"

	wailsrt "github.com/wailsapp/wails/v2/pkg/runtime"
)

// --- Retours clients de maquette (1.22.16) — surface fenêtre ----------------------------------------
// Consulter/filtrer les retours d'un projet (lecture), prendre en charge / répondre / clore (écriture →
// politique PIN de la connexion, même porte que le dépôt WebDAV). La pastille du picto résident et la
// mini-vue lisent RetoursBadge (total « nouveau » sur tous les dépôts actifs = charge maquette en cours).

// RetoursDigest : projets porteurs de retours et compteurs par statut, pour une connexion (lecture).
func (a *App) RetoursDigest(conn string) (*core.RetoursDigest, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	return a.svc.RetoursDigest(conn)
}

// RetoursThreads : fils d'un projet, filtrables par statut et par date (since, ISO 8601). Lecture.
func (a *App) RetoursThreads(conn, slug, status, since string) (*core.RetoursThreads, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	return a.svc.RetoursThreads(conn, slug, status, since)
}

// RetourThread : un fil complet (par identifiant). Lecture.
func (a *App) RetourThread(conn, id string) (*core.RetourThread, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	return a.svc.RetourThread(conn, id)
}

// RetoursBadge : total agrégé des retours « nouveau »/ouverts sur toutes les connexions WebDAV (charge
// maquette). Alimente la pastille du picto, la mini-vue et l'en-tête de la vue Dépôt WebDAV. Lecture.
func (a *App) RetoursBadge() (*core.RetoursBadge, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	return a.svc.RetoursBadgeAll()
}

// RetourImageDataURL télécharge une capture d'un message et la renvoie en data URL (base64) prête à
// afficher dans la fenêtre (le secret ne quitte pas le cœur ; l'agent, lui, reçoit l'URL). Lecture.
func (a *App) RetourImageDataURL(conn, messageID string) (string, error) {
	if err := a.ready(); err != nil {
		return "", err
	}
	mime, data, err := a.svc.RetourImage(conn, messageID)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(mime) == "" {
		mime = "image/png"
	}
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data), nil
}

// RetourSetStatus change le statut d'un fil (prise en charge / résolution / abandon). Écriture → politique
// PIN de la connexion (sans PIN autonome / PIN / interdiction). FENÊTRE.
func (a *App) RetourSetStatus(conn, id, status, author, pin string) (*core.RetourThread, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	th, err := a.svc.RetourSetStatus(conn, id, status, author, pin)
	if err == nil {
		a.afterWrite()
		go a.refreshRetoursBadge() // le compteur « nouveau » a pu changer
	}
	return th, err
}

// RetourReply publie une réponse (commentaire dev) sur un fil, avec statut optionnel pour clore en
// répondant et version optionnelle (réf traitée, 1.22.18). Écriture → politique PIN de la connexion. FENÊTRE.
func (a *App) RetourReply(conn, id, body, status, author, version, pin string) (*core.RetourThread, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	th, err := a.svc.RetourReply(conn, id, body, status, author, version, pin)
	if err == nil {
		a.afterWrite()
		go a.refreshRetoursBadge()
	}
	return th, err
}

// WebDAVChain résout la chaîne « projet WebDAV → dépôt git → spoke référent » d'un projet (par slug),
// pour le lanceur d'agent (onglet WebDAV de « Dire bonjour »). Lecture.
func (a *App) WebDAVChain(conn, slug string) (*core.WebDAVChain, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	return a.svc.WebDAVChain(conn, slug)
}

// SetProjectSpoke désigne (ou retire, spoke vide) le spoke référent d'un projet (1.22.16). FENÊTRE
// uniquement (comme la désignation des spokes). Ferme la boucle projet WebDAV → dépôt git → spoke.
func (a *App) SetProjectSpoke(name, spoke string) error {
	if err := a.ready(); err != nil {
		return err
	}
	return a.svc.SetProjectSpoke(name, spoke)
}

// --- Pastille de retours « nouveau » (charge maquette) : picto résident + UI ------------------------

// refreshRetoursBadge recalcule le total agrégé des retours « nouveau » et le pousse vers le picto
// résident (pastille) ET la fenêtre (événement « retours:badge »). Best-effort, session déverrouillée
// seulement (sinon le secret des dépôts est indisponible). Jamais bloquant pour l'appelant.
func (a *App) refreshRetoursBadge() {
	if a.svc == nil || !a.svc.Unlocked() {
		return
	}
	b, err := a.svc.RetoursBadgeAll()
	if err != nil || b == nil {
		return
	}
	if a.ctx != nil {
		wailsrt.EventsEmit(a.ctx, "retours:badge", b)
	}
	if a.tray != nil {
		a.tray.setRetours(b.Nouveau)
	}
}

// retoursBadgeLoop rafraîchit périodiquement la pastille de retours tant que l'utilitaire vit (toutes les
// 5 minutes). Léger et best-effort : chaque tour n'interroge les serveurs que si la session est ouverte.
func (a *App) retoursBadgeLoop() {
	t := time.NewTicker(5 * time.Minute)
	defer t.Stop()
	for range t.C {
		a.refreshRetoursBadge()
	}
}
