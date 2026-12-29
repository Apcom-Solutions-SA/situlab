// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

//go:build !windows

package core

import "testing"

func lockForTest(*testing.T, string) func() { return func() {} }
