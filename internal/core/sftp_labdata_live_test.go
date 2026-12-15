// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

package core

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"testing"
)

// TestLabdataLiveRoundTrip exerce le CONTRAT FILAIRE réel contre un backend lab de test (fixture locale),
// via les MÊMES fonctions et constructeurs de chemins que le Service (labdataDo, labdataAppBase, forme
// /collections/<coll>/records[/<id>]). Désactivé par défaut (pas de dépendance réseau en CI unitaire) :
//
//	LABDATA_LIVE=1 [LABDATA_BASE=… LABDATA_USER=… LABDATA_PASS=… LABDATA_SLUG=… LABDATA_COLL=…] \
//	  go test ./internal/core/ -run TestLabdataLiveRoundTrip -v
//
// Déroule health → list → create → get → update → list(sort=-created) → delete et nettoie derrière lui.
func TestLabdataLiveRoundTrip(t *testing.T) {
	if os.Getenv("LABDATA_LIVE") != "1" {
		t.Skip("LABDATA_LIVE != 1 : test d'intégration live désactivé")
	}
	base := envOr("LABDATA_BASE", "http://localhost:8099")
	user := envOr("LABDATA_USER", "labdata-test")
	pass := envOr("LABDATA_PASS", "LabdataTest-2026")
	slug := envOr("LABDATA_SLUG", "atelier-labdata")
	coll := envOr("LABDATA_COLL", "taches")

	app := labdataAppBase(slug)
	recs := app + "/collections/" + url.PathEscape(coll) + "/records"
	recOf := func(id string) string { return recs + "/" + url.PathEscape(id) }

	// (1) health — corps PocketBase natif {"message":"API is healthy.", …}
	var health json.RawMessage
	if nf, err := labdataDo(http.MethodGet, base, user, pass, app+"/health", nil, &health); err != nil || nf {
		t.Fatalf("health : err=%v nf=%v", err, nf)
	}
	t.Logf("health = %s", health)

	// (2) list initial — page PocketBase {page,perPage,totalItems,totalPages,items[]}
	type page struct {
		Page       int               `json:"page"`
		PerPage    int               `json:"perPage"`
		TotalItems int               `json:"totalItems"`
		TotalPages int               `json:"totalPages"`
		Items      []json.RawMessage `json:"items"`
	}
	var before page
	if _, err := labdataDo(http.MethodGet, base, user, pass, recs, nil, &before); err != nil {
		t.Fatalf("list initial : %v", err)
	}
	t.Logf("list initial : %d enregistrement(s)", before.TotalItems)

	// (3) create — body = objet JSON validé (comme LabdataCreate). create renvoie 200 (PocketBase natif).
	body, err := labdataJSONObject(`{"titre":"intégration SituLab v1.24","fait":false}`)
	if err != nil {
		t.Fatalf("validation body : %v", err)
	}
	var created json.RawMessage
	if _, err := labdataDo(http.MethodPost, base, user, pass, recs, body, &created); err != nil {
		t.Fatalf("create : %v", err)
	}
	id := labdataRecordID(created)
	if id == "" {
		t.Fatalf("create : pas d'id dans la réponse : %s", created)
	}
	t.Logf("create : id=%s", id)

	// (4) get — l'enregistrement créé, champs conformes
	var got map[string]any
	if _, err := labdataDo(http.MethodGet, base, user, pass, recOf(id), nil, &got); err != nil {
		t.Fatalf("get : %v", err)
	}
	if got["titre"] != "intégration SituLab v1.24" || got["fait"] != false {
		t.Fatalf("get : champs inattendus : %v", got)
	}

	// (5) update (PATCH) — modifie un champ, vérifie le reflet
	patch, _ := labdataJSONObject(`{"fait":true}`)
	var updated map[string]any
	if _, err := labdataDo(http.MethodPatch, base, user, pass, recOf(id), patch, &updated); err != nil {
		t.Fatalf("update : %v", err)
	}
	if updated["fait"] != true {
		t.Fatalf("update : champ non reflété : %v", updated)
	}

	// (6) list sort=-created — l'autodate created permet le tri ; notre création doit être en tête
	var sorted page
	if _, err := labdataDo(http.MethodGet, base, user, pass, recs+"?"+url.Values{"sort": {"-created"}}.Encode(), nil, &sorted); err != nil {
		t.Fatalf("list sort=-created : %v", err)
	}
	if sorted.TotalItems != before.TotalItems+1 {
		t.Fatalf("list : total attendu %d, obtenu %d", before.TotalItems+1, sorted.TotalItems)
	}
	if len(sorted.Items) == 0 || labdataRecordID(sorted.Items[0]) != id {
		t.Fatalf("sort=-created : la création devrait être en tête ; tête=%s attendu=%s", func() string {
			if len(sorted.Items) > 0 {
				return labdataRecordID(sorted.Items[0])
			}
			return "(vide)"
		}(), id)
	}

	// (7) delete — nettoyage ; 200/204 acceptés
	if _, err := labdataDo(http.MethodDelete, base, user, pass, recOf(id), nil, nil); err != nil {
		t.Fatalf("delete : %v", err)
	}
	// get après delete → 404
	if nf, err := labdataDo(http.MethodGet, base, user, pass, recOf(id), nil, nil); err == nil || !nf {
		t.Fatalf("get après delete devrait donner 404/notFound : nf=%v err=%v", nf, err)
	}
	t.Logf("round-trip complet OK (création %s créée, modifiée, triée, supprimée)", id)
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}
