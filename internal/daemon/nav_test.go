// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

package daemon

import (
	"encoding/json"
	"errors"
	"testing"

	"situlab/internal/nav"
)

// TestNavOpsNeverAskForPIN : une lecture du navigateur ne déverrouille rien et ne passe par aucune porte.
func TestNavOpsNeverAskForPIN(t *testing.T) {
	for _, op := range []string{OpNavStatus, OpNavTabs, OpNavShares, OpNavPage, OpNavShareRead, OpNavRelay} {
		if isWriteOp(op) {
			t.Errorf("%s est classée en écriture", op)
		}
	}
}

func TestNavArgsRoundTrip(t *testing.T) {
	tab := int64(7)
	raw, err := json.Marshal(Args{Intent: "voir", Nav: &NavArgs{PageQuery: nav.PageQuery{Tab: &tab, Full: true, Inline: true}, Agent: "Codex"}})
	if err != nil {
		t.Fatal(err)
	}
	var got Args
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got.Nav == nil || got.Nav.Tab == nil || *got.Nav.Tab != 7 || !got.Nav.Full || !got.Nav.Inline || got.Nav.Agent != "Codex" {
		t.Errorf("demande altérée : %s", raw)
	}
}

func TestNavErrorKind(t *testing.T) {
	if got := kindOf(errors.Join(&nav.Error{Code: nav.CodeRefused})); got != "nav:refuse" {
		t.Errorf("classement : %q", got)
	}
}
