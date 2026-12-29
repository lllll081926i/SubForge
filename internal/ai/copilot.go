// SPDX-License-Identifier: GPL-3.0-or-later
// Package ai implements SubForge's built-in Multimodal AI Subtitle Copilot:
//   - VLM Sign Typesetter: inspects the current video frame (JPEG base64) using any
//     OpenAI/Qwen-VL/Ollama/vLLM compatible vision model to detect on-screen signs/text
//     and emit positioned ASS typesetting drafts.
//   - Semantic Subtitle Polisher: refines dialogue lines with glossary consistency,
//     reading-speed (CPS) compression, and Scenarist-safe line breaking while preserving ASS tags.
package ai

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/subforge/subforge/internal/ass"
	"github.com/subforge/subforge/internal/media"
)

// CopilotConfig configures any OpenAI-compatible local or cloud LLM/VLM endpoint
// (e.g. Ollama http://127.0.0.1:11434/v1, vLLM, LM Studio, DashScope Qwen-VL, Gemini).
type CopilotConfig struct {
	Endpoint string // e.g. "http://127.0.0.1:11434/v1"
	Model    string // e.g. "qwen2.5vl:7b" or "qwen3-vl-8b"
	APIKey   string
}

type SignDetection struct {
	Text     string  `json:"text"`
	X        float64 `json:"x"`
	Y        float64 `json:"y"`
	FontSize float64 `json:"font_size"`
	ColorHex string  `json:"color_hex"`
	RotZ     float64 `json:"rot_z"`
}

type PolishedLine struct {
	ID   uint64 `json:"id"`
	Text string `json:"text"`
}

