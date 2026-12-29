// SPDX-License-Identifier: GPL-3.0-or-later
// Package pgs implements a Blu-ray HDMV Presentation Graphic Stream (PGS) encoder,
// Scenarist BD ("大金过水") compliance verifier, auto-degrade fixer, and
// .sup / .pes+.mui / Sony BDN XML+PNG writers.
package pgs

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Blu-ray HDMV PG Decoder Model constants (BD-ROM Part 3 / US20090185789A1 / US7620297B2).
const (
	ClockRate90kHz              = 90000
	MaxCodedDataBufferBytes     = 1048576   // 1 MiB Coded Data Buffer
	MaxDecodedObjectBufferBytes = 4194304   // 4 MiB Decoded Object Buffer (8-bit indexed pixels)
	MaxInputRateBps             = 16000000  // Rx = 16 Mbps max PG stream input rate
	DecodeRatePixelsPerSec      = 16000000  // Rd = 128 Mbps = 16M 8-bit pixels/sec
	DrawRatePixelsPerSec        = 32000000  // Rc = 256 Mbps = 32M 8-bit pixels/sec
	MaxWindowsPerEpoch          = 2
	MaxObjectsPerComposition    = 2
	TransparentPaletteID        = 0xFF
	ForbiddenRLEPaletteID       = 0x00 // Avoided to prevent Scenarist "Line could not be encoded"
	MaxODSPayloadPerSegment     = 65515
)

// PGS Segment type identifiers.
const (
	SegPDS byte = 0x14 // Palette Definition Segment
	SegODS byte = 0x15 // Object Definition Segment
	SegPCS byte = 0x16 // Presentation Composition Segment
	SegWDS byte = 0x17 // Window Definition Segment
	SegEND byte = 0x80 // End of Display Set Segment
)

// PCS Composition states.
const (
	CompNormal      byte = 0x00
	CompAcquisition byte = 0x40
	CompEpochStart  byte = 0x80
)

type ComplianceProfile int

const (
	ProfileScenaristSafe ComplianceProfile = iota
	ProfileScenaristDirectMux
	ProfileBluRayStandardSUP
	ProfileStreaming4KSUP
)

func (p ComplianceProfile) String() string {
	switch p {
	case ProfileScenaristSafe:
		return "大金全兼容档 (Rebuild-Safe)"
	case ProfileScenaristDirectMux:
		return "大金特效直封档 (PES+MUI Direct Mux)"
	case ProfileBluRayStandardSUP:
		return "蓝光机免过水 SUP 档"
	case ProfileStreaming4KSUP:
		return "流媒体 4K 超清 SUP 档"
	default:
		return "Unknown"
	}
}

type ColorMatrix int

const (
	MatrixBT709 ColorMatrix = iota
	MatrixBT601
	MatrixBT2020
)

func (m ColorMatrix) String() string {
	switch m {
	case MatrixBT601:
		return "BT.601"
	case MatrixBT2020:
		return "BT.2020"
	default:
		return "BT.709"
	}
}

// FrameRate defines standard Blu-ray HDMV frame rates with exact rational Num/Den.
type FrameRate struct {
	Name      string
	Num       int64
	Den       int64
	PCSCode   byte
	DropFrame bool
}

var (
	FPS23976 = FrameRate{Name: "23.976", Num: 24000, Den: 1001, PCSCode: 0x10}
	FPS24    = FrameRate{Name: "24", Num: 24, Den: 1, PCSCode: 0x20}
	FPS25    = FrameRate{Name: "25", Num: 25, Den: 1, PCSCode: 0x30}
	FPS2997  = FrameRate{Name: "29.97", Num: 30000, Den: 1001, PCSCode: 0x40, DropFrame: true}
	FPS50    = FrameRate{Name: "50", Num: 50, Den: 1, PCSCode: 0x60}
	FPS5994  = FrameRate{Name: "59.94", Num: 60000, Den: 1001, PCSCode: 0x70, DropFrame: true}
	FPS60    = FrameRate{Name: "60", Num: 60, Den: 1, PCSCode: 0x80}
)

func ParseFrameRate(s string) FrameRate {
	switch strings.TrimSpace(s) {
	case "24", "24.0":
		return FPS24
	case "25", "25.0":
		return FPS25
	case "29.97", "29.970":
		return FPS2997
	case "50", "50.0":
		return FPS50
	case "59.94", "59.940":
		return FPS5994
	case "60", "60.0":
		return FPS60
	default:
		return FPS23976
	}
}

func (f FrameRate) Float64() float64 {
	return float64(f.Num) / float64(f.Den)
}

// FrameDurationPTS returns the duration of 1 video frame in 90 kHz ticks (rounded).
func (f FrameRate) FrameDurationPTS() uint64 {
	return uint64(math.Round(float64(ClockRate90kHz) * float64(f.Den) / float64(f.Num)))
}

