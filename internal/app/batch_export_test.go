// SPDX-License-Identifier: GPL-3.0-or-later
package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/subforge/subforge/internal/ass"
	"github.com/subforge/subforge/internal/pgs"
)

func TestRunBatchExport_MultiResolutionMultiFormatAndCanonical16x9SRT(t *testing.T) {
	doc := ass.SampleDocument()
	// Start from a narrow CinemaScope 2.39:1 script (1920x804) to verify resampling + 16:9 SRT normalization
	doc.SetScriptInfo("PlayResX", "1920")
	doc.SetScriptInfo("PlayResY", "804")

	outDir := filepath.Join(t.TempDir(), "batch_out")
	rep, err := RunBatchExport(doc, BatchExportOptions{
		OutDir:             outDir,
		BaseName:           "cinema_ep01",
		ExportASS:          true,
		ExportSUP:          true,
		ExportSRT:          true,
		Res720p:            true,
		Res1080p:           true,
		Res4K:              true,
		RangeSDR:           true,
		RangeHDR:           false,
		StyleVariants:      []string{"current"},
		IncludeTraditional: false,
		SRTKeepHTML:        true,
		SRTMergeBilingual:  true,
		SRTUTF8BOM:         true,
		SRT16x9SafeWrap:    true,
	})
	if err != nil {
		t.Fatalf("RunBatchExport failed: %v", err)
	}

	// Expected: 3 ASS (720p/1080p/4K) + 3 SUP (720p/1080p/4K) + 1 canonical 16:9 SRT = 7 files total
	if rep.TotalFiles != 7 {
		t.Fatalf("expected 7 exported files (3 ASS + 3 SUP + 1 canonical 16:9 SRT), got %d: %+v", rep.TotalFiles, rep.Items)
	}

	srtCount := 0
	assResSeen := map[string]bool{}
	supResSeen := map[string]bool{}

	for _, it := range rep.Items {
		if it.SizeBytes <= 0 {
			t.Fatalf("exported file %s is empty", it.Path)
		}
		switch it.Format {
		case "srt":
			srtCount++
			if it.Aspect != "16:9" || !strings.Contains(filepath.Base(it.Path), "_16x9_") {
				t.Fatalf("SRT must always be canonical 16:9: %+v", it)
			}
			b, err := os.ReadFile(it.Path)
			if err != nil || !strings.Contains(string(b), "-->") {
				t.Fatalf("invalid SRT content in %s: %v", it.Path, err)
			}
		case "ass":
			f, err := os.Open(it.Path)
			if err != nil {
				t.Fatalf("open ASS %s: %v", it.Path, err)
			}
			parsed, err := ass.Parse(f)
			f.Close()
			if err != nil {
				t.Fatalf("parse ASS %s: %v", it.Path, err)
			}
			key := it.Resolution
			assResSeen[key] = true
			pw, ph := parsed.PlayRes()
			if key == "720p" && (pw != 1280 || ph != 720) {
				t.Fatalf("720p ASS PlayRes mismatch: %dx%d", pw, ph)
			}
			if key == "1080p" && (pw != 1920 || ph != 1080) {
				t.Fatalf("1080p ASS PlayRes mismatch: %dx%d", pw, ph)
			}
			if key == "4K" && (pw != 3840 || ph != 2160) {
				t.Fatalf("4K ASS PlayRes mismatch: %dx%d", pw, ph)
			}
		case "sup":
			f, err := os.Open(it.Path)
			if err != nil {
				t.Fatalf("open SUP %s: %v", it.Path, err)
			}
			sets, sw, sh, _, err := pgs.ReadSUP(f)
			f.Close()
			if err != nil || len(sets) == 0 {
				t.Fatalf("parse SUP %s failed: sets=%d err=%v", it.Path, len(sets), err)
			}
			key := it.Resolution
			supResSeen[key] = true
			if key == "720p" && (sw != 1280 || sh != 720) {
				t.Fatalf("720p SUP canvas mismatch: %dx%d", sw, sh)
			}
			if key == "1080p" && (sw != 1920 || sh != 1080) {
				t.Fatalf("1080p SUP canvas mismatch: %dx%d", sw, sh)
			}
			if key == "4K" && (sw != 3840 || sh != 2160) {
				t.Fatalf("4K SUP canvas mismatch: %dx%d", sw, sh)
			}
		}
	}

	if srtCount != 1 {
		t.Fatalf("SRT must not be duplicated across 720p/1080p/4K: expected 1 canonical 16:9 SRT, got %d", srtCount)
	}
	for _, r := range []string{"720p", "1080p", "4K"} {
		if !assResSeen[r] || !supResSeen[r] {
			t.Fatalf("missing resolution %s: ass=%v sup=%v", r, assResSeen, supResSeen)
		}
	}
}
