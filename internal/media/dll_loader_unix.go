// SPDX-License-Identifier: GPL-3.0-or-later
//go:build !windows

package media

import (
	"fmt"
	"os/exec"

	"github.com/ebitengine/purego"
)

type unixLib struct {
	path   string
	handle uintptr
}

func OpenLibrary(names ...string) (LibraryHandle, error) {
	var lastErr error
	for _, p := range SearchDLLPaths(names...) {
		h, err := purego.Dlopen(p, purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err == nil {
			return &unixLib{path: p, handle: h}, nil
		}
		lastErr = err
	}
	return nil, fmt.Errorf("failed to load library %v: %w", names, lastErr)
}

func (u *unixLib) Path() string { return u.path }

func (u *unixLib) Sym(name string) (uintptr, error) {
	return purego.Dlsym(u.handle, name)
}

func (u *unixLib) Close() error {
	return purego.Dlclose(u.handle)
}

func hideProcess(cmd *exec.Cmd) {}
