// SPDX-License-Identifier: GPL-3.0-only
package media

import (
	"bufio"
	"bytes"
	"context"
	_ "embed"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// HWAccelMode configures hardware video decoding acceleration.
type HWAccelMode string

const (
	HWAccelAuto    HWAccelMode = "auto"
	HWAccelD3D11VA HWAccelMode = "d3d11va" // Windows 10/11 native GPU decode (NVIDIA/AMD/Intel)
	HWAccelDXVA2   HWAccelMode = "dxva2"   // Legacy Windows GPU decode
	HWAccelCUDA    HWAccelMode = "cuda"    // NVIDIA NVDEC
	HWAccelQSV     HWAccelMode = "qsv"     // Intel QuickSync
	HWAccelVulkan  HWAccelMode = "vulkan"  // Cross-vendor Vulkan Video
	HWAccelVAAPI   HWAccelMode = "vaapi"   // Linux VA-API
	HWAccelCPU     HWAccelMode = "cpu"     // Pure software fallback
)

// AudioStreamInfo describes a single audio stream inside a media container.
type AudioStreamInfo struct {
	Index      int    `json:"index"`
	Codec      string `json:"codec"`
	Channels   int    `json:"channels"`
	SampleRate int    `json:"sample_rate"`
	Language   string `json:"language"`
	Title      string `json:"title"`
}

// SubtitleStreamInfo describes an embedded subtitle stream (ASS/SRT/PGS/VobSub).
type SubtitleStreamInfo struct {
	Index    int    `json:"index"`
	Codec    string `json:"codec"`
	Language string `json:"language"`
	Title    string `json:"title"`
}

// ChapterInfo describes a container chapter marker (e.g., OP / Episode / ED).
type ChapterInfo struct {
	StartMS int64  `json:"start_ms"`
	EndMS   int64  `json:"end_ms"`
	Title   string `json:"title"`
}

// VideoMeta describes comprehensive probed video timing, codec, bit depth, HDR,
// VFR frame timecode table, keyframes, hardware acceleration, and container streams.
type VideoMeta struct {
	Path            string
	Container       string
	startSeconds    float64
	Codec           string // h264, hevc, av1, vp9, mpeg2video, prores, ...
	Profile         string // Main 10, High 10, High, ...
	PixelFormat     string // yuv420p, yuv420p10le, yuv422p10le, ...
	BitDepth        int    // 8, 10, 12
	Width           int
	Height          int
	SAR             string // e.g. "1:1"
	DAR             string // e.g. "16:9"
	FPSNum          int64
	FPSDen          int64
	AvgFPS          float64
	IsVFR           bool // True when frame deltas vary significantly (variable frame rate)
	FrameCount      int64
	DurationMS      int64
	FramePTSMS      []int64 // Exact per-frame presentation timestamps (for VFR / exact seeking)
	KeyframesMS     []int64 // Exact I-frame / IDR keyframe timestamps
	IsHDR           bool
	HDRFormat       string // "SDR" | "HDR10 (PQ)" | "HLG" | "Dolby Vision / HDR10"
	ColorMatrix     string // "BT.709" | "BT.2020" | "BT.601"
	ColorPrimaries  string // "bt709" | "bt2020"
	ColorTransfer   string // "bt709" | "smpte2084" | "arib-std-b67"
	HWAccel         HWAccelMode
	AvailableHW     []string
	DecoderName     string
	AudioStreams    []AudioStreamInfo
	SubtitleStreams []SubtitleStreamInfo
	Chapters        []ChapterInfo
}

func (m VideoMeta) FPS() float64 {
	if m.AvgFPS > 0 && m.IsVFR {
		return m.AvgFPS
	}
	if m.FPSDen == 0 {
		return 23.976
	}
	return float64(m.FPSNum) / float64(m.FPSDen)
}

// FrameIndexAt maps a timestamp in milliseconds to the exact video frame index.
// Uses binary search over FramePTSMS for frame-accurate VFR/CFR indexing when probed.
func (m VideoMeta) FrameIndexAt(ms int64) int64 {
	if ms <= 0 {
		return 0
	}
	if len(m.FramePTSMS) > 0 {
		idx := sort.Search(len(m.FramePTSMS), func(i int) bool {
			return m.FramePTSMS[i] > ms
		})
		if idx > 0 {
			return int64(idx - 1)
		}
		return 0
	}
	if m.FPSDen <= 0 || m.FPSNum <= 0 {
		return int64(math.Round(float64(ms) * 24000.0 / 1001000.0))
	}
	return int64(math.Round(float64(ms) * float64(m.FPSNum) / (1000.0 * float64(m.FPSDen))))
}

// TimeAtFrame returns the exact presentation timestamp (ms) of frameIdx (supporting VFR).
func (m VideoMeta) TimeAtFrame(frameIdx int64) int64 {
	if frameIdx <= 0 {
		return 0
	}
	if len(m.FramePTSMS) > 0 {
		if int(frameIdx) < len(m.FramePTSMS) {
			return m.FramePTSMS[frameIdx]
		}
		return m.FramePTSMS[len(m.FramePTSMS)-1]
	}
	if m.FPSNum <= 0 || m.FPSDen <= 0 {
		return int64(math.Round(float64(frameIdx) * 1001000.0 / 24000.0))
	}
	return int64(math.Round(float64(frameIdx) * 1000.0 * float64(m.FPSDen) / float64(m.FPSNum)))
}

// ExportTimecodesV2 writes a Matroska Timecodes v2 file (# timecode format v2) for VFR/CFR muxing.
func (m VideoMeta) ExportTimecodesV2(w io.Writer) error {
	bw := bufio.NewWriter(w)
	_, _ = bw.WriteString("# timecode format v2\n")
	if len(m.FramePTSMS) > 0 {
		for _, pts := range m.FramePTSMS {
			_, _ = fmt.Fprintf(bw, "%d.000000\n", pts)
		}
	} else {
		n := m.FrameCount
		if n <= 0 {
			n = 1
		}
		for i := int64(0); i < n; i++ {
			t := float64(i) * 1000.0 * float64(m.FPSDen) / float64(max(int64(1), m.FPSNum))
			_, _ = fmt.Fprintf(bw, "%.6f\n", t)
		}
	}
	return bw.Flush()
}

// ParseTimecodesV2 loads a Matroska Timecodes v2 file into a sorted slice of ms timestamps.
func ParseTimecodesV2(r io.Reader) ([]int64, error) {
	sc := bufio.NewScanner(r)
	var out []int64
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		val, err := strconv.ParseFloat(line, 64)
		if err != nil {
			continue
		}
		out = append(out, int64(math.Round(val)))
	}
	return out, sc.Err()
}

