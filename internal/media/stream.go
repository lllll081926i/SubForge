// SPDX-License-Identifier: GPL-3.0-or-later
package media

import (
	"context"
	"fmt"
	"io"
	"os/exec"
	"sync"
)

// VideoStream maintains a persistent continuous FFmpeg decoding pipe (with hardware acceleration
// and optional HDR->SDR tone-mapping) so real-time 24/60fps playback and forward scrubbing run
// at <5ms/frame without spawning a new process per frame.
type VideoStream struct {
	mu       sync.Mutex
	decoder  *VideoDecoder
	cmd      *exec.Cmd
	stdout   io.ReadCloser
	width    int
	height   int
	curFrame int64
	active   bool
	pending  *FrameYUV
}

// OpenStream opens a persistent sequential video stream starting at startFrame,
// verifying the first decoded frame so unavailable GPU HWAccels fall back to CPU seamlessly.
func (v *VideoDecoder) OpenStream(startFrame int64) (*VideoStream, error) {
	v.mu.Lock()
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

	if err := tryMode(meta.HWAccel); err != nil {
		if meta.HWAccel != HWAccelCPU {
			if err2 := tryMode(HWAccelCPU); err2 != nil {
				return nil, err2
			}
		} else {
			return nil, err
		}
	}
	return st, nil
}

func (s *VideoStream) startFFmpeg(meta VideoMeta, toneMap bool, lb LetterboxConfig, hw HWAccelMode) error {
	sec := float64(meta.TimeAtFrame(s.curFrame)) / 1000.0
	padVF := BuildFFmpegLetterboxVF(meta.Width, meta.Height, lb)
	prefix := ""
	if padVF != "" {
		prefix = padVF + ","
	}
	vf := fmt.Sprintf("%sscale=%d:%d:flags=bilinear,format=yuv420p", prefix, s.width, s.height)
	if meta.IsHDR && toneMap {
		vf = fmt.Sprintf("%sscale=%d:%d:flags=bilinear,zscale=t=linear:npl=100,format=gbrpf32le,tonemap=hable,zscale=p=bt709:t=bt709:m=bt709:r=tv,format=yuv420p", prefix, s.width, s.height)
	}
	args := []string{"-v", "error"}
	if hw != "" && hw != HWAccelCPU && hw != HWAccelAuto {
		args = append(args, "-hwaccel", string(hw))
	}
	args = append(args,
		"-ss", fmt.Sprintf("%.4f", sec),
		"-i", meta.Path,
		"-vf", vf,
		"-f", "rawvideo",
		"-pix_fmt", "yuv420p",
		"pipe:1",
	)
	cmd := mediaCommand(context.Background(), "ffmpeg", args...)
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	s.cmd = cmd
	s.stdout = pipe
	s.active = true
	return nil
}

// NextFrame reads the next decoded YUV420p frame directly from the persistent pipe (~2-5ms/frame).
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
	if _, err := io.ReadFull(s.stdout, buf); err != nil {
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
