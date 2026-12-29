// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

package nav

import (
	"regexp"
	"strings"
)

// Second filet de masquage. L'extension retire déjà les secrets avant l'envoi ; SituLab repasse les motifs
// les plus sûrs sur tout texte remis à un agent.

const maskMark = "[masqué]"

var maskRules = []struct {
	name string
	re   *regexp.Regexp
	with string // vide : la correspondance entière est masquée
}{
	{"clé privée", regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----[\s\S]*?(?:-----END [A-Z ]*PRIVATE KEY-----|$)`), ""},
	{"identifiants d'adresse", regexp.MustCompile(`(://)[^@/\s"'<>]+:[^@/\s"'<>]+@`), "$1" + maskMark + "@"},
	{"jeton", regexp.MustCompile(`\beyJ[\w-]{8,}\.[\w-]{8,}\.[\w-]*`), ""},
	{"jeton", regexp.MustCompile(`\b(?:gh[pousr]_[A-Za-z0-9]{20,}|github_pat_\w{20,}|glpat-[\w-]{16,}|sk-[\w-]{20,}|[sr]k_(?:live|test)_\w{10,}|xox[abprs]-[\w-]{10,}|AKIA[0-9A-Z]{16}|AIza[\w-]{30,})`), ""},
	{"autorisation", regexp.MustCompile(`(?i)\b(Bearer|Basic)\s+[A-Za-z0-9+/_.~=-]{12,}`), "$1 " + maskMark},
	{"champ sensible", regexp.MustCompile(`(?i)((?:[\w.-]*(?:passw(?:or)?d|passwd|mdp|secret|token|jeton|api[_-]?key|session[_-]?id|csrf|xsrf|cookie|credential|authorization)[\w.-]*|mots? de passe)["']?\s*[:=]\s*)("[^"\[]{4,}"|'[^'\[]{4,}'|[^\s&,;}"'<>\[]{4,})`), "$1" + maskMark},
}

// masker masque les textes d'un paquet et tient le compte de ce qu'il a retiré.
type masker struct {
	total int
	types map[string]int
}

func (m *masker) text(s string) string {
	for _, r := range maskRules {
		n := 0
		out := r.re.ReplaceAllStringFunc(s, func(hit string) string {
			n++
			if r.with == "" {
				return maskMark
			}
			return r.re.ReplaceAllString(hit, r.with)
		})
		if n == 0 {
			continue
		}
		s = out
		m.count(r.name, n)
	}
	return s
}

// clearHeaders : les en-têtes transmis tels quels, comme dans l'extension. La valeur de tout autre est masquée.
var clearHeaders = func() map[string]bool {
	out := map[string]bool{}
	for _, k := range strings.Fields(`accept accept-encoding accept-language access-control-allow-credentials
		access-control-allow-headers access-control-allow-methods access-control-allow-origin access-control-max-age
		age allow cache-control connection content-disposition content-encoding content-language content-length
		content-security-policy content-security-policy-report-only content-type cross-origin-embedder-policy
		cross-origin-opener-policy cross-origin-resource-policy date expires last-modified origin permissions-policy
		pragma referrer-policy retry-after server strict-transport-security transfer-encoding user-agent vary
		x-content-type-options x-frame-options x-powered-by`) {
		out[k] = true
	}
	return out
}()

func (m *masker) header(name, value string) string {
	if clearHeaders[strings.ToLower(strings.TrimSpace(name))] {
		return m.text(value)
	}
	if value == "" || strings.Contains(value, maskMark) {
		return value
	}
	m.count("en-tête", 1)
	return maskMark
}

func (m *masker) count(kind string, n int) {
	m.total += n
	if m.types == nil {
		m.types = map[string]int{}
	}
	m.types[kind] += n
}

func (m *masker) all(texts ...*string) {
	for _, t := range texts {
		if strings.TrimSpace(*t) != "" {
			*t = m.text(*t)
		}
	}
}
