// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

//go:build !windows

package main

// Hors Windows : pas de notion de « débordement » à forcer (macOS = barre de menus ; Linux = selon le
// bureau). No-op.
func promoteTrayIcon() {}
