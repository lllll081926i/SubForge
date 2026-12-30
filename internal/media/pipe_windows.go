package media

import (
	"os"

	"golang.org/x/sys/windows"
)

// 一帧 640×360 I420 约为 338 KiB。增大管道缓冲，减少解码和读取互相等待。
func mediaPipe() (*os.File, *os.File, error) {
	var r, w windows.Handle
	if err := windows.CreatePipe(&r, &w, nil, 512<<10); err != nil {
		return os.Pipe()
	}
	return os.NewFile(uintptr(r), "媒体读取"), os.NewFile(uintptr(w), "媒体写入"), nil
}
