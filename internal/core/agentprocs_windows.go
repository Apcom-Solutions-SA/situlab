// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

//go:build windows

package core

import (
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// systemProcs liste les processus du poste. Le chemin complet et l'heure de création ne sont lus que pour
// les programmes qui peuvent être un agent.
func systemProcs() ([]procInfo, error) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err
	}
	defer func() { _ = windows.CloseHandle(snap) }()
	var e windows.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	if err := windows.Process32First(snap, &e); err != nil {
		return nil, err
	}
	var out []procInfo
	for {
		p := procInfo{pid: int(e.ProcessID), ppid: int(e.ParentProcessID), path: windows.UTF16ToString(e.ExeFile[:])}
		switch strings.ToLower(p.path) {
		case "claude.exe", "node.exe", "codex.exe", "gemini.exe", "copilot.exe":
			fillProc(&p)
		}
		out = append(out, p)
		if err := windows.Process32Next(snap, &e); err != nil {
			if err == windows.ERROR_NO_MORE_FILES {
				return out, nil
			}
			return nil, err
		}
	}
}

func fillProc(p *procInfo) {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(p.pid))
	if err != nil {
		return
	}
	defer func() { _ = windows.CloseHandle(h) }()
	buf := make([]uint16, 32768)
	n := uint32(len(buf))
	if windows.QueryFullProcessImageName(h, 0, &buf[0], &n) == nil {
		p.path = windows.UTF16ToString(buf[:n])
	}
	var created, exited, kernel, user windows.Filetime
	if windows.GetProcessTimes(h, &created, &exited, &kernel, &user) == nil {
		p.start = uint64(created.HighDateTime)<<32 | uint64(created.LowDateTime)
	}
}