// FrameYUV holds an I420 frame ready for MyGo Bitmap.UpdateYUV GPU upload.
type FrameYUV struct {
	FrameIndex int64
	PTSMS      int64
	Width      int
	Height     int
	Y, U, V    []byte
	StrideY    int
	StrideUV   int
}

// VideoDecoder manages hardware-accelerated exact-frame seeking, VFR/CFR timecode tables,
// HDR→SDR tone-mapping, and LRU YUV420p frame caching.
type VideoDecoder struct {
	mu           sync.Mutex
	meta         VideoMeta
	seekMu       sync.Mutex
	seekStream   *VideoStream
	seekNext     int64
	seekRevision uint64
	seekIdle     *time.Timer
	closed       bool
	revision     uint64
	cancelSeek   context.CancelFunc
	hasFile      bool
	toneMapHDR   bool
	previewW     int
	previewH     int
	letterbox    LetterboxConfig
	cache        map[int64]*FrameYUV
	order        []int64
	maxLRU       int
}

type packetTimecodeCacheEntry struct {
	Size      int64
	ModTime   int64
	Keyframes []int64
	PTS       []int64
	VFR       bool
}

var packetTimecodeCache = struct {
	sync.Mutex
	items map[string]packetTimecodeCacheEntry
}{items: make(map[string]packetTimecodeCacheEntry)}

var hardwareAccelCache struct {
	sync.Mutex
	path   string
	values []string
}

type ToolNotFoundError struct{ Name string }

func (e *ToolNotFoundError) Error() string {
	return fmt.Sprintf("未找到 %s。请重新安装或完整解压便携版，确认程序旁的 libs 文件夹内有 ffmpeg.exe 和 ffprobe.exe", e.Name)
}

// 诊断和实际运行共用相同顺序。工作目录不参与查找。
func MediaToolPath(base, name string) string {
	for _, dir := range []string{filepath.Join(base, "libs"), base, strings.TrimSpace(os.Getenv("SUBFORGE_FFMPEG_DIR"))} {
		if dir == "" || !filepath.IsAbs(dir) {
			continue
		}
		path := filepath.Join(dir, name+exeSuffix())
		if fileExists(path) {
			return path
		}
	}
	if path, err := exec.LookPath(name); err == nil && filepath.IsAbs(path) {
		return path
	}
	return ""
}

func mediaToolPath(name string) string {
	exe, _ := os.Executable()
	return MediaToolPath(filepath.Dir(exe), name)
}

func exeSuffix() string {
	if runtime.GOOS == "windows" {
		return ".exe"
	}
	return ""
}
func fileExists(path string) bool { st, err := os.Stat(path); return err == nil && !st.IsDir() }

func requireMediaTool(name string) error {
	if mediaToolPath(name) != "" {
		return nil
	}
	return &ToolNotFoundError{Name: name}
}

