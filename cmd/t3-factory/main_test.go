package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/jusso-dev/t3-software-factory/internal/config"
)

func TestApplyServeFlags(t *testing.T) {
	noEnv := func(string) (string, bool) { return "", false }

	cfg := &config.RuntimeConfig{
		Host:           "127.0.0.1",
		Port:           4377,
		FactoryBaseURL: "http://127.0.0.1:4377",
		RequireAuth:    false,
	}

	if err := applyServeFlags(cfg, []string{"--host", "0.0.0.0", "--port", "0"}, noEnv); err != nil {
		t.Fatalf("applyServeFlags: %v", err)
	}
	if cfg.Host != "0.0.0.0" {
		t.Fatalf("expected host 0.0.0.0, got %q", cfg.Host)
	}
	if cfg.Port != 0 {
		t.Fatalf("expected port 0, got %d", cfg.Port)
	}
	if !cfg.RequireAuth {
		t.Fatalf("expected non-loopback --host to enable RequireAuth when env unset")
	}
	if cfg.FactoryBaseURL != "http://127.0.0.1:0" {
		t.Fatalf("expected FactoryBaseURL http://127.0.0.1:0, got %q", cfg.FactoryBaseURL)
	}

	// Explicit web-dir flag
	webDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(webDir, "index.html"), []byte("<html>ok</html>"), 0o644)
	if err := applyServeFlags(cfg, []string{"--web-dir", webDir}, noEnv); err != nil {
		t.Fatalf("applyServeFlags --web-dir: %v", err)
	}
	if cfg.WebDistDir != webDir {
		t.Fatalf("expected WebDistDir %q, got %q", webDir, cfg.WebDistDir)
	}

	// Invalid port rejected
	if err := applyServeFlags(cfg, []string{"--port", "70000"}, noEnv); err == nil {
		t.Fatalf("expected error for out-of-range port")
	}
}
