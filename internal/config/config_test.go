package config

import (
	"os"
	"path/filepath"
	"testing"
)

func mapLookup(env map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) {
		v, ok := env[k]
		return v, ok
	}
}

func TestIsLoopbackHost(t *testing.T) {
	for _, h := range []string{"127.0.0.1", "localhost", "LOCALHOST", "::1", "[::1]", " 127.0.0.1 "} {
		if !IsLoopbackHost(h) {
			t.Errorf("expected loopback for %q", h)
		}
	}
	for _, h := range []string{"0.0.0.0", "::", "10.0.0.1", "example.com"} {
		if IsLoopbackHost(h) {
			t.Errorf("expected non-loopback for %q", h)
		}
	}
}

func TestLoadRuntimeConfigDefaultsAndOverrides(t *testing.T) {
	tmp := t.TempDir()
	cfg, err := LoadRuntimeConfigFromLookup(mapLookup(map[string]string{
		"T3_FACTORY_HOME": tmp,
	}))
	if err != nil {
		t.Fatalf("LoadRuntimeConfigFromLookup: %v", err)
	}
	if cfg.Host != "127.0.0.1" || cfg.Port != 4377 {
		t.Fatalf("unexpected host/port: %s:%d", cfg.Host, cfg.Port)
	}
	if cfg.FactoryBaseURL != "http://127.0.0.1:4377" {
		t.Fatalf("unexpected base URL: %s", cfg.FactoryBaseURL)
	}
	if cfg.DBPath != filepath.Join(tmp, "factory.db") {
		t.Fatalf("unexpected DBPath: %s", cfg.DBPath)
	}
	if cfg.OAuthStatePath != filepath.Join(tmp, "t3-oauth.json") {
		t.Fatalf("unexpected OAuthStatePath: %s", cfg.OAuthStatePath)
	}
	if cfg.T3Bin != "t3" || cfg.T3BaseDir != nil || cfg.InitialT3BaseURL != nil {
		t.Fatalf("unexpected T3 defaults: bin=%q dir=%v url=%v", cfg.T3Bin, cfg.T3BaseDir, cfg.InitialT3BaseURL)
	}
	if cfg.DefaultMaxConcurrency != 4 || !cfg.DefaultSerializePerRepo || cfg.DefaultPollIntervalMs != 5000 {
		t.Fatalf("unexpected worker defaults: %+v", cfg)
	}
	if cfg.RequireAuth || !cfg.AllowLocalhostUIWithoutAuth {
		t.Fatalf("expected loopback requireAuth=false, allowLocalhost=true; got %v/%v", cfg.RequireAuth, cfg.AllowLocalhostUIWithoutAuth)
	}

	// Non-loopback defaults requireAuth=true, base URL falls back to 127.0.0.1, values clamp
	webDir := filepath.Join(tmp, "custom-web")
	if err := os.MkdirAll(webDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(webDir, "index.html"), []byte("<html></html>"), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg2, err := LoadRuntimeConfigFromLookup(mapLookup(map[string]string{
		"T3_FACTORY_HOME":               tmp,
		"T3_FACTORY_HOST":               "0.0.0.0",
		"T3_FACTORY_PORT":               "8080",
		"T3_CODE_URL":                   "http://127.0.0.1:3773///",
		"T3_CODE_HOME":                  filepath.Join(tmp, "t3-home"),
		"T3_BIN":                        "/usr/local/bin/t3",
		"T3_FACTORY_WEB_DIST":           webDir,
		"T3_FACTORY_MAX_CONCURRENCY":    "999",
		"T3_FACTORY_SERIALIZE_PER_REPO": "false",
		"T3_FACTORY_POLL_INTERVAL_MS":   "100",
		"T3_FACTORY_ALLOW_LOCALHOST_UI": "0",
	}))
	if err != nil {
		t.Fatalf("LoadRuntimeConfigFromLookup override: %v", err)
	}
	if !cfg2.RequireAuth {
		t.Fatalf("expected requireAuth=true for 0.0.0.0")
	}
	if cfg2.AllowLocalhostUIWithoutAuth {
		t.Fatalf("expected allowLocalhostUIWithoutAuth=false")
	}
	if cfg2.FactoryBaseURL != "http://127.0.0.1:8080" {
		t.Fatalf("unexpected base URL for 0.0.0.0: %s", cfg2.FactoryBaseURL)
	}
	if cfg2.InitialT3BaseURL == nil || *cfg2.InitialT3BaseURL != "http://127.0.0.1:3773" {
		t.Fatalf("unexpected InitialT3BaseURL: %v", cfg2.InitialT3BaseURL)
	}
	if cfg2.T3Bin != "/usr/local/bin/t3" || cfg2.T3BaseDir == nil {
		t.Fatalf("unexpected T3 overrides: %+v", cfg2)
	}
	if cfg2.WebDistDir != webDir {
		t.Fatalf("expected WebDistDir=%q, got %q", webDir, cfg2.WebDistDir)
	}
	if cfg2.DefaultMaxConcurrency != 32 {
		t.Fatalf("expected maxConcurrency clamped to 32, got %d", cfg2.DefaultMaxConcurrency)
	}
	if cfg2.DefaultSerializePerRepo {
		t.Fatalf("expected serializePerRepo=false")
	}
	if cfg2.DefaultPollIntervalMs != 1500 {
		t.Fatalf("expected pollIntervalMs clamped to 1500, got %d", cfg2.DefaultPollIntervalMs)
	}
}
