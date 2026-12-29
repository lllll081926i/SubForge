// SPDX-License-Identifier: GPL-3.0-or-later
// Package media provides zero-CGO dynamic bindings (purego/Windows DLL) for
// libass, FFmpeg, and pure-Go PCM/FFT audio waveform & spectrogram analysis.
package media

import (
	"os"
	"path/filepath"
)

// SearchDLLPaths returns candidate paths for a native library in priority order:
// 1) <exe>/csri/<name>  2) <exe>/libs/<name>  3) ./csri/<name>  4) ./libs/<name>  5) <name>.
func SearchDLLPaths(names ...string) []string {
	var out []string
	if exe, err := os.Executable(); err == nil {
		base := filepath.Dir(exe)
		for _, sub := range []string{"csri", "libs"} {
			dir := filepath.Join(base, sub)
			for _, n := range names {
				out = append(out, filepath.Join(dir, n))
			}
		}
	}
	for _, sub := range []string{"csri", "libs"} {
		for _, n := range names {
			out = append(out, filepath.Join(sub, n))
		}
	}
	out = append(out, names...)
	return out
}

// LibraryHandle abstracts a dynamically loaded shared library without CGO.
type LibraryHandle interface {
	Path() string
	Sym(name string) (uintptr, error)
	Close() error
}
