// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

package config

import "testing"

func TestSelfExeRefusesTestBinary(t *testing.T) {
	if exe, err := SelfExe(); err == nil {
		t.Errorf("un programme de test doit être refusé, obtenu %s", exe)
	}
}