// FrameYUVToJPEG encodes a decoded YUV420p video preview frame into a compact JPEG for VLM analysis
// using stdlib image.YCbCr directly (zero RGBA conversion, ~10x faster, strict plane bounds checks).
func FrameYUVToJPEG(frame *media.FrameYUV, quality int) ([]byte, error) {
	if frame == nil || frame.Width <= 0 || frame.Height <= 0 {
		return nil, fmt.Errorf("empty YUV frame")
	}
	if frame.StrideY < frame.Width || frame.StrideUV < (frame.Width+1)/2 {
		return nil, fmt.Errorf("invalid YUV strides: strideY=%d strideUV=%d for %dx%d", frame.StrideY, frame.StrideUV, frame.Width, frame.Height)
	}
	needY := (frame.Height-1)*frame.StrideY + frame.Width
	uvH := (frame.Height + 1) / 2
	uvW := (frame.Width + 1) / 2
	needUV := (uvH-1)*frame.StrideUV + uvW
	if len(frame.Y) < needY || len(frame.U) < needUV || len(frame.V) < needUV {
		return nil, fmt.Errorf("truncated YUV planes: Y=%d/%d U=%d/%d V=%d/%d", len(frame.Y), needY, len(frame.U), needUV, len(frame.V), needUV)
	}
	if quality <= 0 || quality > 100 {
		quality = 82
	}
	ycbcr := &image.YCbCr{
		Y:              frame.Y,
		Cb:             frame.U,
		Cr:             frame.V,
		YStride:        frame.StrideY,
		CStride:        frame.StrideUV,
		SubsampleRatio: image.YCbCrSubsampleRatio420,
		Rect:           image.Rect(0, 0, frame.Width, frame.Height),
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, ycbcr, &jpeg.Options{Quality: quality}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// GenerateSignsFromYUV sends the current video frame to a Vision Language Model (Qwen-VL / Gemini / GPT-4o)
// and converts detected on-screen signs into ready-to-edit ASS events on canvasW x canvasH.
func GenerateSignsFromYUV(ctx context.Context, frame *media.FrameYUV, canvasW, canvasH int, startMS, endMS int64, cfg CopilotConfig) ([]*ass.Event, error) {
	if strings.TrimSpace(cfg.Endpoint) == "" {
		return nil, fmt.Errorf("copilot endpoint is empty")
	}
	if canvasW <= 0 || canvasH <= 0 {
		canvasW, canvasH = 1920, 1080
	}
	jpg, err := FrameYUVToJPEG(frame, 82)
	if err != nil {
		return nil, err
	}
	dataURI := "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(jpg)

	prompt := fmt.Sprintf(
		"Detect all on-screen signs/banners/phone text in this %dx%d anime/video frame. Return ONLY a JSON array of objects with fields: text (Chinese translation), x (0..%d), y (0..%d), font_size (24..120), color_hex (#RRGGBB), rot_z (-45..45).",
		canvasW, canvasH, canvasW, canvasH,
	)

	payload := map[string]any{
		"model":       defaultStr(cfg.Model, "qwen2.5vl:7b"),
		"temperature": 0.1,
		"messages": []map[string]any{
			{
				"role": "user",
				"content": []map[string]any{
					{"type": "text", "text": prompt},
					{"type": "image_url", "image_url": map[string]any{"url": dataURI}},
				},
			},
		},
	}

	reply, err := postChatCompletions(ctx, cfg, payload)
	if err != nil {
		return nil, err
	}
	cleaned := extractJSONBlock(reply)
	var signs []SignDetection
	if err := json.Unmarshal([]byte(cleaned), &signs); err != nil {
		return nil, fmt.Errorf("parse VLM sign JSON: %w (raw=%q)", err, reply)
	}

	if endMS <= startMS {
		endMS = startMS + 3000
	}
	events := make([]*ass.Event, 0, len(signs))
	for _, sg := range signs {
		safeText := sanitizeASSSignText(sg.Text)
		if safeText == "" {
			continue
		}
		fs := sg.FontSize
		if fs <= 0 || fs > 300 {
			fs = 42
		}
		assCol := hexToASS(sg.ColorHex)
		raw := fmt.Sprintf(`{\an5\pos(%.0f,%.0f)\fs%.0f\1c%s\frz%.1f\blur1.2}%s`,
			sg.X, sg.Y, fs, assCol, sg.RotZ, safeText)
		events = append(events, &ass.Event{
			ID:      ass.NewEventID(),
			Layer:   1,
			StartMS: startMS,
			EndMS:   endMS,
			Style:   "Sign_Top",
			Actor:   "VLM_Sign",
			RawText: raw,
		})
	}
	return events, nil
}

// PolishSubtitles asks a local or cloud LLM to polish/translate selected subtitle lines
// under glossary consistency and Scenarist CPS constraints while keeping ASS tags intact.
func PolishSubtitles(ctx context.Context, events []*ass.Event, glossary string, maxCPS float64, cfg CopilotConfig) ([]PolishedLine, error) {
	if strings.TrimSpace(cfg.Endpoint) == "" {
		return nil, fmt.Errorf("copilot endpoint is empty")
	}
	if len(events) == 0 {
		return nil, nil
	}
	if maxCPS <= 0 {
		maxCPS = 18.0
	}

	type inLine struct {
		ID   uint64 `json:"id"`
		DurS float64 `json:"dur_s"`
		Text string `json:"text"`
	}
	input := make([]inLine, 0, len(events))
	for _, ev := range events {
		input = append(input, inLine{
			ID:   ev.ID,
			DurS: float64(ev.DurationMS()) / 1000.0,
			Text: ev.RawText,
		})
	}
	inJSON, _ := json.Marshal(input)
	prompt := fmt.Sprintf(
		"You are an expert fansub/Blu-ray subtitle editor. Polish these ASS lines for natural Chinese phrasing, enforce glossary (%s), keep reading speed <= %.1f chars/sec, and strictly preserve all {...} ASS override tags. Return ONLY a JSON array of {\"id\": number, \"text\": string}.\nInput:\n%s",
		glossary, maxCPS, string(inJSON),
	)

	payload := map[string]any{
		"model":       defaultStr(cfg.Model, "qwen3:8b"),
		"temperature": 0.2,
		"messages": []map[string]any{
			{"role": "user", "content": prompt},
		},
	}

	reply, err := postChatCompletions(ctx, cfg, payload)
	if err != nil {
		return nil, err
	}
	var out []PolishedLine
	if err := json.Unmarshal([]byte(extractJSONBlock(reply)), &out); err != nil {
		return nil, fmt.Errorf("parse LLM polish JSON: %w (raw=%q)", err, reply)
	}
	for i := range out {
		out[i].Text = sanitizeASSLineNewlines(out[i].Text)
	}
	return out, nil
}

func postChatCompletions(ctx context.Context, cfg CopilotConfig, payload map[string]any) (string, error) {
	url := strings.TrimRight(strings.TrimSpace(cfg.Endpoint), "/")
	if !strings.HasSuffix(url, "/chat/completions") {
		if strings.HasSuffix(url, "/v1") {
			url += "/chat/completions"
		} else {
			url += "/v1/chat/completions"
		}
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	if cfg.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+cfg.APIKey)
	}
	client := &http.Client{Timeout: 60 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("copilot HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var parsed struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return "", err
	}
	if len(parsed.Choices) == 0 {
		return "", fmt.Errorf("empty copilot response")
	}
	return parsed.Choices[0].Message.Content, nil
}

func extractJSONBlock(s string) string {
	s = strings.TrimSpace(s)
	if idx := strings.Index(s, "["); idx >= 0 {
		if end := strings.LastIndex(s, "]"); end > idx {
			return s[idx : end+1]
		}
	}
	return s
}

func hexToASS(h string) string {
	h = strings.TrimPrefix(strings.TrimSpace(h), "#")
	if len(h) != 6 {
		return "&HFFFFFF&"
	}
	for i := 0; i < 6; i++ {
		c := h[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return "&HFFFFFF&"
		}
	}
	return strings.ToUpper("&H" + h[4:6] + h[2:4] + h[0:2] + "&")
}

func sanitizeASSSignText(s string) string {
	s = sanitizeASSLineNewlines(s)
	s = strings.ReplaceAll(s, "{", "｛")
	s = strings.ReplaceAll(s, "}", "｝")
	return strings.TrimSpace(s)
}

func sanitizeASSLineNewlines(s string) string {
	s = strings.ReplaceAll(s, "\r\n", `\N`)
	s = strings.ReplaceAll(s, "\r", `\N`)
	s = strings.ReplaceAll(s, "\n", `\N`)
	return s
}

func defaultStr(v, def string) string {
	if strings.TrimSpace(v) == "" {
		return def
	}
	return v
}
