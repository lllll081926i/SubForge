// SPDX-License-Identifier: GPL-3.0-or-later
package app

import "testing"

func TestExportProfilesPersistAndApply(t *testing.T) {
	s := NewStoreWithDataDir(t.TempDir())
	defer s.Close()
	s.BatchProfileName.Set("蓝光交付")
	s.BatchFmtASS.Set(false)
	s.BatchFmtSUP.Set(true)
	s.BatchRes4K.Set(true)
	if err := s.SaveExportProfile(); err != nil {
		t.Fatal(err)
	}
	if len(s.ExportProfiles.Peek()) != 1 {
		t.Fatalf("方案数量=%d", len(s.ExportProfiles.Peek()))
	}
	s.BatchFmtASS.Set(true)
	s.BatchFmtSUP.Set(false)
	s.BatchRes4K.Set(false)
	s.ApplyExportProfile(s.ExportProfiles.Peek()[0])
	if s.BatchFmtASS.Peek() || !s.BatchFmtSUP.Peek() || !s.BatchRes4K.Peek() {
		t.Fatal("方案没有恢复")
	}
	s.Close()
	s2 := NewStoreWithDataDir(s.DataDir)
	defer s2.Close()
	if len(s2.ExportProfiles.Peek()) != 1 || s2.ExportProfiles.Peek()[0].Name != "蓝光交付" {
		t.Fatal("方案没有持久化")
	}
}
