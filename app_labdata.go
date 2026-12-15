// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

package main

import "situlab/internal/core"

// --- Passerelle DONNÉES médiée (lab.apcom 2.0, 1.24) — surface fenêtre -----------------------------
// Lire/écrire les données d'un projet « logiciel » À TRAVERS SituLab, qui porte la MÊME clé nominative
// WebDAV (mapping/version/retours/diffusion) — aucun nouveau secret, la clé ne quitte jamais le cœur.
// Lectures sans PIN ; écritures (create/update/delete) → politique PIN de la connexion (même porte que
// le dépôt WebDAV). agent.md (servi par lab à la racine du projet) reste la source de vérité, servie telle quelle.

// LabdataAgentDoc sert agent.md du projet (source de vérité : DATA_API, modèle, règles). Lecture.
func (a *App) LabdataAgentDoc(conn, slug string) (*core.LabdataAgentDoc, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	return a.svc.LabdataAgentDoc(conn, slug)
}

// LabdataHealth sonde le backend de données d'un projet logiciel (disponible / en démarrage). Lecture.
func (a *App) LabdataHealth(conn, slug string) (*core.LabdataHealth, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	return a.svc.LabdataHealth(conn, slug)
}

// LabdataList liste les enregistrements d'une collection (page PocketBase). Lecture.
func (a *App) LabdataList(conn, slug, coll string, page, perPage int, filter, sort string) (*core.LabdataRecordList, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	return a.svc.LabdataList(conn, slug, coll, page, perPage, filter, sort)
}

// LabdataGet récupère un enregistrement par identifiant. Lecture.
func (a *App) LabdataGet(conn, slug, coll, id string) (*core.LabdataRecord, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	return a.svc.LabdataGet(conn, slug, coll, id)
}

// LabdataCreate crée un enregistrement (data = objet JSON des champs). Écriture → politique PIN de la
// connexion. FENÊTRE.
func (a *App) LabdataCreate(conn, slug, coll, data, pin string) (*core.LabdataRecord, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	rec, err := a.svc.LabdataCreate(conn, slug, coll, data, pin)
	if err == nil {
		a.afterWrite()
	}
	return rec, err
}

// LabdataUpdate met à jour un enregistrement (data = champs à modifier). Écriture → politique PIN. FENÊTRE.
func (a *App) LabdataUpdate(conn, slug, coll, id, data, pin string) (*core.LabdataRecord, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	rec, err := a.svc.LabdataUpdate(conn, slug, coll, id, data, pin)
	if err == nil {
		a.afterWrite()
	}
	return rec, err
}

// LabdataDelete supprime un enregistrement par identifiant. Écriture → politique PIN. FENÊTRE.
func (a *App) LabdataDelete(conn, slug, coll, id, pin string) (*core.LabdataDelete, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	res, err := a.svc.LabdataDelete(conn, slug, coll, id, pin)
	if err == nil {
		a.afterWrite()
	}
	return res, err
}

// --- Companion lab 2.1 (1.24.1) : cadrage, boucle schéma, fichiers — surface fenêtre ---------------

// LabdataCapabilities lit le manifeste de capacités du projet (cadrage : collections, tiers, auth, limites,
// types). Lecture.
func (a *App) LabdataCapabilities(conn, slug string) (*core.LabdataCapabilities, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	return a.svc.LabdataCapabilities(conn, slug)
}

// LabdataSchemaStatus suit l'avancement d'une demande de changement de schéma. Lecture.
func (a *App) LabdataSchemaStatus(conn, slug, id string) (*core.LabdataSchemaRequest, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	return a.svc.LabdataSchemaStatus(conn, slug, id)
}

// LabdataFileGet récupère un fichier d'un champ fichier et l'écrit sur disque (out). Lecture.
func (a *App) LabdataFileGet(conn, slug, coll, id, filename, out string) (*core.LabdataFile, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	return a.svc.LabdataFileGet(conn, slug, coll, id, filename, out)
}

// LabdataSchemaRequest propose un changement de schéma (un humain approuve côté lab). Écriture → politique
// PIN. FENÊTRE.
func (a *App) LabdataSchemaRequest(conn, slug, data, pin string) (*core.LabdataSchemaRequest, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	sr, err := a.svc.LabdataSchemaRequest(conn, slug, data, pin)
	if err == nil {
		a.afterWrite()
	}
	return sr, err
}

// LabdataCreateFiles crée un enregistrement AVEC parts fichier (multipart). Écriture → politique PIN. FENÊTRE.
func (a *App) LabdataCreateFiles(conn, slug, coll, data string, files []core.LabdataFileArg, pin string) (*core.LabdataRecord, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	rec, err := a.svc.LabdataCreateWithFiles(conn, slug, coll, data, files, pin)
	if err == nil {
		a.afterWrite()
	}
	return rec, err
}

// LabdataUpdateFiles met à jour un enregistrement AVEC parts fichier (multipart). Écriture → politique PIN.
// FENÊTRE.
func (a *App) LabdataUpdateFiles(conn, slug, coll, id, data string, files []core.LabdataFileArg, pin string) (*core.LabdataRecord, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	rec, err := a.svc.LabdataUpdateWithFiles(conn, slug, coll, id, data, files, pin)
	if err == nil {
		a.afterWrite()
	}
	return rec, err
}
