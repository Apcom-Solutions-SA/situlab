// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

//go:build !windows && !darwin && !linux

package main

// Plateformes sans mécanisme d'autostart géré : no-op.
func applyAutoStart(bool) error { return nil }