// MSToFrame snaps a millisecond timestamp to the nearest video frame index.
func (f FrameRate) MSToFrame(ms int64) int64 {
	if ms <= 0 {
		return 0
	}
	return int64(math.Round(float64(ms) * float64(f.Num) / (1000.0 * float64(f.Den))))
}

// FrameToPTS90k converts an integer video frame index to an exact 90 kHz PTS tick on the video frame grid.
func (f FrameRate) FrameToPTS90k(frameIdx int64) uint64 {
	if frameIdx <= 0 {
		return 0
	}
	// Exact integer rounding: (frameIdx * 90000 * Den + Num/2) / Num
	num := frameIdx * ClockRate90kHz * f.Den
	return uint64((num + f.Num/2) / f.Num)
}

// FrameToTimecode formats frameIdx as HH:MM:SS:FF (NDF or DF for 29.97/59.94).
func (f FrameRate) FrameToTimecode(frameIdx int64) string {
	if frameIdx < 0 {
		frameIdx = 0
	}
	nomFPS := int64(math.Round(f.Float64()))
	if f.DropFrame && (nomFPS == 30 || nomFPS == 60) {
		dropFrames := int64(2)
		if nomFPS == 60 {
			dropFrames = 4
		}
		framesPer10Min := nomFPS*600 - dropFrames*9
		d := frameIdx / framesPer10Min
		m := frameIdx % framesPer10Min
		adj := frameIdx + dropFrames*9*d
		if m >= dropFrames {
			adj += dropFrames * ((m - dropFrames) / (nomFPS*60 - dropFrames))
		}
		ff := adj % nomFPS
		ss := (adj / nomFPS) % 60
		mm := (adj / (nomFPS * 60)) % 60
		hh := adj / (nomFPS * 3600)
		return fmt.Sprintf("%02d:%02d:%02d;%02d", hh, mm, ss, ff)
	}
	ff := frameIdx % nomFPS
	ss := (frameIdx / nomFPS) % 60
	mm := (frameIdx / (nomFPS * 60)) % 60
	hh := frameIdx / (nomFPS * 3600)
	return fmt.Sprintf("%02d:%02d:%02d:%02d", hh, mm, ss, ff)
}

// ParseTimecodeToPTS90k parses "HH:MM:SS:FF" (NDF) or "HH:MM:SS;FF" (DF for 29.97/59.94) to 90 kHz PTS offset.
func (f FrameRate) ParseTimecodeToPTS90k(tc string) uint64 {
	tc = strings.TrimSpace(tc)
	if tc == "" || tc == "00:00:00:00" || tc == "00:00:00;00" {
		return 0
	}
	isDF := strings.Contains(tc, ";") || f.DropFrame
	norm := strings.ReplaceAll(tc, ";", ":")
	parts := strings.Split(norm, ":")
	if len(parts) != 4 {
		return 0
	}
	hh, _ := strconv.ParseInt(parts[0], 10, 64)
	mm, _ := strconv.ParseInt(parts[1], 10, 64)
	ss, _ := strconv.ParseInt(parts[2], 10, 64)
	ff, _ := strconv.ParseInt(parts[3], 10, 64)
	nomFPS := int64(math.Round(f.Float64()))
	totalFrames := ((hh*60+mm)*60+ss)*nomFPS + ff
	if isDF && (nomFPS == 30 || nomFPS == 60) {
		dropFrames := int64(2)
		if nomFPS == 60 {
			dropFrames = 4
		}
		totalMinutes := hh*60 + mm
		totalFrames -= dropFrames * (totalMinutes - totalMinutes/10)
	}
	return f.FrameToPTS90k(totalFrames)
}

type EncodeOptions struct {
	Profile         ComplianceProfile
	CanvasWidth     int
	CanvasHeight    int
	FrameRate       FrameRate
	ColorMatrix     ColorMatrix
	HDRLumaScale    float64 // 0.40..1.00 (1.0 = SDR 100%, 0.68 = HDR comfortable white)
	MaxBitrateKbps  int     // Target leaky-bucket ceiling (e.g. 8000..16000)
	ForbidIndexZero bool    // True prevents Scenarist "Line could not be encoded"
	FullPalette     bool    // Always emit all 256 entries (required for Scenarist PES)
	PaletteAnim     bool    // Use PDS palette updates for fades/color effects
	AllowNormalCase bool    // Allow single-object updates (disabled in ScenaristSafe)
	AheadBuffering  bool    // Decode ahead to avoid drops (disabled in ScenaristSafe)
	AutoFix         bool    // Automatically degrade over-budget intervals
	RedrawPeriodSec float64 // Periodic Acquisition Point refresh for chapter seeks
	PESOffsetTC     string  // e.g. "01:00:00:00"
	MinEventFrames  int     // Prune ghost slices shorter than N frames (default 2)
	Dither          bool    // Bounded Floyd-Steinberg error diffusion on opaque/semi-transparent pixels
	PerceptualOklab bool    // Use OkLab perceptual color distance during palette mapping
}

