package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.uber.org/zap"
)

func TestRotatingJSONLog(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "server.log")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, bytes.Repeat([]byte("x"), 1<<20), 0600); err != nil {
		t.Fatal(err)
	}
	logger, closeLogger, err := newLogger(logConfig{Level: "error", File: path, MaxSizeMB: 1, MaxBackups: 2})
	if err != nil {
		t.Fatal(err)
	}
	defer closeLogger()
	logger.Info("filtered")
	logger.Error("rotation", zap.String("reason", "size limit"))
	files, err := filepath.Glob(filepath.Join(filepath.Dir(path), "server*.log"))
	if err != nil || len(files) < 2 {
		t.Fatalf("rotation missing: %v %v", files, err)
	}
	b, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(b), `"level":"error"`) || strings.Contains(string(b), "filtered") {
		t.Fatalf("log content: %v", err)
	}
}
