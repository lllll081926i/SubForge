// SPDX-License-Identifier: GPL-3.0-or-later
package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ResolveAppDataDir determines the writable per-user configuration and autosave directory:
//  1. SUBFORGE_DATA_DIR environment variable (explicit override)
//  2. Isolated temp directory when running under `go test` (never pollutes workspace or user profile)
//  3. Portable mode if `portable.flag` sits beside the SubForge executable
//  4. Standard OS user config directory (`%APPDATA%\SubForge` on Windows, `~/.config/SubForge` on Linux/macOS)
func ResolveAppDataDir() string {
	if envDir := strings.TrimSpace(os.Getenv("SUBFORGE_DATA_DIR")); envDir != "" {
		_ = os.MkdirAll(envDir, 0o755)
		return envDir
	}
	if testing.Testing() {
		dir := filepath.Join(os.TempDir(), fmt.Sprintf("subforge-test-%d", os.Getpid()))
		_ = os.MkdirAll(dir, 0o755)
		return dir
	}
	if exe, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exe)
		if _, err := os.Stat(filepath.Join(exeDir, "portable.flag")); err == nil {
			portDir := filepath.Join(exeDir, "SubForgeData")
			if err := os.MkdirAll(portDir, 0o755); err == nil {
				return portDir
			}
		}
	}
	if cfgDir, err := os.UserConfigDir(); err == nil && cfgDir != "" {
		dir := filepath.Join(cfgDir, "SubForge")
		if err := os.MkdirAll(dir, 0o755); err == nil {
			return dir
		}
	}
	return "."
}
