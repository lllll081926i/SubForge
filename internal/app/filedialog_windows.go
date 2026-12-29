// SPDX-License-Identifier: GPL-3.0-or-later
//go:build windows

package app

import (
	"errors"
	"golang.org/x/sys/windows"
	"path/filepath"
	"strings"
	"syscall"
	"unicode/utf16"
	"unsafe"
)

var (
	modComdlg32       = syscall.NewLazyDLL("comdlg32.dll")
	procGetOpenFileW  = modComdlg32.NewProc("GetOpenFileNameW")
	procGetSaveFileW  = modComdlg32.NewProc("GetSaveFileNameW")
	procCommDlgExtErr = modComdlg32.NewProc("CommDlgExtendedError")
)

const (
	ofnOverwritePrompt = 0x00000002
	ofnNoChangeDir     = 0x00000008
	ofnPathMustExist   = 0x00000800
	ofnFileMustExist   = 0x00001000
	ofnExplorer        = 0x00080000
)

// openFileNameW matches the Win32 OPENFILENAMEW struct on amd64/386/arm64.
type openFileNameW struct {
	lStructSize       uint32
	hwndOwner         uintptr
	hInstance         uintptr
	lpstrFilter       *uint16
	lpstrCustomFilter *uint16
	nMaxCustFilter    uint32
	nFilterIndex      uint32
	lpstrFile         *uint16
	nMaxFile          uint32
	lpstrFileTitle    *uint16
	nMaxFileTitle     uint32
	lpstrInitialDir   *uint16
	lpstrTitle        *uint16
	flags             uint32
	nFileOffset       uint16
	nFileExtension    uint16
	lpstrDefExt       *uint16
	lCustData         uintptr
	lpfnHook          uintptr
	lpTemplateName    *uint16
	pvReserved        unsafe.Pointer
	dwReserved        uint32
	flagsEx           uint32
}

func buildWinFilterUTF16(filters []FileFilter) []uint16 {
	var out []uint16
	for _, f := range filters {
		name := f.Name
		pat := f.Pattern
		if pat == "" {
			pat = "*.*"
		}
		out = append(out, utf16.Encode([]rune(name))...)
		out = append(out, 0)
		out = append(out, utf16.Encode([]rune(pat))...)
		out = append(out, 0)
	}
	if len(out) == 0 {
		out = append(out, utf16.Encode([]rune("All Files (*.*)"))...)
		out = append(out, 0)
		out = append(out, utf16.Encode([]rune("*.*"))...)
		out = append(out, 0)
	}
	out = append(out, 0)
	return out
}

func OpenFileDialog(title string, filters []FileFilter) (string, error) {
	return runWinFileDialog(false, title, "", "", filters)
}

func SaveFileDialog(title, defaultName, defaultExt string, filters []FileFilter) (string, error) {
	return runWinFileDialog(true, title, defaultName, defaultExt, filters)
}

func runWinFileDialog(save bool, title, defaultName, defaultExt string, filters []FileFilter) (string, error) {
	buf := make([]uint16, 4096)
	if defaultName != "" {
		enc := utf16.Encode([]rune(filepath.Base(defaultName)))
		copy(buf, enc)
	}
	filterUTF16 := buildWinFilterUTF16(filters)
	titlePtr, _ := syscall.UTF16PtrFromString(title)

	var defExtPtr *uint16
	if defaultExt != "" {
		defExtPtr, _ = syscall.UTF16PtrFromString(strings.TrimPrefix(defaultExt, "."))
	}
	var initDirPtr *uint16
	if dir := filepath.Dir(defaultName); dir != "" && dir != "." {
		initDirPtr, _ = syscall.UTF16PtrFromString(dir)
	}

	ofn := openFileNameW{
		lStructSize:     uint32(unsafe.Sizeof(openFileNameW{})),
		lpstrFilter:     &filterUTF16[0],
		nFilterIndex:    1,
		lpstrFile:       &buf[0],
		nMaxFile:        uint32(len(buf)),
		lpstrInitialDir: initDirPtr,
		lpstrTitle:      titlePtr,
		lpstrDefExt:     defExtPtr,
		flags:           ofnExplorer | ofnNoChangeDir | ofnPathMustExist,
	}
	var r1 uintptr
	if save {
		ofn.flags |= ofnOverwritePrompt
		r1, _, _ = procGetSaveFileW.Call(uintptr(unsafe.Pointer(&ofn)))
	} else {
		ofn.flags |= ofnFileMustExist
		r1, _, _ = procGetOpenFileW.Call(uintptr(unsafe.Pointer(&ofn)))
	}
	if r1 == 0 {
		extErr, _, _ := procCommDlgExtErr.Call()
		if extErr == 0 {
			return "", ErrDialogCancelled
		}
		return "", errors.New("Windows 文件对话框调用失败")
	}
	return syscall.UTF16ToString(buf), nil
}

func ConfirmProjectChange(s *Store) bool {
	text, _ := syscall.UTF16PtrFromString("保存对「" + s.ProjectTitle.Peek() + "」的修改吗？")
	title, _ := syscall.UTF16PtrFromString("SubForge · 未保存的修改")
	answer, err := windows.MessageBox(0, text, title, windows.MB_YESNOCANCEL|windows.MB_ICONQUESTION|windows.MB_DEFBUTTON3)
	if err != nil {
		return false
	}
	switch answer {
	case 6:
		return s.SaveFromUI(false)
	case 7:
		return true
	}
	return false
}
