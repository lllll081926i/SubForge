// SPDX-License-Identifier: GPL-3.0-or-later
package fx

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/subforge/subforge/internal/ass"
)

func TestCollectAndExportFonts_AndUUEncode(t *testing.T) {
	encoded := EncodeASSFontBytes([]byte("SubForgeFontBytes!"))
	if len(encoded) == 0 {
		t.Fatalf("expected non-empty ASS UU-encoded lines")
	}

	doc := ass.SampleDocument()
	// Use a font family guaranteed present on Linux/Windows dev systems (DejaVu Sans / Arial / Microsoft YaHei)
	doc.Styles[0].Fontname = "DejaVu Sans"
	outDir := filepath.Join(t.TempDir(), "font_pack")
	rep, err := CollectAndExportFonts(doc, outDir, true)
	if err != nil {
		t.Fatalf("CollectAndExportFonts failed: %v", err)
	}
	if rep.ManifestPath == "" {
		t.Fatalf("expected manifest written")
	}
	if _, err := os.Stat(rep.ManifestPath); err != nil {
		t.Fatalf("manifest file missing: %v", err)
	}
	if len(rep.ExportedFiles) == 0 && len(rep.MissingFonts) == 0 {
		t.Fatalf("expected at least one font accounted for in usages")
	}
	if len(rep.ExportedFiles) > 0 && rep.EmbeddedCount == 0 {
		t.Fatalf("expected resolved font embedded into doc.Fonts when <= 8MB")
	}
}