func safeLocalMediaInput(path string) (string, error) {
	p := strings.TrimSpace(path)
	if p == "" {
		return "", fmt.Errorf("empty media path")
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	// Prevent FFmpeg protocol/option injection (e.g., "-i", "http://...")
	if strings.HasPrefix(abs, "-") {
		abs = "./" + abs
	}
	return abs, nil
}

// DetectHardwareAccels queries FFmpeg for supported hardware video decoders on this machine.
func DetectHardwareAccels() []string {
	path := mediaToolPath("ffmpeg")
	if path == "" {
		return nil
	}
	hardwareAccelCache.Lock()
	defer hardwareAccelCache.Unlock()
	if path != hardwareAccelCache.path {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		out, err := mediaCommand(ctx, "ffmpeg", "-hide_banner", "-hwaccels").Output()
		if err != nil {
			return nil
		}
		hardwareAccelCache.path = path
		hardwareAccelCache.values = nil
		started := false
		for _, line := range strings.Split(string(out), "\n") {
			l := strings.TrimSpace(line)
			if l == "" {
				continue
			}
			if strings.HasPrefix(strings.ToLower(l), "hardware acceleration methods") {
				started = true
				continue
			}
			if started {
				hardwareAccelCache.values = append(hardwareAccelCache.values, l)
			}
		}
	}
	return append([]string(nil), hardwareAccelCache.values...)
}

// SelectBestHWAccel chooses the optimal native GPU decode backend for the current OS.
func SelectBestHWAccel(available []string) HWAccelMode {
	availSet := make(map[string]bool, len(available))
	for _, a := range available {
		availSet[strings.ToLower(a)] = true
	}
	var pref []HWAccelMode
	if runtime.GOOS == "windows" {
		pref = []HWAccelMode{HWAccelD3D11VA, HWAccelCUDA, HWAccelQSV, HWAccelDXVA2, HWAccelVulkan}
	} else {
		pref = []HWAccelMode{HWAccelCUDA, HWAccelVAAPI, HWAccelVulkan}
	}
	for _, p := range pref {
		if availSet[string(p)] {
			return p
		}
	}
	return HWAccelCPU
}

func NewDemoVideoDecoder() *VideoDecoder {
	best := HWAccelCPU
	return &VideoDecoder{
		meta: VideoMeta{
			Path:        "Demo_1080p_23.976fps.mkv",
			Container:   "matroska",
			Codec:       "hevc",
			Profile:     "Main 10",
			PixelFormat: "yuv420p10le",
			BitDepth:    10,
			Width:       1920,
			Height:      1080,
			SAR:         "1:1",
			DAR:         "16:9",
			FPSNum:      24000,
			FPSDen:      1001,
			AvgFPS:      23.976,
			FrameCount:  600,
			DurationMS:  25025,
			KeyframesMS: []int64{0, 1200, 4300, 7800, 11200, 16200, 20000},
			IsHDR:       false,
			HDRFormat:   "SDR",
			ColorMatrix: "BT.709",
			HWAccel:     best,
			DecoderName: "示例画面",
		},
		toneMapHDR: true,
		previewW:   640,
		previewH:   360,
		cache:      make(map[int64]*FrameYUV, 96),
		maxLRU:     96,
	}
}

// OpenVideo 为同步调用者准备完整时间表。
func OpenVideo(path string) (*VideoDecoder, error) {
	return OpenVideoWithHWAccel(path, HWAccelAuto)
}

func OpenVideoWithHWAccel(path string, requestedHW HWAccelMode) (*VideoDecoder, error) {
	v, err := OpenVideoPreview(context.Background(), path, requestedHW)
	if err == nil {
		v.IndexFrames(context.Background())
		if len(v.meta.AvailableHW) == 0 && (requestedHW == HWAccelAuto || requestedHW == "") {
			v.meta.AvailableHW = DetectHardwareAccels()
		}
	}
	return v, err
}

// OpenVideoPreview 只读取容器和轨道信息。界面可以先显示首帧，再建立时间表。
func OpenVideoPreview(ctx context.Context, path string, requestedHW HWAccelMode) (*VideoDecoder, error) {
	if err := requireMediaTool("ffprobe"); err != nil {
		return nil, err
	}
	if err := requireMediaTool("ffmpeg"); err != nil {
		return nil, err
	}
	safePath, err := safeLocalMediaInput(path)
	if err != nil {
		return nil, err
	}
	vd := &VideoDecoder{
		toneMapHDR: true,
		previewW:   640,
		previewH:   360,
		cache:      make(map[int64]*FrameYUV, 96),
		maxLRU:     96,
		hasFile:    true,
	}
	meta, err := probeFullMedia(ctx, safePath)
	if err != nil {
		return nil, fmt.Errorf("无法读取视频信息 · %w", err)
	}
	chosenHW := requestedHW
	var availHW []string
	if chosenHW == "" || chosenHW == HWAccelAuto {
		// 常见 H.264 预览的硬件初始化和回读开销较大，保留重负载片源的硬件解码。
		if meta.Codec == "h264" && meta.Width <= 1920 && meta.Height <= 1080 && meta.BitDepth <= 8 && !meta.IsHDR && meta.FPS() <= 30 && runtime.GOMAXPROCS(0) >= 8 {
			chosenHW = HWAccelCPU
		} else {
			availHW = DetectHardwareAccels()
			chosenHW = SelectBestHWAccel(availHW)
		}
	}
	meta.HWAccel = chosenHW
	meta.AvailableHW = availHW
	meta.DecoderName = decoderName(meta)
	vd.meta = meta
	return vd, nil
}

func decoderName(m VideoMeta) string {
	return fmt.Sprintf("FFmpeg %s/%d-bit · HW=%s", strings.ToUpper(m.Codec), m.BitDepth, m.HWAccel)
}

type ffprobeJSON struct {
	Format struct {
		StartTime  string `json:"start_time"`
		FormatName string `json:"format_name"`
		Duration   string `json:"duration"`
	} `json:"format"`
	Streams []struct {
		Index       int `json:"index"`
		Disposition struct {
			Picture int `json:"attached_pic"`
		} `json:"disposition"`
		CodecType      string            `json:"codec_type"`
		CodecName      string            `json:"codec_name"`
		Profile        string            `json:"profile"`
		PixFmt         string            `json:"pix_fmt"`
		Width          int               `json:"width"`
		Height         int               `json:"height"`
		SAR            string            `json:"sample_aspect_ratio"`
		DAR            string            `json:"display_aspect_ratio"`
		RFrameRate     string            `json:"r_frame_rate"`
		AvgFrameRate   string            `json:"avg_frame_rate"`
		NbFrames       string            `json:"nb_frames"`
		BitsPerRaw     string            `json:"bits_per_raw_sample"`
		ColorSpace     string            `json:"color_space"`
		ColorTransfer  string            `json:"color_transfer"`
		ColorPrimaries string            `json:"color_primaries"`
		Channels       int               `json:"channels"`
		SampleRate     string            `json:"sample_rate"`
		Tags           map[string]string `json:"tags"`
	} `json:"streams"`
	Chapters []struct {
		StartTime string            `json:"start_time"`
		EndTime   string            `json:"end_time"`
		Tags      map[string]string `json:"tags"`
	} `json:"chapters"`
}

func probeFullMedia(parent context.Context, path string) (VideoMeta, error) {
	if err := requireMediaTool("ffprobe"); err != nil {
		return VideoMeta{}, err
	}
	safePath, err := safeLocalMediaInput(path)
	if err != nil {
		return VideoMeta{}, err
	}
	ctx, cancel := context.WithTimeout(parent, 20*time.Second)
	defer cancel()
	cmd := mediaCommand(ctx, "ffprobe",
		"-v", "error",
		"-protocol_whitelist", "file",
		"-print_format", "json",
		"-show_entries", "format=format_name,start_time,duration:stream=index,codec_type,codec_name,profile,pix_fmt,width,height,sample_aspect_ratio,display_aspect_ratio,r_frame_rate,avg_frame_rate,nb_frames,bits_per_raw_sample,color_space,color_transfer,color_primaries,channels,sample_rate:stream_tags=language,title:stream_disposition=attached_pic:chapter=start_time,end_time:chapter_tags=title",
		"-i", safePath,
	)
	out, err := cmd.Output()
	if err != nil {
		return VideoMeta{}, err
	}
	var parsed ffprobeJSON
	if err := json.Unmarshal(out, &parsed); err != nil {
		return VideoMeta{}, err
	}

	meta := VideoMeta{
		Path:        path,
		Container:   parsed.Format.FormatName,
		Width:       1920,
		Height:      1080,
		FPSNum:      24000,
		FPSDen:      1001,
		BitDepth:    8,
		HDRFormat:   "SDR",
		ColorMatrix: "BT.709",
	}
	meta.startSeconds, _ = strconv.ParseFloat(parsed.Format.StartTime, 64)
	if sec, err := strconv.ParseFloat(parsed.Format.Duration, 64); err == nil && sec > 0 {
		meta.DurationMS = int64(math.Round(sec * 1000))
	}

	videoFound := false
	for _, st := range parsed.Streams {
		switch st.CodecType {
		case "video":
			if videoFound || st.Disposition.Picture != 0 || st.Width <= 0 || st.Height <= 0 {
				continue
			}
			videoFound = true
			meta.Codec = st.CodecName
			meta.Profile = st.Profile
			meta.PixelFormat = st.PixFmt
			if st.Width > 0 {
				meta.Width = st.Width
			}
			if st.Height > 0 {
				meta.Height = st.Height
			}
			meta.SAR = st.SAR
			meta.DAR = st.DAR
			meta.BitDepth = inferBitDepth(st.PixFmt, st.BitsPerRaw)

			if n, d, ok := parseRational(st.RFrameRate); ok {
				meta.FPSNum, meta.FPSDen = n, d
			}
			if n, d, ok := parseRational(st.AvgFrameRate); ok && d > 0 {
				meta.AvgFPS = float64(n) / float64(d)
			}
			if nf, err := strconv.ParseInt(st.NbFrames, 10, 64); err == nil && nf > 0 {
				meta.FrameCount = nf
			}
			meta.ColorPrimaries = st.ColorPrimaries
			meta.ColorTransfer = st.ColorTransfer
			if strings.Contains(st.ColorSpace, "2020") || strings.Contains(st.ColorPrimaries, "2020") {
				meta.ColorMatrix = "BT.2020"
			} else if strings.Contains(st.ColorSpace, "601") || strings.Contains(st.ColorSpace, "smpte170m") {
				meta.ColorMatrix = "BT.601"
			}
			switch st.ColorTransfer {
			case "smpte2084":
				meta.IsHDR = true
				meta.HDRFormat = "HDR10 (PQ / SMPTE 2084)"
			case "arib-std-b67":
				meta.IsHDR = true
				meta.HDRFormat = "HLG (ARIB STD-B67)"
			}
		case "audio":
			sr, _ := strconv.Atoi(st.SampleRate)
			meta.AudioStreams = append(meta.AudioStreams, AudioStreamInfo{
				Index:      st.Index,
				Codec:      st.CodecName,
				Channels:   st.Channels,
				SampleRate: sr,
				Language:   st.Tags["language"],
				Title:      st.Tags["title"],
			})
		case "subtitle":
			meta.SubtitleStreams = append(meta.SubtitleStreams, SubtitleStreamInfo{
				Index:    st.Index,
				Codec:    st.CodecName,
				Language: st.Tags["language"],
				Title:    st.Tags["title"],
			})
		}
	}

	if !videoFound {
		return VideoMeta{}, fmt.Errorf("文件中没有可播放的视频轨道")
	}
	for _, ch := range parsed.Chapters {
		sSec, _ := strconv.ParseFloat(ch.StartTime, 64)
		eSec, _ := strconv.ParseFloat(ch.EndTime, 64)
		meta.Chapters = append(meta.Chapters, ChapterInfo{
			StartMS: int64(math.Round(sSec * 1000)),
			EndMS:   int64(math.Round(eSec * 1000)),
			Title:   ch.Tags["title"],
		})
	}

	meta.IsVFR = likelyVariableRate(parsed)
	if meta.FrameCount <= 0 && meta.DurationMS > 0 {
		meta.FrameCount = int64(math.Round(meta.FPS() * float64(meta.DurationMS) / 1000))
	}
	return meta, nil
}

// 不根据平均帧率省略长片的时间戳。完成后统一替换只读切片。
func (v *VideoDecoder) IndexFrames(ctx context.Context) bool {
	m := v.Meta()
	if !v.hasFile || len(m.FramePTSMS) > 0 {
		return len(m.FramePTSMS) > 0
	}
	keys, pts, vfr := probePacketTimecodes(ctx, m.Path, m.startSeconds)
	if len(pts) == 0 || ctx.Err() != nil {
		return false
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.closed {
		return false
	}
	// 取消仍在用估算帧率定位的请求。首帧始终从片头读取，可继续使用。
	v.invalidateLocked()
	first := v.cache[0]
	clear(v.cache)
	v.order = nil
	if first != nil {
		v.cache[0] = first
		v.order = append(v.order, 0)
	}
	v.meta.KeyframesMS = keys
	v.meta.FramePTSMS = pts
	v.meta.FrameCount = int64(len(pts))
	v.meta.IsVFR = vfr
	if last := pts[len(pts)-1]; last > pts[0] {
		v.meta.AvgFPS = float64(len(pts)-1) * 1000 / float64(last-pts[0])
	}
	return true
}

func likelyVariableRate(parsed ffprobeJSON) bool {
	for _, st := range parsed.Streams {
		if st.CodecType != "video" || st.Disposition.Picture != 0 {
			continue
		}
		rn, rd, rok := parseRational(st.RFrameRate)
		an, ad, aok := parseRational(st.AvgFrameRate)
		if rok && aok && rd > 0 && ad > 0 {
			r := float64(rn) / float64(rd)
			a := float64(an) / float64(ad)
			if r > 0 && math.Abs(r-a)/r > 0.001 {
				return true
			}
		}
		return false
	}
	return false
}

// probePacketTimecodes scans video packet headers (no video decode!) to collect exact
// keyframe timestamps and full per-frame PTS for VFR detection & exact frame-to-ms mapping.
func probePacketTimecodes(parent context.Context, path string, startSeconds float64) (keyframesMS []int64, framePTSMS []int64, isVFR bool) {
	if err := requireMediaTool("ffprobe"); err != nil {
		return nil, nil, false
	}
	safePath, err := safeLocalMediaInput(path)
	if err != nil {
		return nil, nil, false
	}
	st, statErr := os.Stat(safePath)
	if statErr == nil {
		packetTimecodeCache.Lock()
		if cached, ok := packetTimecodeCache.items[safePath]; ok && cached.Size == st.Size() && cached.ModTime == st.ModTime().UnixNano() {
			packetTimecodeCache.Unlock()
			return append([]int64(nil), cached.Keyframes...), append([]int64(nil), cached.PTS...), cached.VFR
		}
		packetTimecodeCache.Unlock()
	}
	ctx, cancel := context.WithTimeout(parent, 5*time.Minute)
	defer cancel()
	cmd := mediaCommand(ctx, "ffprobe", "-v", "error", "-protocol_whitelist", "file", "-select_streams", "V:0", "-show_entries", "packet=pts_time,flags", "-of", "csv=p=0", "-i", safePath)
	pipe, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		return nil, nil, false
	}
	sc := bufio.NewScanner(pipe)
	for sc.Scan() {
		stamp, flags, _ := strings.Cut(sc.Text(), ",")
		sec, e := strconv.ParseFloat(stamp, 64)
		if e != nil {
			continue
		}
		ms := int64(math.Round((sec - startSeconds) * 1000))
		framePTSMS = append(framePTSMS, ms)
		if strings.HasPrefix(flags, "K") {
			keyframesMS = append(keyframesMS, ms)
		}
	}
	if sc.Err() != nil {
		cancel()
	}
	if cmd.Wait() != nil || sc.Err() != nil || len(framePTSMS) == 0 {
		return nil, nil, false
	}
	slices.Sort(framePTSMS)
	slices.Sort(keyframesMS)
	// 允许毫秒取整误差，同时识别 50/60 fps 混合片源。
	if len(framePTSMS) >= 4 {
		minDelta := int64(math.MaxInt64)
		maxDelta := int64(0)
		for i := 1; i < len(framePTSMS); i++ {
			d := framePTSMS[i] - framePTSMS[i-1]
			if d <= 0 {
				continue
			}
			if d < minDelta {
				minDelta = d
			}
			if d > maxDelta {
				maxDelta = d
			}
		}
		if maxDelta > minDelta+2 {
			isVFR = true
		}
	}
	if end, e := os.Stat(safePath); statErr == nil && e == nil && end.Size() == st.Size() && end.ModTime().Equal(st.ModTime()) && len(framePTSMS) <= 1000000 {
		packetTimecodeCache.Lock()
		if len(packetTimecodeCache.items) >= 4 {
			for key := range packetTimecodeCache.items {
				delete(packetTimecodeCache.items, key)
				break
			}
		}
		packetTimecodeCache.items[safePath] = packetTimecodeCacheEntry{Size: st.Size(), ModTime: st.ModTime().UnixNano(), Keyframes: append([]int64(nil), keyframesMS...), PTS: append([]int64(nil), framePTSMS...), VFR: isVFR}
		packetTimecodeCache.Unlock()
	}
	return keyframesMS, framePTSMS, isVFR
}

func inferBitDepth(pixFmt, bitsPerRaw string) int {
	if b, err := strconv.Atoi(bitsPerRaw); err == nil && b > 0 {
		return b
	}
	p := strings.ToLower(pixFmt)
	switch {
	case strings.Contains(p, "12le") || strings.Contains(p, "12be") || strings.Contains(p, "p12"):
		return 12
	case strings.Contains(p, "10le") || strings.Contains(p, "10be") || strings.Contains(p, "p010") || strings.Contains(p, "10"):
		return 10
	default:
		return 8
	}
}

func parseRational(s string) (int64, int64, bool) {
	p := strings.Split(strings.TrimSpace(s), "/")
	if len(p) != 2 {
		return 0, 0, false
	}
	n, err1 := strconv.ParseInt(p[0], 10, 64)
	d, err2 := strconv.ParseInt(p[1], 10, 64)
	if err1 != nil || err2 != nil || n <= 0 || d <= 0 {
		return 0, 0, false
	}
	return n, d, true
}

func (v *VideoDecoder) Meta() VideoMeta {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.meta
}

func (v *VideoDecoder) SetToneMapHDR(enabled bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.toneMapHDR == enabled {
		return
	}
	v.invalidateLocked()
	v.toneMapHDR = enabled
	v.cache = make(map[int64]*FrameYUV)
	v.order = nil
}

// SetLetterbox configures vertical black-bar padding (16:9, 16:10, 4:3, or manual top/bottom px)
// and invalidates the 96-frame LRU cache so preview frames immediately reflect the new aspect ratio.
func (v *VideoDecoder) SetLetterbox(cfg LetterboxConfig) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if cfg.Mode == "" {
		cfg.Mode = LetterboxNone
	}
	if v.letterbox == cfg {
		return
	}
	v.invalidateLocked()
	v.letterbox = cfg
	v.cache = make(map[int64]*FrameYUV, max(96, v.maxLRU))
	v.order = nil
}

