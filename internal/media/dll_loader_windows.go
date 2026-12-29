// SPDX-License-Identifier: GPL-3.0-or-later
//go:build windows

package media

import (
	"fmt"
	"syscall"
)

type winLib struct {
	path string
	dll  *syscall.DLL
}

func OpenLibrary(names ...string) (LibraryHandle, error) {
	var lastErr error
	for _, p := range SearchDLLPaths(names...) {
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
