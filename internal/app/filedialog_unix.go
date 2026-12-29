// SPDX-License-Identifier: GPL-3.0-or-later
//go:build !windows

package app

import (
	"errors"
	"os"
	"os/exec"
	"strings"
)

func OpenFileDialog(title string, filters []FileFilter) (string, error) {
	if os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
		return "", errors.New("当前无图形桌面环境，请直接输入路径或拖放文件")
	}
	if zenity, err := exec.LookPath("zenity"); err == nil {
		args := []string{"--file-selection", "--title=" + title}
		for _, f := range filters {
			pat := strings.ReplaceAll(f.Pattern, ";", " ")
			args = append(args, "--file-filter="+f.Name+" | "+pat)
		}
		out, err := exec.Command(zenity, args...).Output()
		if err != nil {
			return "", ErrDialogCancelled
		}
		return strings.TrimSpace(string(out)), nil
	}
	if kdialog, err := exec.LookPath("kdialog"); err == nil {
		out, err := exec.Command(kdialog, "--getopenfilename", ".", "--title", title).Output()
		if err != nil {
			return "", ErrDialogCancelled
		}
		return strings.TrimSpace(string(out)), nil
	}
	return "", errors.New("未检测到系统文件选择器，请直接输入路径或拖放文件")
}

func SaveFileDialog(title, defaultName, defaultExt string, filters []FileFilter) (string, error) {
	if os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
		return "", errors.New("当前无图形桌面环境，请直接输入路径导出")
	}
	if zenity, err := exec.LookPath("zenity"); err == nil {
		args := []string{"--file-selection", "--save", "--confirm-overwrite", "--title=" + title}
		if defaultName != "" {
			args = append(args, "--filename="+defaultName)
		}
		for _, f := range filters {
			pat := strings.ReplaceAll(f.Pattern, ";", " ")
			args = append(args, "--file-filter="+f.Name+" | "+pat)
		}
		out, err := exec.Command(zenity, args...).Output()
		if err != nil {
			return "", ErrDialogCancelled
		}
		p := strings.TrimSpace(string(out))
		if p != "" && defaultExt != "" && !strings.HasSuffix(strings.ToLower(p), strings.ToLower(defaultExt)) {
			p += defaultExt
		}
		return p, nil
	}
	if kdialog, err := exec.LookPath("kdialog"); err == nil {
		out, err := exec.Command(kdialog, "--getsavefilename", defaultName, "--title", title).Output()
		if err != nil {
			return "", ErrDialogCancelled
		}
		return strings.TrimSpace(string(out)), nil
	}
	return "", errors.New("未检测到系统保存对话框，请直接输入导出路径")
}

func ConfirmProjectChange(s *Store) bool { return s.SaveFromUI(false) }
