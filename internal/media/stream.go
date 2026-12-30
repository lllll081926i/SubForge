// SPDX-License-Identifier: GPL-3.0-or-later
package media

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sort"
	"strings"
	"sync"
	"time"
)

// VideoStream 复用同一个解码进程，供顺播和逐帧定位使用。
type VideoStream struct {
	mu          sync.Mutex
	decoder     *VideoDecoder
	ctx         context.Context
	cmd         *exec.Cmd
	stdout      io.ReadCloser
	readTimeout *time.Timer
	width       int
	height      int
	curFrame    int64
	active      bool
	pending     *FrameYUV
}

// OpenStream opens a persistent sequential video stream starting at startFrame,
// verifying the first decoded frame so unavailable GPU HWAccels fall back to CPU seamlessly.
func (v *VideoDecoder) OpenStream(startFrame int64) (*VideoStream, error) {
	return v.OpenStreamContext(context.Background(), startFrame)
}

func (v *VideoDecoder) OpenStreamContext(ctx context.Context, startFrame int64) (*VideoStream, error) {
	v.mu.Lock()
	if v.closed {
		v.mu.Unlock()
		return nil, io.EOF
	}
	meta := v.meta
	w, h := v.previewDimensionsLocked()
	hasFile := v.hasFile
	toneMap := v.toneMapHDR
	lb := v.letterbox
	v.mu.Unlock()

	if w <= 0 || h <= 0 {
		w, h = 640, 360
	}
	st := &VideoStream{
		decoder:  v,
		ctx:      ctx,
		width:    w,
		height:   h,
		curFrame: max(int64(0), startFrame),
	}
	if !hasFile {
		st.active = true
		return st, nil
	}

	tryMode := func(hw HWAccelMode) error {
		if err := st.startFFmpeg(meta, toneMap, lb, hw); err != nil {
			return err
		}
		fr, err := st.readFrameLocked()
		if err != nil {
			_ = st.closeLocked()
			return err
		}
		st.pending = fr
		return nil
	}

	err := tryMode(meta.HWAccel)
	if err != nil && ctx.Err() == nil && meta.HWAccel != HWAccelCPU {
		err = tryMode(HWAccelCPU)
		if err == nil {
			v.mu.Lock()
			v.meta.HWAccel = HWAccelCPU
			v.meta.DecoderName = decoderName(v.meta)
			v.mu.Unlock()
		}
	}
	if err != nil {
		return nil, err
	}
	return st, nil
}

func (s *VideoStream) startFFmpeg(meta VideoMeta, toneMap bool, lb LetterboxConfig, hw HWAccelMode) error {
	// 毫秒值四舍五入后可能晚于真实 PTS。向前留半毫秒，防止跳过目标帧。
	sec := max(0, (float64(meta.TimeAtFrame(s.curFrame))-0.5)/1000)
	padVF := BuildFFmpegLetterboxVF(meta.Width, meta.Height, lb)
	prefix := ""
	if padVF != "" {
		prefix = padVF + ","
	}
	vf := fmt.Sprintf("%sscale=%d:%d:flags=bilinear,format=yuv420p", prefix, s.width, s.height)
	if meta.IsHDR && toneMap {
		vf = fmt.Sprintf("%sscale=%d:%d:flags=bilinear,zscale=t=linear:npl=100,format=gbrpf32le,tonemap=hable,zscale=p=bt709:t=bt709:m=bt709:r=tv,format=yuv420p", prefix, s.width, s.height)
	}
	args := []string{"-nostdin", "-v", "error", "-protocol_whitelist", "file", "-filter_threads", "2", "-an", "-sn", "-dn"}
	if hw != "" && hw != HWAccelCPU && hw != HWAccelAuto {
		args = append(args, "-hwaccel", string(hw))
	}
	// MPEG-TS 没有容器级关键帧索引，直接跳转会丢掉目标 GOP。
	// 先定位到前一个关键帧之前，再由输出端丢弃预卷画面。
	preRoll := 0.0
	if strings.Contains(meta.Container, "mpegts") {
		keys := meta.KeyframesMS
		i := sort.Search(len(keys), func(i int) bool { return keys[i] > meta.TimeAtFrame(s.curFrame) })
		start := 0.0
		if i > 1 {
			start = max(0, float64(keys[i-2])/1000-0.25)
		} else if len(keys) == 0 {
			start = max(0, sec-5)
		}
		preRoll = sec - start
		sec = start
	}
	if sec > 0 {
		args = append(args, "-ss", fmt.Sprintf("%.6f", sec))
	}
	args = append(args, "-i", meta.Path)
	if preRoll > 0 {
		args = append(args, "-ss", fmt.Sprintf("%.6f", preRoll))
	}
	args = append(args,
		"-map", "0:V:0", "-fps_mode", "passthrough", "-vf", vf,
		"-threads:v", "1", "-f", "rawvideo",
		"-pix_fmt", "yuv420p",
		"pipe:1",
	)
	cmd := mediaCommand(s.ctx, "ffmpeg", args...)
	pipe, err := startMediaPipe(cmd)
	if err != nil {
		return err
	}
	s.cmd = cmd
	s.stdout = pipe
	s.active = true
	return nil
}

// NextFrame 按显示顺序读取一帧 YUV420p。
func (s *VideoStream) NextFrame() (*FrameYUV, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pending != nil {
		fr := s.pending
		s.pending = nil
		return fr, nil
	}
	return s.readFrameLocked()
}

func (s *VideoStream) readFrameLocked() (*FrameYUV, error) {
	if !s.active {
		return nil, io.EOF
	}
	if s.stdout == nil {
		s.decoder.mu.Lock()
		f := s.decoder.synthYUVFrame(s.curFrame)
		s.decoder.mu.Unlock()
		s.curFrame++
		return f, nil
	}
	ySize := s.width * s.height
	uvSize := (s.width / 2) * (s.height / 2)
	buf := make([]byte, ySize+2*uvSize)
	pipe := s.stdout
	if s.readTimeout == nil {
		process := s.cmd.Process
		s.readTimeout = time.AfterFunc(20*time.Second, func() { _ = process.Kill() })
	} else {
		s.readTimeout.Reset(20 * time.Second)
	}
	_, err := io.ReadFull(pipe, buf)
	s.readTimeout.Stop()
	if err != nil {
		s.active = false
		return nil, err
	}
	idx := s.curFrame
	s.curFrame++
	return &FrameYUV{
		FrameIndex: idx,
		PTSMS:      s.decoder.Meta().TimeAtFrame(idx),
		Width:      s.width,
		Height:     s.height,
		Y:          buf[:ySize],
		U:          buf[ySize : ySize+uvSize],
		V:          buf[ySize+uvSize : ySize+2*uvSize],
		StrideY:    s.width,
		StrideUV:   s.width / 2,
	}, nil
}

func (s *VideoStream) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closeLocked()
}

func (s *VideoStream) closeLocked() error {
	s.active = false
	s.pending = nil
	s.readTimeout = nil
	if s.stdout != nil {
		_ = s.stdout.Close()
		s.stdout = nil
	}
	if s.cmd != nil && s.cmd.Process != nil {
		_ = s.cmd.Process.Kill()
		_ = s.cmd.Wait()
		s.cmd = nil
	}
	return nil
}

func startMediaPipe(cmd *exec.Cmd) (*os.File, error) {
	reader, writer, err := mediaPipe()
	if err != nil {
		return nil, err
	}
	cmd.Stdout = writer
	err = cmd.Start()
	writer.Close()
	if err != nil {
		reader.Close()
		return nil, err
	}
	return reader, nil
}
