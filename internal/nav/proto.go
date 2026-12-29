// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

// Package nav est le dialogue de SituLab avec le navigateur (1.26), par l'extension SituLab pour Chromium.
//
// L'extension décide de ce qui est partagé, page par page. SituLab ouvre ou ferme le dialogue, appaire les
// navigateurs avec le PIN, et transmet aux agents. Rien ici n'agit dans une page.
//
//	extension <-> situlab.exe (hôte natif, host.go) <-> démon (hub.go, link.go) <-> CLI, MCP
//
// Le contrat est docs/PROTOCOLE.md du dépôt situlab-nav, version 1. Les noms de méthodes, de champs et de
// codes viennent de lui.
package nav

import (
	"encoding/json"
	"strings"
	"time"
	"unicode"
)

const (
	protocolVersion = 1

	// HostName est le nom de l'hôte natif déclaré à Chromium.
	HostName = "ch.apcom.situlab"
	// ExtensionID est l'extension SituLab, la seule admise.
	ExtensionID = "nhlfemdnijmaphadoaaamkeleoaipokg"

	originScheme = "chrome-extension://"
	origin       = originScheme + ExtensionID + "/"
)

// Bornes d'un canal de relais. La seconde est la limite de Chromium vers une extension.
const (
	MaxFromBrowser = 32 << 20
	MaxToBrowser   = 1 << 20
	MaxRelays      = 8
	// MaxPacket borne un paquet remis à un agent, enveloppe comprise.
	MaxPacket = MaxFromBrowser + 1<<20
)

const (
	methodHello   = "bonjour"
	methodProve   = "prouver"
	methodPair    = "appairer"
	methodShare   = "partage.deposer"
	methodJournal = "journal.ajouter"
	methodProject = "projet.resoudre"

	methodPage   = "page.obtenir"
	methodTabs   = "onglets.lister"
	methodCancel = "demande.annuler"

	eventState   = "etat"
	eventRevoked = "revoque"
)

// Codes d'erreur du protocole.
const (
	CodeRefused      = "refuse"
	CodeExpired      = "expire"
	CodeCancelled    = "annule"
	CodeLocked       = "verrouille"
	CodeForbidden    = "interdit"
	CodeNotPaired    = "non-appaire"
	CodeUnreachable  = "injoignable"
	CodeBadURL       = "adresse-invalide"
	CodeBadParams    = "parametres-invalides"
	CodeNoMethod     = "methode-inconnue"
	CodeBusy         = "trop-de-demandes"
	CodeLoad         = "chargement-impossible"
	CodePageChanged  = "page-changee"
	CodeFormInUse    = "saisie-en-cours"
	CodeDebugger     = "debogage-interrompu"
	CodeIncompatible = "protocole-incompatible"
	CodeInternal     = "interne"
)

var knownCodes = map[string]bool{
	CodeRefused: true, CodeExpired: true, CodeCancelled: true, CodeLocked: true, CodeForbidden: true,
	CodeNotPaired: true, CodeUnreachable: true, CodeBadURL: true, CodeBadParams: true, CodeNoMethod: true,
	CodeBusy: true, CodeLoad: true, CodePageChanged: true, CodeFormInUse: true, CodeDebugger: true,
	CodeIncompatible: true, CodeInternal: true,
}

// Délais. Ceux des requêtes vers l'extension viennent du protocole.
var (
	pageTimeout  = 240 * time.Second
	shortTimeout = 15 * time.Second
	helloTimeout = 30 * time.Second
	pairTimeout  = 125 * time.Second // l'extension renonce à 130 s
)

// Error est un échec du dialogue, avec son code stable.
type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *Error) Error() string { return e.Message }

func fail(code, message string) *Error { return &Error{Code: code, Message: message} }

// message est l'enveloppe commune aux requêtes, aux réponses et aux évènements.
type message struct {
	V      int             `json:"v"`
	ID     string          `json:"id,omitempty"`
	Method string          `json:"methode,omitempty"`
	Event  string          `json:"evenement,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
	OK     *bool           `json:"ok,omitempty"`
	Result json.RawMessage `json:"resultat,omitempty"`
	Err    *Error          `json:"erreur,omitempty"`
}

// parseMessage lit une enveloppe. Un message mal formé ou d'une autre version est ignoré (faux).
func parseMessage(b []byte) (message, bool) {
	var m message
	if json.Unmarshal(b, &m) != nil || m.V != protocolVersion || m.Event != "" || m.ID == "" || len(m.ID) > 100 {
		return m, false
	}
	return m, m.Method != "" || m.OK != nil
}

// clean rend un texte reçu affichable sur une ligne : sans caractère de contrôle ni inversion du sens de
// lecture, et borné.
func clean(s string, limit int) string {
	s = strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case !unicode.IsPrint(r):
			return -1
		}
		return r
	}, s)), " ")
	if r := []rune(s); len(r) > limit {
		return strings.TrimSpace(string(r[:limit]))
	}
	return s
}