func DefaultScenaristDirectOptions() EncodeOptions {
	return EncodeOptions{
		Profile:         ProfileScenaristDirectMux,
		CanvasWidth:     1920,
		CanvasHeight:    1080,
		FrameRate:       FPS23976,
		ColorMatrix:     MatrixBT709,
		HDRLumaScale:    0.72,
		MaxBitrateKbps:  12000,
		ForbidIndexZero: true,
		FullPalette:     true,
		PaletteAnim:     true,
		AllowNormalCase: true,
		AheadBuffering:  true,
		AutoFix:         false,
		RedrawPeriodSec: 0,
		PESOffsetTC:     "01:00:00:00",
		MinEventFrames:  2,
		PerceptualOklab: true,
	}
}

func DefaultScenaristSafeOptions() EncodeOptions {
	opt := DefaultScenaristDirectOptions()
	opt.Profile = ProfileScenaristSafe
	opt.MaxBitrateKbps = 10000
	opt.AllowNormalCase = false
	opt.AheadBuffering = false
	return opt
}

// ValidateFormat checks Blu-ray resolution & frame rate legality.
func ValidateFormat(opt EncodeOptions) error {
	if opt.Profile == ProfileStreaming4KSUP {
		if opt.CanvasWidth <= 0 || opt.CanvasHeight <= 0 {
			return fmt.Errorf("invalid canvas dimensions %dx%d", opt.CanvasWidth, opt.CanvasHeight)
		}
		return nil
	}
	// Blu-ray HDMV PG plane is strictly 1920x1080, 1280x720, 720x480, or 720x576 (even on 4K UHD BD).
	validRes := (opt.CanvasWidth == 1920 && opt.CanvasHeight == 1080) ||
		(opt.CanvasWidth == 1280 && opt.CanvasHeight == 720) ||
		(opt.CanvasWidth == 720 && (opt.CanvasHeight == 480 || opt.CanvasHeight == 576))
	if !validRes {
		return fmt.Errorf("Scenarist/BD-ROM PG canvas must be 1920x1080, 1280x720, 720x480, or 720x576 (got %dx%d; note UHD BD still uses 1080p PG plane)", opt.CanvasWidth, opt.CanvasHeight)
	}
	return nil
}

type DiagnosticSeverity int

const (
	DiagInfo DiagnosticSeverity = iota
	DiagWarning
	DiagError
)

type ComplianceIssue struct {
	Severity   DiagnosticSeverity
	Code       string
	FrameIndex int64
	PTS90k     uint64
	EventIDs   []uint64
	Message    string
	Suggestion string
}

type TimelinePoint struct {
	TimeSec       float64
	BitrateKbps   int
	CodedBufBytes int
	ObjBufBytes   int
}

type VerifyReport struct {
	Passed               bool
	PeakBitrateKbps      int
	MaxCodedBufferBytes  int
	MaxObjectBufferBytes int
	DroppedFrames        int
	DisplaySetCount      int
	PaletteAnimCount     int
	BitrateTimeline      []TimelinePoint
	Issues               []ComplianceIssue
}

// RGBToYCbCr converts 8-bit sRGB to Blu-ray limited-range YCbCr (Y:16..235, Cb/Cr:16..240).
func RGBToYCbCr(r, g, b uint8, matrix ColorMatrix, lumaScale float64) (y, cr, cb uint8) {
	if lumaScale <= 0 || lumaScale > 1.0 {
		lumaScale = 1.0
	}
	rf := float64(r) * lumaScale
	gf := float64(g) * lumaScale
	bf := float64(b) * lumaScale

	var kr, kb float64
	switch matrix {
	case MatrixBT601:
		kr, kb = 0.299, 0.114
	case MatrixBT2020:
		kr, kb = 0.2627, 0.0593
	default: // BT.709
		kr, kb = 0.2126, 0.0722
	}
	kg := 1.0 - kr - kb

	yf := kr*rf + kg*gf + kb*bf
	cbf := (bf - yf) / (2.0 * (1.0 - kb))
	crf := (rf - yf) / (2.0 * (1.0 - kr))

	yv := clampRangeByte(math.Round(16.0+yf*(219.0/255.0)), 16, 235)
	cbv := clampRangeByte(math.Round(128.0+cbf*(224.0/255.0)), 16, 240)
	crv := clampRangeByte(math.Round(128.0+crf*(224.0/255.0)), 16, 240)
	return yv, crv, cbv
}

func clampRangeByte(v float64, lo, hi uint8) uint8 {
	if v < float64(lo) {
		return lo
	}
	if v > float64(hi) {
		return hi
	}
	return uint8(v)
}