// Letterbox returns the active vertical black-bar padding configuration.
func (v *VideoDecoder) Letterbox() LetterboxConfig {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.letterbox
}

// EffectiveResolution returns the padded video dimensions and top/bottom black-bar heights in source pixels.
func (v *VideoDecoder) EffectiveResolution() (effW, effH, topPx, bottomPx int) {
	v.mu.Lock()
	defer v.mu.Unlock()
	topPx, bottomPx, effW, effH = ComputeLetterboxPadding(v.meta.Width, v.meta.Height, v.letterbox)
	return effW, effH, topPx, bottomPx
}

// CacheLen returns the current number of decoded YUV frames held in the LRU cache.
func (v *VideoDecoder) CacheLen() int {
	v.mu.Lock()
	defer v.mu.Unlock()
	return len(v.cache)
}

func (v *VideoDecoder) invalidateLocked() {
	v.revision++
	if v.cancelSeek != nil {
		v.cancelSeek()
		v.cancelSeek = nil
	}
}

func (v *VideoDecoder) CachedFrame(idx int64) *FrameYUV {
	v.mu.Lock()
	defer v.mu.Unlock()
	f := v.cache[idx]
	if f != nil && v.order[len(v.order)-1] != idx {
		if i := slices.Index(v.order, idx); i >= 0 {
			copy(v.order[i:], v.order[i+1:])
			v.order[len(v.order)-1] = idx
		}
	}
	return f
}

