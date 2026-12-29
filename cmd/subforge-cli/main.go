// SPDX-License-Identifier: GPL-3.0-or-later
// Command subforge-cli provides a headless, AI-Native CLI and MCP Server for SubForge's
// ASS/PGS Scenarist mastering, QC diagnostics, font scanning, Qwen3-ASR local transcription,
// OpenAI/Gemini tool schema export, and Windows DLL environment doctor.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/subforge/subforge/internal/asr"
	"github.com/subforge/subforge/internal/ass"
	"github.com/subforge/subforge/internal/fx"
	"github.com/subforge/subforge/internal/lua"
	"github.com/subforge/subforge/internal/mcp"
	"github.com/subforge/subforge/internal/media"
	"github.com/subforge/subforge/internal/pgs"
)

func main() {
	if len(os.Args) < 2 {
		printUsage()
		os.Exit(0)
	}
	sub := os.Args[1]
	args := os.Args[2:]

	var err error
	switch sub {
	case "convert":
		err = cmdConvert(args)
	case "hdr-sdr":
		err = cmdHDRSDR(args)
	case "preset":
		err = cmdPreset(args)
	case "merge-bilingual":
		err = cmdMergeBilingual(args)
	case "polish":
		err = cmdPolish(args)
	case "ass2sup":
		err = cmdAss2Sup(args)
	case "batch-export":
		err = cmdBatchExport(args)
	case "inspect-sup":
		err = cmdInspectSup(args)
	case "snap-png":
		err = cmdSnapPNG(args)
	case "tpp":
		err = cmdTPP(args)
	case "resample":
		err = cmdResample(args)
	case "verify":
		err = cmdVerify(args)
	case "qc":
		err = cmdQC(args)
	case "fonts":
		err = cmdFonts(args)
	case "zh":
		err = cmdZHConvert(args)
	case "asr":
		err = cmdASR(args)
	case "setup":
		err = cmdSetup(args)
	case "mcp":
		err = cmdMCP(args)
	case "schema":
		err = cmdSchema()
	case "doctor":
		err = cmdDoctor()
	case "help", "-h", "--help":
		printUsage()
	default:
		err = fmt.Errorf("unknown subcommand %q (run 'subforge-cli help')", sub)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

func printUsage() {
	fmt.Println(`SubForge CLI (GPL-3.0-or-later) — AI-Native ASS / Scenarist BD SUP & Local Qwen3-ASR Tool

Usage:
  subforge-cli mcp             [--stdio | --http 127.0.0.1:7410] [-in file.ass]   Start AI-Native MCP Server (27 tools)
  subforge-cli schema                                                             Export OpenAI/Gemini/Anthropic JSON tool schemas
  subforge-cli convert         -in a.ass -out b.srt [-keep-html] [-merge-bilingual] [-bom]
  subforge-cli batch-export    [-in a.ass] [-out dir] [-ass] [-sup] [-srt] [-720p] [-1080p] [-4k] [-sdr] [-hdr] [-styles current,zh_top_en_bot] [-tc]
  subforge-cli hdr-sdr         [-in a.ass] [-mode sdr|hdr10|hlg|dual] [-scale 0.72] [-out out.ass|dir]
  subforge-cli preset          [-in a.ass] [-layout zh_top_en_bot|zh_top_ja_bot] [-tag mod_vc_neon] [-autofix] [-out out.ass]
  subforge-cli merge-bilingual -a zh.srt -b en.srt [-layout zh_top_en_bot] [-inline] [-autoshift] [-out merged.ass]
  subforge-cli polish          [-in a.ass] [-punct-space] [-pangu] [-sdh] [-autobreak] [-autosplit] [-check] [-out polished.ass]
  subforge-cli zh              [-in a.ass] [-dir s2t|t2s] [-out out.ass]
  subforge-cli ass2sup         [-in file.ass] [-out dir] [-profile direct|safe|bd|4k] [-hdr 0.75] [-autofix] [-bdn]
  subforge-cli inspect-sup     -in file.sup [-profile direct|safe]
  subforge-cli snap-png        [-in file.ass] [-ms 2000] [-out exports/sub.png]
  subforge-cli tpp             [-in file.ass] [-out out.ass] [-leadin 50] [-leadout 120] [-gap 280]
  subforge-cli resample        [-in file.ass] [-out out.ass] [-w 3840] [-h 2160]
  subforge-cli verify          [-in file.ass] [-profile direct|safe]
  subforge-cli qc              [-in file.ass] [-fps 23.976]
  subforge-cli fonts           [-in file.ass] [-export dir] [-embed] [-out embedded.ass]
  subforge-cli asr             [-in video.mkv|audio.wav] [-out out.ass] [-model qwen3-asr-0.6b-int8] [-device directml|cuda|vulkan|cpu] [-endpoint url] [-karaoke]
  subforge-cli setup           [-dir .] [-init] [-json]  Inspect/create csri/, libs/, models/qwen3-asr-0.6b-int8/ & show download sources
  subforge-cli doctor          Check optional native Windows/Linux DLLs (VSFilterMod, libass, lua51, sherpa-onnx/Qwen3-ASR)`)
}

func loadDocOrSample(path string) (*ass.Document, error) {
	if path == "" {
		return ass.SampleDocument(), nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	doc, _, err := ass.ParseAuto(path, f)
	return doc, err
}

func cmdConvert(args []string) error {
	fs := flag.NewFlagSet("convert", flag.ContinueOnError)
	inPath := fs.String("in", "", "Input subtitle file (.ass/.ssa/.srt/.vtt/.lrc)")
	outPath := fs.String("out", "", "Output subtitle file (.ass/.srt/.vtt/.lrc/.txt)")
	format := fs.String("format", "", "Optional target format override: ass|srt|vtt|lrc|txt")
	keepHTML := fs.Bool("keep-html", true, "Preserve basic <i>/<b>/<u> formatting in SRT/VTT")
	mergeBiling := fs.Bool("merge-bilingual", true, "Merge simultaneous bilingual cues in SRT/VTT")
	bom := fs.Bool("bom", true, "Write UTF-8 BOM for Windows players / Premiere / Jianying")
	w := fs.Int("w", 1920, "PlayResX when importing SRT/VTT/LRC to ASS")
	h := fs.Int("h", 1080, "PlayResY when importing SRT/VTT/LRC to ASS")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *inPath == "" || *outPath == "" {
		return fmt.Errorf("convert requires -in and -out")
	}
	rep, err := ass.ConvertSubtitleFile(*inPath, *outPath, ass.ConvertOptions{
		TargetFormat: ass.SubtitleFormat(strings.ToLower(strings.TrimSpace(*format))),
		PlayResX:     *w,
		PlayResY:     *h,
		SRT: ass.SRTExportOptions{
			KeepBasicFormatting: *keepHTML,
			MergeOverlaps:       *mergeBiling,
			UTF8BOM:             *bom,
		},
	})
	if err != nil {
		return err
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(rep)
}

func profileFromName(name string) pgs.EncodeOptions {
	switch strings.ToLower(name) {
	case "safe":
		return pgs.DefaultScenaristSafeOptions()
	case "bd":
		opt := pgs.DefaultScenaristDirectOptions()
		opt.Profile = pgs.ProfileBluRayStandardSUP
		return opt
	case "4k":
		opt := pgs.DefaultScenaristDirectOptions()
		opt.Profile = pgs.ProfileStreaming4KSUP
		opt.CanvasWidth, opt.CanvasHeight = 3840, 2160
		return opt
	default:
		return pgs.DefaultScenaristDirectOptions()
	}
}

func cmdMCP(args []string) error {
	fs := flag.NewFlagSet("mcp", flag.ExitOnError)
	inPath := fs.String("in", "", "Optional initial .ass/.srt/.lrc project to preload")
	useStdio := fs.Bool("stdio", true, "Serve MCP JSON-RPC 2.0 over stdin/stdout")
	httpAddr := fs.String("http", "", "Serve MCP JSON-RPC over HTTP (e.g. 127.0.0.1:7410) instead of stdio")
	_ = fs.Parse(args)

	doc, err := loadDocOrSample(*inPath)
	if err != nil {
		return err
	}
	srv := mcp.NewServer(doc, "models", "scripts")
	defer srv.Close()

	if *httpAddr != "" {
		fmt.Fprintf(os.Stderr, "SubForge AI-Native MCP HTTP server listening on http://%s (POST /mcp, GET /tools.json, GET /health)\n", *httpAddr)
		httpSrv := &http.Server{
			Addr:              *httpAddr,
			Handler:           srv.HTTPHandler(),
			ReadHeaderTimeout: 5 * time.Second,
			ReadTimeout:       30 * time.Second,
			WriteTimeout:      120 * time.Second,
			IdleTimeout:       60 * time.Second,
		}
		return httpSrv.ListenAndServe()
	}
	if *useStdio {
		return srv.ServeStdio(context.Background(), os.Stdin, os.Stdout)
	}
	return nil
}

func cmdSchema() error {
	srv := mcp.NewServer(nil, "models", "scripts")
	defer srv.Close()
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(srv.OpenAIFunctionSchemas())
}

func cmdBatchExport(args []string) error {
	fs := flag.NewFlagSet("batch-export", flag.ContinueOnError)
	inPath := fs.String("in", "", "Input subtitle file (.ass/.srt/.vtt/.lrc); empty uses sample")
	outDir := fs.String("out", "exports/batch_release", "Output directory")
	exportASS := fs.Bool("ass", true, "Export resampled ASS files")
	exportSUP := fs.Bool("sup", true, "Export Blu-ray PGS .sup files")
	exportSRT := fs.Bool("srt", true, "Export canonical 16:9 .srt (always 16:9, emitted once per style/script)")
	exportVTT := fs.Bool("vtt", false, "Export canonical 16:9 WebVTT")
	res720 := fs.Bool("720p", true, "Include 720p (1280x720) for ASS/SUP")
	res1080 := fs.Bool("1080p", true, "Include 1080p (1920x1080) for ASS/SUP")
	res4K := fs.Bool("4k", true, "Include 4K UHD (3840x2160) for ASS/SUP")
	sdr := fs.Bool("sdr", true, "Include SDR BT.709 (100%)")
	hdr := fs.Bool("hdr", false, "Include HDR10 BT.2020 (203nit dimmed)")
	hdrScale := fs.Float64("hdr-scale", 0.72, "HDR luma scale 0.40..1.00")
	stylesCSV := fs.String("styles", "current", "Comma-separated styles: current,zh_top_en_bot,zh_top_ja_bot,zh_only")
	includeTC := fs.Bool("tc", false, "Also emit Traditional Chinese (_TC) variants")
	if err := fs.Parse(args); err != nil {
		return err
	}
	doc, err := loadDocOrSample(*inPath)
	if err != nil {
		return err
	}
	base := "subforge_sub"
	if *inPath != "" {
		base = strings.TrimSuffix(filepath.Base(*inPath), filepath.Ext(*inPath))
	}
	var styles []string
	for _, s := range strings.Split(*stylesCSV, ",") {
		if t := strings.TrimSpace(s); t != "" {
			styles = append(styles, t)
		}
	}
	factory := func(w, h int) (pgs.FrameRenderer, func()) {
		r := media.NewASSRenderer(w, h)
		return r, func() { _ = r.Close() }
	}
	rep, err := pgs.RunBatchExport(doc, factory, pgs.BatchExportOptions{
		OutDir:             *outDir,
		BaseName:           base,
		ExportASS:          *exportASS,
		ExportSUP:          *exportSUP,
		ExportSRT:          *exportSRT,
		ExportVTT:          *exportVTT,
		Res720p:            *res720,
		Res1080p:           *res1080,
		Res4K:              *res4K,
		RangeSDR:           *sdr,
		RangeHDR:           *hdr,
		HDRScale:           *hdrScale,
		StyleVariants:      styles,
		IncludeTraditional: *includeTC,
		SRTKeepHTML:        true,
		SRTMergeBilingual:  true,
		SRTUTF8BOM:         true,
		SRT16x9SafeWrap:    true,
	})
	if err != nil {
		return err
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(rep)
}

func cmdAss2Sup(args []string) error {
	fs := flag.NewFlagSet("ass2sup", flag.ExitOnError)
	inPath := fs.String("in", "", "Input .ass/.srt/.lrc file (empty = built-in sample)")
	outDir := fs.String("out", "exports", "Output directory")
	prof := fs.String("profile", "direct", "Profile: direct | safe | bd | 4k")
	hdr := fs.Float64("hdr", 0.75, "HDR luma scale (0.40..1.00)")
	pesOffset := fs.String("offset", "01:00:00:00", "Scenarist PES start timecode offset")
	autoFix := fs.Bool("autofix", true, "Enable Scenarist Auto-Fix degradation on buffer overflow")
	writeBDN := fs.Bool("bdn", true, "Also export Sony BDN XML + 8-bit palettized PNGs")
	_ = fs.Parse(args)

	doc, err := loadDocOrSample(*inPath)
	if err != nil {
		return err
	}
	opt := profileFromName(*prof)
	opt.HDRLumaScale = *hdr
	opt.PESOffsetTC = *pesOffset
	opt.AutoFix = *autoFix

	rend := media.NewASSRenderer(opt.CanvasWidth, opt.CanvasHeight)
	defer rend.Close()

	sets, rep, err := pgs.EncodeDocument(doc, rend, pgs.FastGoQuantizer{}, opt)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(*outDir, 0o755); err != nil {
		return err
	}

	base := "subforge_master"
	if *inPath != "" {
		base = strings.TrimSuffix(filepath.Base(*inPath), filepath.Ext(*inPath))
	}

	// Write .sup
	supPath := filepath.Join(*outDir, base+".sup")
	supF, err := os.Create(supPath)
	if err != nil {
		return err
	}
	if err := pgs.WriteSUP(supF, sets); err != nil {
		supF.Close()
		return err
	}
	supF.Close()

	// Write .pes + .mui (Scenarist Direct Mux)
	pesPath := filepath.Join(*outDir, base+".pes")
	muiPath := filepath.Join(*outDir, base+".mui")
	pesF, err := os.Create(pesPath)
	if err != nil {
		return err
	}
	muiF, err := os.Create(muiPath)
	if err != nil {
		pesF.Close()
		return err
	}
	if err := pgs.WritePESAndMUI(pesF, muiF, sets, opt); err != nil {
		pesF.Close()
		muiF.Close()
		return err
	}
	pesF.Close()
	muiF.Close()

	if *writeBDN {
		bdnDir := filepath.Join(*outDir, base+"_bdn")
		timeline := pgs.SampleTimeline(doc, opt)
		var bdnFrames []pgs.RenderedFrame
		for i := 0; i+1 < len(timeline); i++ {
			sf, ef := timeline[i], timeline[i+1]
			midMS := int64((float64(sf) + 0.5) * 1000.0 / opt.FrameRate.Float64())
			rgba, rerr := rend.RenderCanvasRGBA(doc, midMS, opt.CanvasWidth, opt.CanvasHeight)
			if rerr == nil && len(rgba) > 0 {
				bdnFrames = append(bdnFrames, pgs.RenderedFrame{
					StartFrame: sf,
					EndFrame:   ef,
					RGBA:       rgba,
				})
			}
		}
		if err := pgs.WriteBDNXML(bdnDir, base+".xml", bdnFrames, pgs.FastGoQuantizer{}, opt); err != nil {
			return err
		}
	}

	fmt.Printf("Scenarist Verifier: passed=%v displaySets=%d paletteAnims=%d peakBitrate=%dkbps codedBufPeak=%.1fKB objBufPeak=%.1fKB issues=%d\n",
		rep.Passed, rep.DisplaySetCount, rep.PaletteAnimCount, rep.PeakBitrateKbps,
		float64(rep.MaxCodedBufferBytes)/1024.0, float64(rep.MaxObjectBufferBytes)/1024.0, len(rep.Issues))
	fmt.Printf("Exported:\n  - %s\n  - %s\n  - %s\n", supPath, pesPath, muiPath)
	if *writeBDN {
		fmt.Printf("  - %s\n", filepath.Join(*outDir, base+"_bdn", base+".xml"))
	}
	return nil
}

func cmdInspectSup(args []string) error {
	fs := flag.NewFlagSet("inspect-sup", flag.ExitOnError)
	inPath := fs.String("in", "", "Path to external Blu-ray .sup file (required)")
	prof := fs.String("profile", "safe", "Scenarist profile: direct | safe | bd | 4k")
	_ = fs.Parse(args)
	if *inPath == "" {
		return fmt.Errorf("-in path/to/file.sup is required")
	}
	f, err := os.Open(*inPath)
	if err != nil {
		return err
	}
	defer f.Close()
	opt := profileFromName(*prof)
	insp, err := pgs.InspectSUP(f, opt)
	if err != nil {
		return err
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(insp)
}

func cmdSnapPNG(args []string) error {
	fs := flag.NewFlagSet("snap-png", flag.ExitOnError)
	inPath := fs.String("in", "", "Input .ass/.srt/.lrc file (empty = built-in sample)")
	ms := fs.Int64("ms", 2000, "Timestamp in milliseconds")
	outPath := fs.String("out", "exports/sub_transparent.png", "Destination transparent PNG path")
	_ = fs.Parse(args)

	doc, err := loadDocOrSample(*inPath)
	if err != nil {
		return err
	}
	w, h := doc.PlayRes()
	rend := media.NewASSRenderer(w, h)
	defer rend.Close()
	if err := media.SaveTransparentSubtitlePNG(doc, rend, *ms, w, h, *outPath); err != nil {
		return err
	}
	fmt.Printf("Rendered transparent RGBA subtitle PNG (%dx%d @ %dms) -> %s\n", w, h, *ms, *outPath)
	return nil
}

func cmdTPP(args []string) error {
	fs := flag.NewFlagSet("tpp", flag.ExitOnError)
	inPath := fs.String("in", "", "Input .ass file (empty = built-in sample)")
	outPath := fs.String("out", "exports/tpp_out.ass", "Output .ass file")
	leadIn := fs.Int64("leadin", 50, "Lead-in ms")
	leadOut := fs.Int64("leadout", 120, "Lead-out ms")
	gap := fs.Int64("gap", 280, "Max adjacent gap ms to bridge")
	bias := fs.Float64("bias", 0.8, "Adjacent bridge bias 0..1")
	_ = fs.Parse(args)

	doc, err := loadDocOrSample(*inPath)
	if err != nil {
		return err
	}
	opt := ass.DefaultTPPOptions([]int64{0, 4200, 7800, 11200, 16200}, 24000)
	opt.LeadInMS = *leadIn
	opt.LeadOutMS = *leadOut
	opt.AdjacentGapMS = *gap
	opt.AdjacentBias = *bias
	rep := ass.TimingPostProcess(doc, opt)

	if err := os.MkdirAll(filepath.Dir(*outPath), 0o755); err != nil {
		return err
	}
	f, err := os.Create(*outPath)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := doc.Write(f); err != nil {
		return err
	}
	fmt.Printf("TPP done -> %s (leadIn=%d leadOut=%d bridged=%d kfSnapped=%d)\n",
		*outPath, rep.LeadInAdjusted, rep.LeadOutAdjusted, rep.AdjacentBridged, rep.KeyframesSnapped)
	return nil
}

func cmdResample(args []string) error {
	fs := flag.NewFlagSet("resample", flag.ExitOnError)
	inPath := fs.String("in", "", "Input .ass file (empty = built-in sample)")
	outPath := fs.String("out", "exports/resampled.ass", "Output .ass file")
	w := fs.Int("w", 3840, "Target PlayResX")
	h := fs.Int("h", 2160, "Target PlayResY")
	_ = fs.Parse(args)

	doc, err := loadDocOrSample(*inPath)
	if err != nil {
		return err
	}
	rep := ass.ResampleResolution(doc, *w, *h)
	if err := os.MkdirAll(filepath.Dir(*outPath), 0o755); err != nil {
		return err
	}
	f, err := os.Create(*outPath)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := doc.Write(f); err != nil {
		return err
	}
	fmt.Printf("Resampled %s -> %s (styles=%d events=%d) -> %s\n",
		rep.SrcRes, rep.DstRes, rep.StylesScaled, rep.EventsTouched, *outPath)
	return nil
}

func cmdVerify(args []string) error {
	fs := flag.NewFlagSet("verify", flag.ExitOnError)
	inPath := fs.String("in", "", "Input .ass file (empty = sample)")
	prof := fs.String("profile", "safe", "Profile: direct | safe")
	_ = fs.Parse(args)

	doc, err := loadDocOrSample(*inPath)
	if err != nil {
		return err
	}
	opt := profileFromName(*prof)
	opt.AutoFix = false
	rend := media.NewASSRenderer(opt.CanvasWidth, opt.CanvasHeight)
	defer rend.Close()

	_, rep, err := pgs.EncodeDocument(doc, rend, pgs.FastGoQuantizer{}, opt)
	if err != nil {
		return err
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(rep)
}

func cmdQC(args []string) error {
	fs := flag.NewFlagSet("qc", flag.ExitOnError)
	inPath := fs.String("in", "", "Input .ass file")
	fps := fs.Float64("fps", 23.976, "Video FPS")
	_ = fs.Parse(args)

	doc, err := loadDocOrSample(*inPath)
	if err != nil {
		return err
	}
	issues := fx.RunQC(doc, *fps)
	fmt.Printf("QC completed: %d issue(s) across %d events\n", len(issues), len(doc.Events))
	for _, iss := range issues {
		fmt.Printf("  [%s] Event #%d (row %d): %s\n", iss.Code, iss.EventID, iss.RowIndex, iss.Message)
	}
	return nil
}

func cmdFonts(args []string) error {
	fs := flag.NewFlagSet("fonts", flag.ExitOnError)
	inPath := fs.String("in", "", "Input .ass file")
	exportDir := fs.String("export", "", "Optional directory to copy resolved TTF/OTF/TTC font package + manifest")
	embed := fs.Bool("embed", false, "Embed resolved fonts (<=8MB) into ASS [Fonts] section")
	outASS := fs.String("out", "", "Output .ass path when -embed is set")
	_ = fs.Parse(args)

	doc, err := loadDocOrSample(*inPath)
	if err != nil {
		return err
	}
	if *exportDir != "" || *embed {
		rep, err := fx.CollectAndExportFonts(doc, *exportDir, *embed)
		if err != nil {
			return err
		}
		if *embed && *outASS != "" {
			if err := os.MkdirAll(filepath.Dir(*outASS), 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(*outASS, []byte(doc.String()), 0o644); err != nil {
				return err
			}
		}
		fmt.Printf("Font Collector OK: exported=%d embedded=%d missing=%d out_dir=%s\n",
			len(rep.ExportedFiles), rep.EmbeddedCount, len(rep.MissingFonts), rep.OutDir)
		for _, u := range rep.Usages {
			status := "OK"
			if u.Missing {
				status = "MISSING"
			}
			fmt.Printf("  %-24s glyphs=%-4d cov=%5.1f%% status=%-7s path=%s\n", u.Family, u.UniqueGlyphs, u.GlyphCoveragePct, status, u.ResolvedPath)
		}
		return nil
	}
	usages := fx.AnalyzeFonts(doc)
	for _, u := range usages {
		status := "OK"
		if u.Missing {
			status = "MISSING"
		}
		fmt.Printf("  %-24s glyphs=%-4d cov=%5.1f%% status=%-7s path=%s\n", u.Family, u.UniqueGlyphs, u.GlyphCoveragePct, status, u.ResolvedPath)
	}
	return nil
}

func cmdZHConvert(args []string) error {
	fs := flag.NewFlagSet("zh", flag.ContinueOnError)
	inPath := fs.String("in", "", "Input subtitle file; empty uses sample")
	dir := fs.String("dir", "s2t", "Direction: s2t (Simplified->Traditional) | t2s (Traditional->Simplified)")
	outPath := fs.String("out", "exports/zh_converted.ass", "Output .ass path")
	if err := fs.Parse(args); err != nil {
		return err
	}
	doc, err := loadDocOrSample(*inPath)
	if err != nil {
		return err
	}
	toTrad := strings.ToLower(strings.TrimSpace(*dir)) != "t2s"
	changed := ass.ConvertDocumentZHScript(doc, nil, toTrad)
	if err := os.MkdirAll(filepath.Dir(*outPath), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(*outPath, []byte(doc.String()), 0o644); err != nil {
		return err
	}
	fmt.Printf("ZH Convert (%s) OK: modified %d events -> %s\n", *dir, changed, *outPath)
	return nil
}

func cmdSetup(args []string) error {
	fs := flag.NewFlagSet("setup", flag.ContinueOnError)
	baseDir := fs.String("dir", ".", "Target SubForge installation directory")
	initDirs := fs.Bool("init", true, "Create csri/, libs/, models/qwen3-asr-0.6b-int8/, scripts/, exports/")
	asJSON := fs.Bool("json", false, "Emit machine-readable JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	rep := asr.InspectAndInitRuntimeDirs(*baseDir, *initDirs)
	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(rep)
	}
	fmt.Print(rep.FormatText())
	return nil
}

func cmdASR(args []string) error {
	fs := flag.NewFlagSet("asr", flag.ExitOnError)
	inPath := fs.String("in", "", "Input video/audio file (.mkv/.mp4/.wav/.mp3/.flac); empty uses built-in demo audio")
	outPath := fs.String("out", "exports/asr_output.ass", "Output .ass file")
	modelID := fs.String("model", "qwen3-asr-0.6b-int8", "Local ASR model ID (default: qwen3-asr-0.6b-int8)")
	device := fs.String("device", "directml", "Accelerator: directml | cuda | vulkan | cpu")
	prompt := fs.String("prompt", "", "Qwen3-ASR context prompt (character names / glossary)")
	endpoint := fs.String("endpoint", "", "Optional local OpenAI-compatible ASR HTTP endpoint (vLLM/Qwen3-ASR/whisper.cpp)")
	aligner := fs.Bool("aligner", true, "Pair with Qwen3-ForcedAligner-0.6B for word/char timestamps")
	karaoke := fs.Bool("karaoke", false, "Emit \\k word-level karaoke tags")
	_ = fs.Parse(args)

	dev := asr.DeviceDirectML
	switch strings.ToLower(*device) {
	case "cuda":
		dev = asr.DeviceCUDA
	case "vulkan":
		dev = asr.DeviceVulkan
	case "cpu":
		dev = asr.DeviceCPU
	}

	var samples []float32
	sampleRate := 16000
	if strings.TrimSpace(*inPath) != "" {
		fmt.Printf("Extracting 16 kHz mono PCM from %s via FFmpeg...\n", *inPath)
		pcm, err := media.ExtractPCM16kMono(*inPath)
		if err != nil {
			return fmt.Errorf("extract audio from %s: %w", *inPath, err)
		}
		if len(pcm) == 0 {
			return fmt.Errorf("extracted audio stream from %s is empty", *inPath)
		}
		samples = pcm
		fmt.Printf("Extracted %.2f seconds of PCM audio (%d samples)\n", float64(len(samples))/float64(sampleRate), len(samples))
	} else {
		audio := media.NewDemoAudioTrack(12.0)
		samples = audio.Samples
		sampleRate = audio.SampleRate
	}

	eng := asr.NewEngine("models")
	opt := asr.TranscribeOptions{
		ModelID:          *modelID,
		Device:           dev,
		EnableVAD:        true,
		EnableDiarize:    true,
		WordTimestamps:   *karaoke,
		UseForcedAligner: *aligner,
		Prompt:           *prompt,
		LocalEndpoint:    strings.TrimSpace(*endpoint),
		TargetStyle:      "ASR_Track",
	}
	opt, cfg := asr.ResolveOptions(opt)
	fmt.Printf("Optimal Inference Config (%s): %s\n", opt.ModelID, cfg.Summary())

	segs, err := eng.Transcribe(context.Background(), samples, sampleRate, opt, func(stage string, pct float64) {
		fmt.Printf("  [%.0f%%] %s\n", pct*100, stage)
	})
	if err != nil {
		return err
	}
	doc := ass.SampleDocument()
	doc.Events = asr.BuildASSEvents(segs, opt)

	if err := os.MkdirAll(filepath.Dir(*outPath), 0o755); err != nil {
		return err
	}
	f, err := os.Create(*outPath)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := doc.Write(f); err != nil {
		return err
	}
	fmt.Printf("Wrote %d ASR subtitle events to %s\n", len(doc.Events), *outPath)
	return nil
}

func cmdHDRSDR(args []string) error {
	fs := flag.NewFlagSet("hdr-sdr", flag.ContinueOnError)
	inPath := fs.String("in", "", "Input subtitle file (.ass/.srt/.vtt/.lrc); empty uses sample")
	mode := fs.String("mode", "dual", "Target mode: sdr | hdr10 | hlg | dual")
	scale := fs.Float64("scale", 0.72, "HDR luma scale 0.40..1.00 (203 nits ≈ 0.72)")
	outPath := fs.String("out", "exports", "Output file (.ass) or directory (for -mode dual)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	doc, err := loadDocOrSample(*inPath)
	if err != nil {
		return err
	}
	switch strings.ToLower(strings.TrimSpace(*mode)) {
	case "dual":
		if err := os.MkdirAll(*outPath, 0o755); err != nil {
			return err
		}
		base := "subforge_sub"
		if *inPath != "" {
			base = strings.TrimSuffix(filepath.Base(*inPath), filepath.Ext(*inPath))
		}
		sdrDoc, hdrDoc := ass.BuildDualHDRSDRDocuments(doc, *scale)
		sdrP := filepath.Join(*outPath, base+"_SDR_BT709.ass")
		hdrP := filepath.Join(*outPath, base+"_HDR_BT2020.ass")
		if err := os.WriteFile(sdrP, []byte(sdrDoc.String()), 0o644); err != nil {
			return err
		}
		if err := os.WriteFile(hdrP, []byte(hdrDoc.String()), 0o644); err != nil {
			return err
		}
		fmt.Printf("Dual HDR+SDR Export OK:\n  SDR (BT.709 100%%) : %s\n  HDR (BT.2020 %.0f%%): %s\n", sdrP, *scale*100, hdrP)
		return nil
	default:
		target := ass.RangeSDR
		switch strings.ToLower(strings.TrimSpace(*mode)) {
		case "hdr10", "hdr", "pq":
			target = ass.RangeHDR10
		case "hlg":
			target = ass.RangeHLG
		}
		rep := ass.ApplyDynamicRangeMode(doc, target, *scale)
		dst := *outPath
		if !strings.HasSuffix(strings.ToLower(dst), ".ass") {
			dst = filepath.Join(dst, "calibrated_"+string(target)+".ass")
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(dst, []byte(doc.String()), 0o644); err != nil {
			return err
		}
		fmt.Printf("Calibrated %s -> %s (scale=%.0f%%, matrix=%s, styles=%d, tags=%d) -> %s\n",
			rep.PrevMode, rep.NewMode, rep.NewScale*100, rep.YCbCrMatrix, rep.StylesScaled, rep.TagsScaled, dst)
		return nil
	}
}

func cmdPreset(args []string) error {
	fs := flag.NewFlagSet("preset", flag.ContinueOnError)
	inPath := fs.String("in", "", "Input subtitle file; empty uses sample")
	layout := fs.String("layout", "zh_top_en_bot", "Bilingual preset: zh_top_en_bot | zh_top_ja_bot | en_top_zh_bot | ja_top_zh_bot | zh_top_other_bot")
	tagPreset := fs.String("tag", "", "Optional ASS/VSFilterMod tag preset ID (e.g. fancy_neon, mod_vc_neon, karaoke_kf_smooth)")
	autoFix := fs.Bool("autofix", false, "Run fansubbing community linter & auto-fix")
	transpile := fs.Bool("transpile-mod", false, "Transpile VSFilterMod tags into standard libass ASSv4+")
	outPath := fs.String("out", "exports/preset_out.ass", "Output .ass file")
	if err := fs.Parse(args); err != nil {
		return err
	}
	doc, err := loadDocOrSample(*inPath)
	if err != nil {
		return err
	}
	mode, scale := ass.DetectDocumentRange(doc)
	if *layout != "" {
		rep := ass.ApplyBilingualPreset(doc, ass.BilingualPresetID(*layout), mode, scale)
		fmt.Printf("Applied layout %q (%d styles upserted: %s + %s)\n", rep.PresetID, rep.StylesUpserted, rep.PrimaryStyle, rep.SecondaryStyle)
	}
	if *tagPreset != "" {
		n, name := ass.ApplyTagPresetToEvents(doc, nil, *tagPreset)
		fmt.Printf("Applied tag preset %q (%s) to %d events\n", *tagPreset, name, n)
	}
	if *autoFix {
		fm := ass.FilterEngineSubForgeMod
		if *transpile {
			fm = ass.FilterEngineLibassStrict
		}
		fixed, actions := ass.AutoFixFansubIssues(doc, mode, fm)
		fmt.Printf("Fansub AutoFix: %d fixes (%s)\n", fixed, strings.Join(actions, "; "))
	} else if *transpile {
		fmt.Printf("Transpiled %d events from VSFilterMod to standard libass\n", ass.TranspileModToStandardASS(doc))
	}
	if err := os.MkdirAll(filepath.Dir(*outPath), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(*outPath, []byte(doc.String()), 0o644); err != nil {
		return err
	}
	fmt.Printf("Wrote %s\n", *outPath)
	return nil
}

func cmdMergeBilingual(args []string) error {
	fs := flag.NewFlagSet("merge-bilingual", flag.ContinueOnError)
	pathA := fs.String("a", "", "Primary subtitle file (.ass/.srt/.vtt/.lrc)")
	pathB := fs.String("b", "", "Secondary subtitle file (.ass/.srt/.vtt/.lrc); omit to merge mixed lines in -a")
	layout := fs.String("layout", "", "Optional bilingual preset (auto-detected if empty)")
	inline := fs.Bool("inline", false, "Merge into single-line \\N events instead of dual-track styles")
	autoShift := fs.Bool("autoshift", true, "Automatically estimate & compensate constant time drift")
	snap := fs.Bool("snap", true, "Snap matched secondary timestamps to primary Chinese boundaries")
	outPath := fs.String("out", "exports/bilingual_merged.ass", "Output .ass path")
	if err := fs.Parse(args); err != nil {
		return err
	}
	docA, err := loadDocOrSample(*pathA)
	if err != nil {
		return err
	}
	opts := ass.BilingualMergeOptions{
		LayoutPreset:    ass.BilingualPresetID(*layout),
		InlineMode:      *inline,
		AutoShiftOffset: *autoShift,
		KeepUnmatched:   true,
		SnapToPrimary:   *snap,
	}
	var outDoc *ass.Document
	var rep ass.BilingualMergeReport
	if *pathB != "" {
		docB, berr := loadDocOrSample(*pathB)
		if berr != nil {
			return berr
		}
		outDoc, rep = ass.MergeTwoDocumentsBilingual(docA, docB, opts)
	} else {
		rep = ass.MergeInDocumentBilingual(docA, opts)
		outDoc = docA
	}
	if err := os.MkdirAll(filepath.Dir(*outPath), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(*outPath, []byte(outDoc.String()), 0o644); err != nil {
		return err
	}
	fmt.Printf("Bilingual Merge OK: %s + %s (preset=%s, shift=%+dms, matched=%d, total=%d) -> %s\n",
		rep.PrimaryLang, rep.SecondaryLang, rep.LayoutPreset, rep.EstimatedShiftMS, rep.MatchedPairs, rep.TotalEvents, *outPath)
	return nil
}

func cmdPolish(args []string) error {
	fs := flag.NewFlagSet("polish", flag.ContinueOnError)
	inPath := fs.String("in", "", "Input subtitle file; empty uses sample")
	checkOnly := fs.Bool("check", false, "Check only without modifying")
	punctSpace := fs.Bool("punct-space", true, "Chinese dialogue commas/periods -> spaces & strip trailing period")
	dropExclaim := fs.Bool("drop-exclaim", false, "Also drop exclamation marks (minimalist fansub style)")
	pangu := fs.Bool("pangu", true, "Insert CJK/Latin Pangu spacing")
	sdh := fs.Bool("sdh", true, "Strip SDH [MUSIC]/(sighs)/SPEAKER: annotations")
	dualSpeaker := fs.Bool("dual-speaker", true, "Normalize >> / - dialogue markers to '— '")
	autoBreak := fs.Bool("autobreak", true, "Smart semantic \\N auto line-break")
	autoSplit := fs.Bool("autosplit", false, "Split overlong lines into 2 timed cues")
	maxZH := fs.Int("max-zh", 16, "Max Chinese chars per line")
	maxEN := fs.Int("max-en", 42, "Max English chars per line")
	outPath := fs.String("out", "exports/polished.ass", "Output .ass path")
	if err := fs.Parse(args); err != nil {
		return err
	}
	doc, err := loadDocOrSample(*inPath)
	if err != nil {
		return err
	}
	if *checkOnly {
		issues := ass.CheckSubtitleTextQuality(doc, *maxZH, *maxEN)
		fmt.Printf("Subtitle Text Quality Check: %d issues found\n", len(issues))
		for _, it := range issues {
			fmt.Printf("  [%s] #%d %s — %s\n", it.Severity, it.EventID, it.Title, it.Detail)
		}
		return nil
	}
	rep := ass.PolishDocumentText(doc, nil, ass.TextPolishOptions{
		DialoguePunctToSpace: *punctSpace,
		StrictDropExclaim:    *dropExclaim,
		PanguSpacing:         *pangu,
		StripSDH:             *sdh,
		NormalizeDualSpeaker: *dualSpeaker,
		NormalizeWidthPunct:  true,
		AutoLineBreak:        *autoBreak,
		AutoSplitLongCues:    *autoSplit,
		MaxZHCharsPerLine:    *maxZH,
		MaxENCharsPerLine:    *maxEN,
	})
	if err := os.MkdirAll(filepath.Dir(*outPath), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(*outPath, []byte(doc.String()), 0o644); err != nil {
		return err
	}
	fmt.Printf("Polish OK: modified=%d punct=%d pangu=%d wrapped=%d split=%d sdh=%d -> %s\n",
		rep.LinesModified, rep.PunctCleaned, rep.PanguFixed, rep.LinesWrapped, rep.LinesSplit, rep.SDHRemoved, *outPath)
	return nil
}

func cmdDoctor() error {
	rend := media.NewASSRenderer(1920, 1080)
	defer rend.Close()
	luaEng := lua.NewEngine("scripts")
	defer luaEng.Close()
	asrEng := asr.NewEngine("models")
	mcpSrv := mcp.NewServer(nil, "models", "scripts")
	defer mcpSrv.Close()
	modStatus := media.ProbeVSFilterModCSRI()

	fmt.Println("SubForge Native Runtime Doctor (Zero-CGO purego DLL probe):")
	fmt.Printf("  VSFilterMod   : builtin=%v · external_csri=%v (%s)\n", modStatus.BuiltinModActive, modStatus.ExternalDLLFound, modStatus.Summary)
	fmt.Printf("  libass        : native=%v (fallback Go renderer always available)\n", rend.IsNativeDLL())
	fmt.Printf("  LuaJIT        : native=%v (%s)\n", luaEng.HasLuaJIT(), luaEng.RuntimeStatus())
	fmt.Printf("  Local ASR     : %s\n", asrEng.StatusSummary())
	fmt.Printf("  Default Qwen3 : %s\n", asr.OptimalInferenceConfig("qwen3-asr-0.6b-int8", asr.DeviceDirectML, 0).Summary())
	fmt.Printf("  AI-Native MCP : %d tools · %d resources · %d prompts\n", len(mcpSrv.Tools()), len(mcpSrv.Resources()), len(mcpSrv.Prompts()))
	return nil
}
