// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

package config

import (
	"bytes"
	"testing"
)

func TestSFTPConnDefaultsAndResolve(t *testing.T) {
	sc := SFTPConn{Name: "lab", Host: "vps", User: "ubuntu"}
	if sc.EffectivePort() != 22 {
		t.Errorf("port par défaut attendu 22, obtenu %d", sc.EffectivePort())
	}
	if sc.AuthMethod() != SFTPAuthPassword {
		t.Errorf("auth par défaut attendue password, obtenu %q", sc.AuthMethod())
	}
	if sc.EffectiveRoot() != "/" {
		t.Errorf("racine par défaut attendue /, obtenu %q", sc.EffectiveRoot())
	}
	sc.RootDir = "/var/www/lab"
	if got := sc.ResolveRemote("site/index.html"); got != "/var/www/lab/site/index.html" {
		t.Errorf("ResolveRemote relatif = %q", got)
	}
	// Un chemin absolu reste ancré à la racine du serveur (l'humain borne via RootDir).
	if got := sc.ResolveRemote("/autre/x"); got != "/autre/x" {
		t.Errorf("ResolveRemote absolu = %q", got)
	}
	// Pas d'échappement par « .. » au-delà de la racine.
	if got := sc.ResolveRemote("../../etc"); got != "/var/www/lab/etc" {
		t.Errorf("ResolveRemote .. = %q", got)
	}
}

func TestSFTPCRUD(t *testing.T) {
	c := &Config{}
	c.SFTPConns = append(c.SFTPConns, SFTPConn{Name: "lab", Host: "h1", User: "u", Default: true})
	c.SFTPConns = append(c.SFTPConns, SFTPConn{Name: "prod", Host: "h2", User: "u"})
	if c.ResolveSFTP("") == nil || c.ResolveSFTP("").Name != "lab" {
		t.Error("ResolveSFTP(\"\") devrait rendre le défaut (lab)")
	}
	if c.FindSFTP("PROD") == nil {
		t.Error("FindSFTP insensible à la casse attendu")
	}
	if !c.SetDefaultSFTP("prod") || !c.FindSFTP("prod").Default || c.FindSFTP("lab").Default {
		t.Error("SetDefaultSFTP devrait basculer le défaut sur prod")
	}
	real, ok := c.RemoveSFTP("prod")
	if !ok || real != "prod" {
		t.Errorf("RemoveSFTP a renvoyé (%q,%v)", real, ok)
	}
	// prod était défaut : lab doit être promu.
	if !c.FindSFTP("lab").Default {
		t.Error("après retrait du défaut, le restant doit être promu défaut")
	}
}

// TestSFTPCleanPathRootCollapse : socle du refus de suppression distante (core.SFTPDelete). Tout chemin
// vide, « . », « .. » ou fait de slashs doit se replier sur « / » — la valeur que SFTPDelete rejette,
// pour qu'aucune entrée tordue ne vise la racine du dépôt. Les chemins réels gardent leur forme POSIX.
func TestSFTPCleanPathRootCollapse(t *testing.T) {
	for _, in := range []string{"", "   ", "/", "//", "///", ".", "..", "/..", "../..", "\\", "/./", "/a/../"} {
		if got := SFTPCleanPath(in); got != "/" {
			t.Errorf("SFTPCleanPath(%q) = %q ; racine « / » attendue (garde-fou SFTPDelete)", in, got)
		}
	}
	cases := map[string]string{
		"site":              "/site",
		"/site/":            "/site",
		"site/index.html":   "/site/index.html",
		"a\\b\\c":           "/a/b/c",
		"/a/b/../c":         "/a/c",
		"  /resor/assets  ": "/resor/assets",
	}
	for in, want := range cases {
		if got := SFTPCleanPath(in); got != want {
			t.Errorf("SFTPCleanPath(%q) = %q ; attendu %q", in, got, want)
		}
	}
}

func TestSecurityDigestIncludesSFTP(t *testing.T) {
	base := &Config{SFTPConns: []SFTPConn{{Name: "lab", Host: "h", User: "u", HostKey: "SHA256:aaa"}}}
	changed := &Config{SFTPConns: []SFTPConn{{Name: "lab", Host: "h", User: "u", HostKey: "SHA256:bbb"}}}
	if bytes.Equal(base.SecurityDigest(), changed.SecurityDigest()) {
		t.Error("un changement d'empreinte de clé d'hôte doit changer le SecurityDigest (anti-MITM signé)")
	}
}
