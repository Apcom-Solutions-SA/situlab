// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

package gitx

import (
	"errors"
	"strings"
)

// RefMeta : métadonnées d'une référence résolue (pour l'enregistrement d'une version de maquette, 1.22.14).
type RefMeta struct {
	SHA         string // SHA complet du commit visé (tag déréférencé en commit)
	Short12     string // SHA court à 12 hexadécimaux
	IsTag       string // nom du tag si la réf EST un tag (sinon vide)
	Subject     string // sujet du commit (1re ligne)
	Author      string // nom de l'auteur
	CommittedAt string // date de commit, ISO-8601 (%cI)
	IsHead      bool   // la réf pointe-t-elle sur le même commit que HEAD ?
}

// RefInfo résout une référence (branche, tag ou commit) d'un dépôt local en ses métadonnées. Lecture
// seule : n'altère ni la branche courante ni l'index.
func RefInfo(dir, ref string) (RefMeta, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		ref = "HEAD"
	}
	var m RefMeta

	sha, err := run(dir, LocalTimeout, "rev-parse", "--verify", ref+"^{commit}")
	if err != nil {
		return m, errors.New("référence git introuvable : " + ref)
	}
	m.SHA = strings.TrimSpace(sha)
	if len(m.SHA) >= 12 {
		m.Short12 = m.SHA[:12]
	} else {
		m.Short12 = m.SHA
	}

	// Est-ce un tag ? (présence de refs/tags/<ref>)
	if _, err := run(dir, LocalTimeout, "rev-parse", "--verify", "--quiet", "refs/tags/"+ref+"^{commit}"); err == nil {
		m.IsTag = ref
	}

	// Métadonnées de commit : sujet, auteur, date ISO-8601.
	if out, err := run(dir, LocalTimeout, "log", "-1", "--pretty=format:%s\x1f%an\x1f%cI", m.SHA); err == nil {
		parts := strings.Split(strings.TrimRight(out, "\n"), "\x1f")
		if len(parts) == 3 {
			m.Subject, m.Author, m.CommittedAt = parts[0], parts[1], parts[2]
		}
	}

	// La réf pointe-t-elle sur HEAD ?
	if head, err := run(dir, LocalTimeout, "rev-parse", "--verify", "HEAD"); err == nil {
		m.IsHead = strings.TrimSpace(head) == m.SHA
	}
	return m, nil
}
