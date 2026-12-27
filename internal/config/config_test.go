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

func TestDiscoverWebDistDir(t *testing.T) {
	writeFile := func(path, content string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("prefers built dist/web over unbuilt repo web/ when running from bin/", func(t *testing.T) {
		repo := t.TempDir()
		binDir := filepath.Join(repo, "bin")
		if err := os.MkdirAll(binDir, 0o755); err != nil {
			t.Fatal(err)
		}
		// Unbuilt Vite source root at <repo>/web
		writeFile(filepath.Join(repo, "web", "index.html"), `<script type="module" src="/src/main.tsx"></script>`)
		writeFile(filepath.Join(repo, "web", "src", "main.tsx"), `export {};`)

		// Without dist/web built yet, must NOT pick unbuilt <repo>/web
		if got := discoverWebDistDir("", binDir, repo); got != "" {
			t.Fatalf("expected empty dir when only unbuilt web/ exists, got %q", got)
		}

		// Also must skip <repo>/web even if binary sits directly in <repo>/ or explicit points to it
		if got := discoverWebDistDir("", repo, repo); got != "" {
			t.Fatalf("expected empty dir when exeDir/web has src/main.tsx, got %q", got)
		}
		if got := discoverWebDistDir(filepath.Join(repo, "web"), binDir, repo); got != "" {
			t.Fatalf("expected explicit unbuilt Vite root to be skipped, got %q", got)
		}

		// Once dist/web is built, binary in bin/ resolves <repo>/dist/web
		builtDist := filepath.Join(repo, "dist", "web")
		writeFile(filepath.Join(builtDist, "index.html"), `<html>built</html>`)
		if got := discoverWebDistDir("", binDir, filepath.Join(repo, "other")); got != builtDist {
			t.Fatalf("expected %q, got %q", builtDist, got)
		}
	})

	t.Run("prioritizes dist/web and web/dist over exeDir/web", func(t *testing.T) {
		root := t.TempDir()
		exeWeb := filepath.Join(root, "web")
		writeFile(filepath.Join(exeWeb, "index.html"), `<html>exe-web</html>`)

		// Falls back to exeDir/web when no dist/web or web/dist exists and no src/main.tsx
		if got := discoverWebDistDir("", root, root); got != exeWeb {
			t.Fatalf("expected fallback to %q, got %q", exeWeb, got)
		}

		// cwd/dist/web takes precedence over exeDir/web
		cwd := t.TempDir()
		cwdDist := filepath.Join(cwd, "dist", "web")
		writeFile(filepath.Join(cwdDist, "index.html"), `<html>cwd-dist</html>`)
		if got := discoverWebDistDir("", root, cwd); got != cwdDist {
			t.Fatalf("expected cwd dist/web %q over exeDir/web, got %q", cwdDist, got)
		}

		// exeDir/web/dist takes precedence over cwd/dist/web
		exeWebDist := filepath.Join(root, "web", "dist")
		writeFile(filepath.Join(exeWebDist, "index.html"), `<html>exe-web-dist</html>`)
		if got := discoverWebDistDir("", root, cwd); got != exeWebDist {
			t.Fatalf("expected exeDir/web/dist %q, got %q", exeWebDist, got)
		}

		// exeDir/dist/web takes highest precedence (after explicit)
		exeDistWeb := filepath.Join(root, "dist", "web")
		writeFile(filepath.Join(exeDistWeb, "index.html"), `<html>exe-dist-web</html>`)
		if got := discoverWebDistDir("", root, cwd); got != exeDistWeb {
			t.Fatalf("expected exeDir/dist/web %q, got %q", exeDistWeb, got)
		}
	})

	t.Run("drops exeDir/../web even without src/main.tsx", func(t *testing.T) {
		root := t.TempDir()
		binDir := filepath.Join(root, "bin")
		if err := os.MkdirAll(binDir, 0o755); err != nil {
			t.Fatal(err)
		}
		writeFile(filepath.Join(root, "web", "index.html"), `<html>parent-web</html>`)
		if got := discoverWebDistDir("", binDir, t.TempDir()); got != "" {
			t.Fatalf("expected exeDir/../web to be ignored, got %q", got)
		}
	})
}
