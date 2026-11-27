package main

import (
	"fmt"
	"path/filepath"
	"runtime"
)

func diagnosticCaller(skip int) string {
	_, file, line, ok := runtime.Caller(skip)
	if !ok {
		return "unknown"
	}
	return fmt.Sprintf("%s:%d", filepath.Base(file), line)
}