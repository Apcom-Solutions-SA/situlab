// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

//go:build !windows

package core

import (
	"os/exec"
	"strconv"
	"strings"
)

// systemProcs liste les processus du poste (ps, présent sur Linux et macOS).
func systemProcs() ([]procInfo, error) {
	b, err := exec.Command("ps", "-axo", "pid=,ppid=,command=").Output()
	if err != nil {
		return nil, err
	}
	var out []procInfo
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Fields(line)
		if len(f) < 3 {
			continue
		}
		pid, e1 := strconv.Atoi(f[0])
		ppid, e2 := strconv.Atoi(f[1])
		if e1 == nil && e2 == nil {
			out = append(out, procInfo{pid: pid, ppid: ppid, path: strings.Join(f[2:], " ")})
		}
	}
	return out, nil
}
