// SPDX-License-Identifier: GPL-3.0-or-later
//go:build windows

package media

import (
	"fmt"
	"golang.org/x/sys/windows"
	"os/exec"
	"path/filepath"
	"syscall"
)

type winLib struct {
	path string
	dll  *syscall.DLL
}

func OpenLibrary(names ...string) (LibraryHandle, error) {
	var lastErr error
	for _, p := range SearchDLLPaths(names...) {
		if filepath.IsAbs(p) {
			h, err := windows.LoadLibraryEx(p, 0, windows.LOAD_LIBRARY_SEARCH_DLL_LOAD_DIR|windows.LOAD_LIBRARY_SEARCH_DEFAULT_DIRS)
			if err == nil {
				return &winLib{path: p, dll: &syscall.DLL{Name: p, Handle: syscall.Handle(h)}}, nil
			}
			lastErr = err
			continue
		}
		dll, err := syscall.LoadDLL(p)
		if err == nil {
			return &winLib{path: p, dll: dll}, nil
		}
		lastErr = err
	}
	return nil, fmt.Errorf("failed to load library %v: %w", names, lastErr)
}

func (w *winLib) Path() string { return w.path }

func (w *winLib) Sym(name string) (uintptr, error) {
	proc, err := w.dll.FindProc(name)
	if err != nil {
		return 0, err
	}
	return proc.Addr(), nil
}

func (w *winLib) Close() error {
	return w.dll.Release()
}

func hideProcess(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true} }
