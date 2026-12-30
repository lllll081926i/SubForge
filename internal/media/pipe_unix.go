//go:build !windows

package media

import "os"

func mediaPipe() (*os.File, *os.File, error) { return os.Pipe() }
