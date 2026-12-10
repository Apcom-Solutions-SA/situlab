// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

package core

import (
	"testing"
	"time"
)

// TestTrayPrefsDefaultsAndPersist : les préférences de l'utilitaire résident ont des défauts sûrs et se
// persistent dans config.json. En particulier, le scintillement est actif par défaut (Twinkle nil).
func TestTrayPrefsDefaultsAndPersist(t *testing.T) {
	s := newInTemp(t)
	if err := s.SetPIN("", "123456"); err != nil {
		t.Fatalf("SetPIN : %v", err)
	}

	if !s.TrayTwinkleEnabled() {
		t.Fatal("le scintillement devrait être actif par défaut (Twinkle nil)")
	}

	if err := s.SetTrayTwinkle(false); err != nil {
		t.Fatalf("SetTrayTwinkle(false) : %v", err)
	}
	if s.TrayTwinkleEnabled() {
		t.Fatal("le scintillement devrait être désactivé après SetTrayTwinkle(false)")
	}

	if err := s.SetTrayAutoStart(true); err != nil {
		t.Fatalf("SetTrayAutoStart : %v", err)
	}
	if err := s.SetTrayStartInTray(true); err != nil {
		t.Fatalf("SetTrayStartInTray : %v", err)
	}
	if err := s.SetTrayDisabled(true); err != nil {
		t.Fatalf("SetTrayDisabled : %v", err)
	}

	p := s.TrayPrefs()
	if !p.AutoStart || !p.StartInTray || !p.Disabled {
		t.Fatalf("préférences non persistées : %+v", p)
	}
	if p.Twinkle == nil || *p.Twinkle {
		t.Fatalf("préférence Twinkle non persistée : %v", p.Twinkle)
	}
}

// TestLockChangedCallback : le signal « état de session changé » est émis aux vraies transitions —
// ouverture (SetPIN), verrouillage (Lock), re-déverrouillage (Unlock). C'est ce qui pilote le picto.
func TestLockChangedCallback(t *testing.T) {
	s := newInTemp(t)
	ch := make(chan bool, 8)
	s.SetLockChanged(func(unlocked bool) { ch <- unlocked })

	expect := func(want bool, ctx string) {
		t.Helper()
		select {
		case got := <-ch:
			if got != want {
				t.Fatalf("%s : le callback a reçu %v, attendu %v", ctx, got, want)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("%s : aucun signal de changement d'état reçu", ctx)
		}
	}

	if err := s.SetPIN("", "123456"); err != nil {
		t.Fatalf("SetPIN : %v", err)
	}
	expect(true, "ouverture (SetPIN)")

	s.Lock()
	expect(false, "verrouillage (Lock)")

	if err := s.Unlock("123456"); err != nil {
		t.Fatalf("Unlock : %v", err)
	}
	expect(true, "re-déverrouillage (Unlock)")
}
