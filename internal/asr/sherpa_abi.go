// SPDX-License-Identifier: GPL-3.0-or-later
package asr

import (
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/subforge/subforge/internal/media"
)

// SherpaNativeABI holds zero-CGO purego function pointers to sherpa-onnx-c-api.dll
// (supports in-process Qwen3-ASR-0.6B/1.7B split-ONNX, SenseVoice, Paraformer, Parakeet & Silero VAD).
type SherpaNativeABI struct {
	lib                  media.LibraryHandle
	fnGetVersionStr      func() *byte
	fnCreateStream       func(recognizer uintptr) uintptr
	fnDestroyStream      func(stream uintptr)
	fnAcceptWaveform     func(stream uintptr, sampleRate int32, samples *float32, n int32)
	fnDecodeStream       func(recognizer uintptr, stream uintptr)
	fnGetResultAsJson    func(stream uintptr) *byte
	fnDestroyResultJson  func(ptr *byte)
	fnDestroyRecognizer  func(recognizer uintptr)
	Version              string
	Ready                bool
}

// ProbeSherpaNativeABI attempts to bind sherpa-onnx-c-api.dll / libsherpa-onnx-c-api.so via purego.
func ProbeSherpaNativeABI() *SherpaNativeABI {
	lib, err := media.OpenLibrary("sherpa-onnx-c-api.dll", "libsherpa-onnx-c-api.so")
	if err != nil {
		return nil
	}
	abi := &SherpaNativeABI{lib: lib}
	reg := func(fptr any, name string) bool {
		sym, serr := lib.Sym(name)
		if serr != nil {
			return false
		}
		purego.RegisterFunc(fptr, sym)
		return true
	}
	if reg(&abi.fnGetVersionStr, "SherpaOnnxGetVersionStr") {
		if ptr := abi.fnGetVersionStr(); ptr != nil {
			abi.Version = readCString(ptr)
		}
	}
	ok1 := reg(&abi.fnCreateStream, "SherpaOnnxCreateOfflineStream")
	ok2 := reg(&abi.fnDestroyStream, "SherpaOnnxDestroyOfflineStream")
	ok3 := reg(&abi.fnAcceptWaveform, "SherpaOnnxAcceptWaveformOffline")
	ok4 := reg(&abi.fnDecodeStream, "SherpaOnnxDecodeOfflineStream")
	ok5 := reg(&abi.fnGetResultAsJson, "SherpaOnnxGetOfflineStreamResultAsJson")
	ok6 := reg(&abi.fnDestroyResultJson, "SherpaOnnxDestroyOfflineStreamResultJson")
	ok7 := reg(&abi.fnDestroyRecognizer, "SherpaOnnxDestroyOfflineRecognizer")
	abi.Ready = ok1 && ok2 && ok3 && ok4 && ok5 && ok6 && ok7
	return abi
}

func (a *SherpaNativeABI) Close() error {
	if a != nil && a.lib != nil {
		return a.lib.Close()
	}
	return nil
}

func readCString(ptr *byte) string {
	if ptr == nil {
		return ""
	}
	buf := unsafe.Slice(ptr, 256)
	for i, c := range buf {
		if c == 0 {
			return string(buf[:i])
		}
	}
	return string(buf)
}
