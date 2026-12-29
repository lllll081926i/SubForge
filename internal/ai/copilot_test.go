// SPDX-License-Identifier: GPL-3.0-or-later
package ai_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/subforge/subforge/internal/ai"
	"github.com/subforge/subforge/internal/ass"
	"github.com/subforge/subforge/internal/media"
)

func TestVLMSignTypesetterAndLLMPolisher(t *testing.T) {
	var sawJPEG bool
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		body := string(raw)
		w.Header().Set("Content-Type", "application/json")
		if strings.Contains(body, "data:image/jpeg;base64,") {
			sawJPEG = true
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{{
					"message": map[string]any{
						"content": `[{"text":"观星台入口","x":1320,"y":240,"font_size":48,"color_hex":"#38BDF8","rot_z":-6.5}]`,
					},
				}},
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{
				"message": map[string]any{
					"content": `[{"id":1,"text":"{\\fad(200,200)}星海就在前方！"}]`,
				},
			}},
		})
	}))
	defer ts.Close()

	vid := media.NewDemoVideoDecoder()
	defer vid.Close()
	frame, err := vid.DecodeFrame(5)
	if err != nil {
		t.Fatalf("DecodeFrame failed: %v", err)
	}

	cfg := ai.CopilotConfig{Endpoint: ts.URL, Model: "qwen2.5vl:7b"}
	signs, err := ai.GenerateSignsFromYUV(context.Background(), frame, 1920, 1080, 1000, 4000, cfg)
	if err != nil {
		t.Fatalf("GenerateSignsFromYUV failed: %v", err)
	}
	if !sawJPEG || len(signs) != 1 || !strings.Contains(signs[0].RawText, `\pos(1320,240)`) {
		t.Fatalf("unexpected VLM sign result: sawJPEG=%v signs=%+v", sawJPEG, signs)
	}

	inEvents := []*ass.Event{{ID: 1, StartMS: 1000, EndMS: 3000, RawText: `{\fad(200,200)}那个星海好像就在前面`}}
	polished, err := ai.PolishSubtitles(context.Background(), inEvents, "星海", 16.0, cfg)
	if err != nil || len(polished) != 1 || !strings.Contains(polished[0].Text, `{\fad(200,200)}`) {
		t.Fatalf("PolishSubtitles failed: err=%v out=%+v", err, polished)
	}
}
