// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

package core

import (
	"errors"
	"regexp"
	"strings"
)

// Versions de maquette (contrat T5, 1.22.14) : pour une version publiée d'un projet git-lié, SituLab
// dépose l'arborescence du commit dans <home>/<slug>/.versions/<ref>/ puis l'enregistre auprès de
// lab.apcom. Ce fichier porte le calcul du <ref> ; le dépôt + l'enregistrement HTTP suivent.

var (
	reRefInvalid = regexp.MustCompile(`[^A-Za-z0-9._-]+`)
	reRefEdges   = regexp.MustCompile(`^[._-]+|[._-]+$`)
)

// versionRef calcule le <ref> du contrat : nom de tag « sluggifié » quand la réf est un tag, sinon le
// SHA court à 12 hexadécimaux. Le résultat respecte le motif [A-Za-z0-9._-]{1,64} (= nom du dossier).
func versionRef(tag, short12 string) (string, error) {
	if t := strings.TrimSpace(tag); t != "" {
		s := slugTag(t)
		if s == "" {
			return "", errors.New("nom de tag non convertible en identifiant de version")
		}
		return s, nil
	}
	s := strings.ToLower(strings.TrimSpace(short12))
	if s == "" {
		return "", errors.New("SHA court indisponible pour cette référence")
	}
	if len(s) > 64 {
		s = s[:64]
	}
	return s, nil
}

// slugTag transforme un nom de tag en identifiant de version : seuls [A-Za-z0-9._-] sont gardés, les
// suites interdites deviennent un tiret, les bords sont nettoyés, et le tout est borné à 64 caractères.
func slugTag(tag string) string {
	s := reRefInvalid.ReplaceAllString(strings.TrimSpace(tag), "-")
	s = reRefEdges.ReplaceAllString(s, "")
	if len(s) > 64 {
		s = s[:64]
		s = reRefEdges.ReplaceAllString(s, "")
	}
	return s
}
