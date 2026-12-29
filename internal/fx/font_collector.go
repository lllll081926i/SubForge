// SPDX-License-Identifier: GPL-3.0-or-later
package fx

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/subforge/subforge/internal/ass"
)

// FontCollectReport summarizes a Font Collector / Exporter / ASS [Fonts] embedding run.
type FontCollectReport struct {
	OutDir        string      `json:"out_dir"`
	ExportedFiles []string    `json:"exported_files"`
	EmbeddedCount int         `json:"embedded_count"`
	MissingFonts  []string    `json:"missing_fonts"`
	ManifestPath  string      `json:"manifest_path"`
	Usages        []FontUsage `json:"usages"`
}

// EncodeASSFontBytes encodes raw TTF/OTF/TTC font bytes into ASS [Fonts] 6-bit UU-encoded lines
// (exact SSA/ASS specification: 3 bytes -> 4 ASCII chars offset by +33, wrapped at 80 chars/line).
func EncodeASSFontBytes(data []byte) []string {
	if len(data) == 0 {
		return nil
	}
	var enc strings.Builder
	enc.Grow((len(data)*4)/3 + 8)
	i := 0
	for i+3 <= len(data) {
		v := uint32(data[i])<<16 | uint32(data[i+1])<<8 | uint32(data[i+2])
		enc.WriteByte(byte(((v >> 18) & 0x3F) + 33))
		enc.WriteByte(byte(((v >> 12) & 0x3F) + 33))
		enc.WriteByte(byte(((v >> 6) & 0x3F) + 33))
		enc.WriteByte(byte((v & 0x3F) + 33))
		i += 3
	}
	rem := len(data) - i
	if rem == 1 {
		v := uint32(data[i]) << 16
		enc.WriteByte(byte(((v >> 18) & 0x3F) + 33))
		enc.WriteByte(byte(((v >> 12) & 0x3F) + 33))
	} else if rem == 2 {
		v := uint32(data[i])<<16 | uint32(data[i+1])<<8
		enc.WriteByte(byte(((v >> 18) & 0x3F) + 33))
		enc.WriteByte(byte(((v >> 12) & 0x3F) + 33))
		enc.WriteByte(byte(((v >> 6) & 0x3F) + 33))
	}

	s := enc.String()
	lines := make([]string, 0, (len(s)+79)/80)
	for pos := 0; pos < len(s); pos += 80 {
		end := pos + 80
		if end > len(s) {
			end = len(s)
		}
		lines = append(lines, s[pos:end])
	}
	return lines
}

// CollectAndExportFonts resolves every font family used by doc's styles and inline \fn overrides,
// copies the real TTF/OTF/TTC files into outDir along with a fonts_manifest.txt report (ready for
// MKVToolNix attachment or fansub font package distribution), and optionally embeds them into
// doc.Fonts ([Fonts] section, capping embedded file size at 8 MB per font to avoid bloating ASS).
func CollectAndExportFonts(doc *ass.Document, outDir string, embedInDoc bool, extraFontDirs ...string) (FontCollectReport, error) {
	rep := FontCollectReport{OutDir: outDir}
	if doc == nil {
		return rep, fmt.Errorf("nil document")
	}
	usages := AnalyzeFonts(doc, extraFontDirs...)
	rep.Usages = usages

	if outDir != "" {
		if err := os.MkdirAll(outDir, 0o755); err != nil {
			return rep, err
		}
	}

	copiedSrc := map[string]string{}
	embeddedNames := map[string]bool{}
	for _, f := range doc.Fonts {
		embeddedNames[strings.ToLower(f.FileName)] = true
	}

	var manifest strings.Builder
	manifest.WriteString("SubForge Studio — Font Collector Report\n")
	manifest.WriteString("========================================\n")

	for _, u := range usages {
		if u.Missing || u.ResolvedPath == "" {
			rep.MissingFonts = append(rep.MissingFonts, u.Family)
			fmt.Fprintf(&manifest, "[MISSING] %s (styles: %s, unique glyphs: %d)\n",
				u.Family, strings.Join(u.UsedByStyles, ","), u.UniqueGlyphs)
			continue
		}
		baseName := filepath.Base(u.ResolvedPath)
		dstPath := ""
		if outDir != "" {
			if existing, ok := copiedSrc[u.ResolvedPath]; ok {
				dstPath = existing
			} else {
				dstPath = filepath.Join(outDir, baseName)
				if err := copyFontFile(u.ResolvedPath, dstPath); err != nil {
					return rep, fmt.Errorf("copy font %s: %w", baseName, err)
				}
				copiedSrc[u.ResolvedPath] = dstPath
				rep.ExportedFiles = append(rep.ExportedFiles, dstPath)
			}
		}

		if embedInDoc && !embeddedNames[strings.ToLower(baseName)] {
			if fi, err := os.Stat(u.ResolvedPath); err == nil && fi.Size() > 0 && fi.Size() <= 8*1024*1024 {
				if raw, err := os.ReadFile(u.ResolvedPath); err == nil {
					doc.Fonts = append(doc.Fonts, ass.EmbeddedFont{
						FileName: baseName,
						Lines:    EncodeASSFontBytes(raw),
					})
					embeddedNames[strings.ToLower(baseName)] = true
					rep.EmbeddedCount++
				}
			}
		}

		fmt.Fprintf(&manifest, "[OK] %s -> %s (coverage: %.1f%%, missing glyphs: %d, styles: %s)\n",
			u.Family, baseName, u.GlyphCoveragePct, len(u.MissingGlyphs), strings.Join(u.UsedByStyles, ","))
	}

	if rep.EmbeddedCount > 0 {
		doc.BumpVersion()
	}

	if outDir != "" {
		manifestPath := filepath.Join(outDir, "fonts_manifest.txt")
		if err := os.WriteFile(manifestPath, []byte(manifest.String()), 0o644); err == nil {
			rep.ManifestPath = manifestPath
		}
	}
	return rep, nil
}

func copyFontFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}