func (v *VideoDecoder) IsFile() bool { return v.hasFile }

func (v *VideoDecoder) DecodeFrame(frameIdx int64) (*FrameYUV, error) {
	if f := v.CachedFrame(frameIdx); f != nil {
		return f, nil
	}
	v.seekMu.Lock()
	defer v.seekMu.Unlock()
	if f := v.CachedFrame(frameIdx); f != nil {
		return f, nil
	}
	v.mu.Lock()
	if v.closed {
		v.mu.Unlock()
		return nil, os.ErrClosed
	}
	revision := v.revision
	var frame *FrameYUV
	if !v.hasFile {
		frame = v.synthYUVFrame(frameIdx)
		v.mu.Unlock()
	} else {
		v.mu.Unlock()
		var err error
		frame, err = v.seekFrame(frameIdx, revision)
		if err != nil {
			v.mu.Lock()
			stale := v.revision != revision
			v.mu.Unlock()
			if stale {
				return nil, context.Canceled
			}
			return nil, fmt.Errorf("第 %d 帧解码失败：%w", frameIdx, err)
		}
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if revision != v.revision {
		return nil, context.Canceled
	}
	if v.maxLRU <= 0 {
		v.maxLRU = 96
	}
	v.cache[frameIdx] = frame
	v.order = append(v.order, frameIdx)
	if len(v.order) > v.maxLRU {
		evict := v.order[0]
		v.order = v.order[1:]
		delete(v.cache, evict)
	}
	return frame, nil
}

func (v *VideoDecoder) previewDimensionsLocked() (int, int) {
	w := v.previewW
	if w <= 0 {
		w = 640
	}
	_, _, effW, effH := ComputeLetterboxPadding(v.meta.Width, v.meta.Height, v.letterbox)
	if effW <= 0 || effH <= 0 {
		return 640, 360
	}
	h := roundEvenInt(int(math.Round(float64(w) * float64(effH) / float64(effW))))
	if h < 120 {
		h = 120
	}
	if h > 720 {
		h = 720
	}
	return roundEvenInt(w), h
}

// 相邻定位复用解码进程。只预读到请求位置，暂停后关闭管道释放文件。
func (v *VideoDecoder) seekFrame(idx int64, revision uint64) (*FrameYUV, error) {
	if v.seekIdle != nil {
		v.seekIdle.Stop()
		v.seekIdle = nil
	}
	if v.seekStream != nil && (v.seekRevision != revision || idx < v.seekNext || idx-v.seekNext > 8) {
		v.releaseSeek()
	}
	if v.seekStream == nil {
		v.mu.Lock()
		if v.revision != revision {
			v.mu.Unlock()
			return nil, context.Canceled
		}
		ctx, cancel := context.WithCancel(context.Background())
		v.cancelSeek = cancel
		v.mu.Unlock()
		stream, err := v.OpenStreamContext(ctx, idx)
		if err != nil {
			cancel()
			return nil, err
		}
		v.seekStream, v.seekNext, v.seekRevision = stream, idx, revision
	}
	for {
		f, err := v.seekStream.NextFrame()
		if err != nil {
			v.releaseSeek()
			return nil, err
		}
		v.seekNext = f.FrameIndex + 1
		if f.FrameIndex >= idx {
			var idle *time.Timer
			idle = time.AfterFunc(2*time.Second, func() {
				v.seekMu.Lock()
				defer v.seekMu.Unlock()
				if v.seekIdle == idle {
					v.releaseSeek()
				}
			})
			v.seekIdle = idle
			return f, nil
		}
	}
}

func (v *VideoDecoder) releaseSeek() {
	if v.seekIdle != nil {
		v.seekIdle.Stop()
		v.seekIdle = nil
	}
	v.mu.Lock()
	if v.cancelSeek != nil {
		v.cancelSeek()
		v.cancelSeek = nil
	}
	v.mu.Unlock()
	if v.seekStream != nil {
		v.seekStream.Close()
		v.seekStream = nil
	}
}

//go:embed dusk.jpg
var duskJPEG []byte

var demoBackdrop = sync.OnceValue(func() *image.YCbCr {
	img, err := jpeg.Decode(bytes.NewReader(duskJPEG))
	if err != nil {
		panic(err)
	}
	return img.(*image.YCbCr)
})

func (v *VideoDecoder) synthYUVFrame(frameIdx int64) *FrameYUV {
	const w, h = 640, 360
	const hw = w / 2
	yBuf, uBuf, vBuf := make([]byte, w*h), make([]byte, w*h/4), make([]byte, w*h/4)
	src := demoBackdrop()
	for y := 0; y < h; y++ {
		offset := 0
		if y > 226 {
			offset = int(math.Round(math.Sin(float64(frameIdx)*.067+float64(y)*.51) * float64(y-226) * .018))
		}
		for x := 0; x < w; x++ {
			pixel := src.YCbCrAt(max(0, min(1279, x*2+offset)), y*2)
			yBuf[y*w+x] = byte(16 + 219*int(pixel.Y)/255)
			if (x|y)&1 == 0 {
				idx := (y/2)*hw + x/2
				uBuf[idx] = pixel.Cb
				vBuf[idx] = pixel.Cr
			}
		}
	}
	baseFrame := &FrameYUV{
		FrameIndex: frameIdx,
		PTSMS:      v.meta.TimeAtFrame(frameIdx),
		Width:      w,
		Height:     h,
		Y:          yBuf,
		U:          uBuf,
		V:          vBuf,
		StrideY:    w,
		StrideUV:   hw,
	}
	return ApplyYUVLetterbox(baseFrame, v.meta.Width, v.meta.Height, v.letterbox)
}

func (v *VideoDecoder) Close() error {
	v.mu.Lock()
	v.closed = true
	v.invalidateLocked()
	v.cache = nil
	v.order = nil
	v.mu.Unlock()
	v.seekMu.Lock()
	v.releaseSeek()
	v.seekMu.Unlock()
	return nil
}

// ExtractPCM16kMono decodes audio stream audioIdx (0 = first audio track) from any video/audio file
// into 16 kHz mono float32 PCM for waveform, FFT spectrogram, Sushi sync, and Qwen3-ASR.
func ExtractPCM16kMono(mediaPath string) ([]float32, error) {
	return ExtractPCMStream(mediaPath, 0, 16000)
}

func ExtractPCMStream(mediaPath string, audioStreamIndex int, sampleRate int) ([]float32, error) {
	return ExtractPCMContext(context.Background(), mediaPath, audioStreamIndex, sampleRate, 0)
}

func ExtractPCMContext(parent context.Context, mediaPath string, audioStreamIndex, sampleRate int, durationMS int64) ([]float32, error) {
	if err := requireMediaTool("ffmpeg"); err != nil {
		return nil, err
	}
	safePath, err := safeLocalMediaInput(mediaPath)
	if err != nil {
		return nil, err
	}
	if sampleRate <= 0 {
		sampleRate = 16000
	}
	ctx, cancel := context.WithTimeout(parent, 30*time.Minute)
	defer cancel()
	cmd := mediaCommand(ctx, "ffmpeg",
		"-nostdin", "-v", "error", "-vn", "-sn", "-dn",
		"-protocol_whitelist", "file",
		"-i", safePath,
		"-map", fmt.Sprintf("0:a:%d", max(0, audioStreamIndex)),
		"-ac", "1",
		"-ar", strconv.Itoa(sampleRate),
		"-f", "f32le",
		"pipe:1",
	)
	// 仅保留浮点采样，分块转换，避免同时持有整条音轨的两份副本。
	pipe, err := startMediaPipe(cmd)
	if err != nil {
		return nil, err
	}
	defer pipe.Close()
	// 限制首次分配。收到足够多的实际采样后，再为长片预留剩余空间。
	expected := min(int64(128<<20), min(max(int64(0), durationMS), int64(3*60*60*1000))*int64(sampleRate)/1000+8192)
	capacity := min(int64(16<<20), expected)
	samples := make([]float32, 0, capacity)
	var buf [65536]byte
	for {
		n, e := io.ReadFull(pipe, buf[:])
		if n%4 != 0 {
			cancel()
			cmd.Wait()
			return nil, io.ErrUnexpectedEOF
		}
		if int64(len(samples)+n/4) > capacity && capacity < expected {
			samples = slices.Grow(samples, int(expected)-len(samples))
			capacity = expected
		}
		for i := 0; i < n; i += 4 {
			samples = append(samples, math.Float32frombits(binary.LittleEndian.Uint32(buf[i:])))
		}
		if e != nil {
			if e != io.EOF && e != io.ErrUnexpectedEOF {
				cancel()
				cmd.Wait()
				return nil, e
			}
			break
		}
	}
	if err := cmd.Wait(); err != nil {
		return nil, err
	}
	return samples, nil
}

// ExtractEmbeddedSubtitle demuxes an embedded subtitle stream (ASS/SRT/SUP) from MKV/MP4 into bytes.
func ExtractEmbeddedSubtitle(mediaPath string, subStreamIndex int, format string) ([]byte, error) {
	if err := requireMediaTool("ffmpeg"); err != nil {
		return nil, err
	}
	safePath, err := safeLocalMediaInput(mediaPath)
	if err != nil {
		return nil, err
	}
	if format == "" {
		format = "ass"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := mediaCommand(ctx, "ffmpeg",
		"-nostdin", "-v", "error", "-vn", "-an", "-dn",
		"-protocol_whitelist", "file",
		"-i", safePath,
		"-map", fmt.Sprintf("0:s:%d", max(0, subStreamIndex)),
		"-f", format,
		"pipe:1",
	)
	return cmd.Output()
}

func clampByte(v float64) byte {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return byte(v)
}

func mediaCommand(ctx context.Context, name string, args ...string) *exec.Cmd {
	path := mediaToolPath(name)
	cmd := exec.CommandContext(ctx, path, args...)
	if path == "" {
		cmd.Err = &ToolNotFoundError{Name: name}
	}
	hideProcess(cmd)
	return cmd
}
