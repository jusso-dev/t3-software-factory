package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Version is the semantic version of t3-software-factory (overridable at build time via -ldflags).
var Version = "0.1.0"

// RuntimeConfig holds all server runtime configuration, matching server/config.ts
// plus web static bundle discovery and optional bootstrap admin key config.
type RuntimeConfig struct {
	Port                        int
	Host                        string
	FactoryHome                 string
	DBPath                      string
	OAuthStatePath              string
	FactoryBaseURL              string
	InitialT3BaseURL            *string
	T3Bin                       string
	T3BaseDir                   *string
	WebDistDir                  string
	DefaultMaxConcurrency       int
	DefaultSerializePerRepo     bool
	DefaultPollIntervalMs       int
	RequireAuth                 bool
	AllowLocalhostUIWithoutAuth bool
	BootstrapAdminKey           string
	CORSOrigins                 []string
}

func parseBool(value string, hasValue bool, fallback bool) bool {
	if !hasValue {
		return fallback
	}
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	default:
		return fallback
	}
}

func parseIntEnv(value string, fallback, minVal, maxVal int) int {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return fallback
	}
	n, err := strconv.Atoi(trimmed)
	if err != nil {
		return fallback
	}
	if n < minVal {
		return minVal
	}
	if n > maxVal {
		return maxVal
	}
	return n
}

func expandHome(p string, homeDir string) string {
	trimmed := strings.TrimSpace(p)
	if trimmed == "~" && homeDir != "" {
		return homeDir
	}
	if strings.HasPrefix(trimmed, "~/") && homeDir != "" {
		return filepath.Join(homeDir, trimmed[2:])
	}
	return trimmed
}

// IsLoopbackHost matches server/config.ts isLoopbackHost.
func IsLoopbackHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	return h == "127.0.0.1" || h == "localhost" || h == "::1" || h == "[::1]"
}

// DiscoverWebDistDir searches for a built web UI directory containing index.html,
// prioritizing built dist/web and web/dist directories over exeDir/web and skipping
// unbuilt Vite source roots containing src/main.tsx.
func DiscoverWebDistDir(explicit string) string {
	exeDir := ""
	if exe, err := os.Executable(); err == nil {
		exeDir = filepath.Dir(exe)
	}
	cwd, _ := os.Getwd()
	return discoverWebDistDir(explicit, exeDir, cwd)
}

func discoverWebDistDir(explicit, exeDir, cwd string) string {
	candidates := make([]string, 0, 8)
	if trimmed := strings.TrimSpace(explicit); trimmed != "" {
		candidates = append(candidates, trimmed)
	}
	if exeDir != "" {
		candidates = append(candidates,
			filepath.Join(exeDir, "dist", "web"),
			filepath.Join(exeDir, "web", "dist"),
			filepath.Join(exeDir, "..", "dist", "web"),
			filepath.Join(exeDir, "..", "web", "dist"),
		)
	}
	if cwd != "" {
		candidates = append(candidates,
			filepath.Join(cwd, "dist", "web"),
			filepath.Join(cwd, "web", "dist"),
		)
	}
	if exeDir != "" {
		candidates = append(candidates, filepath.Join(exeDir, "web"))
	}

	for _, dir := range candidates {
		abs, err := filepath.Abs(dir)
		if err != nil {
			continue
		}
		if isBuiltWebDistDir(abs) {
			return abs
		}
	}
	return ""
}

func isBuiltWebDistDir(abs string) bool {
	info, err := os.Stat(filepath.Join(abs, "index.html"))
	if err != nil || info.IsDir() {
		return false
	}
	// Skip unbuilt Vite source directories (e.g. repo root's web/ containing src/main.tsx).
	if _, err := os.Stat(filepath.Join(abs, "src", "main.tsx")); err == nil {
		return false
	}
	return true
}

// LoadRuntimeConfig reads process environment variables, ensures FactoryHome exists (0700),
// and returns the resolved RuntimeConfig (100% parity with server/config.ts).
func LoadRuntimeConfig() (*RuntimeConfig, error) {
	return LoadRuntimeConfigFromLookup(os.LookupEnv)
}

// LoadRuntimeConfigFromLookup builds RuntimeConfig using a custom env lookup function (ideal for tests).
func LoadRuntimeConfigFromLookup(lookup func(string) (string, bool)) (*RuntimeConfig, error) {
	get := func(k string) string {
		v, _ := lookup(k)
		return v
	}

	homeDir, err := os.UserHomeDir()
	if err != nil {
		homeDir = ""
	}

	host := strings.TrimSpace(get("T3_FACTORY_HOST"))
	if host == "" {
		host = "127.0.0.1"
	}
	port := parseIntEnv(get("T3_FACTORY_PORT"), 4377, 1, 65535)

	factoryHome := expandHome(get("T3_FACTORY_HOME"), homeDir)
	if factoryHome == "" {
		if homeDir == "" {
			return nil, fmt.Errorf("cannot determine home directory for T3_FACTORY_HOME")
		}
		factoryHome = filepath.Join(homeDir, ".t3-factory")
	}
	if err := os.MkdirAll(factoryHome, 0o700); err != nil {
		return nil, fmt.Errorf("create factory home %q: %w", factoryHome, err)
	}

	dbPath := expandHome(get("T3_FACTORY_DB_PATH"), homeDir)
	if dbPath == "" {
		dbPath = filepath.Join(factoryHome, "factory.db")
	}

	defaultBaseHost := host
	if host == "0.0.0.0" || host == "::" {
		defaultBaseHost = "127.0.0.1"
	}
	factoryBaseURL := strings.TrimSpace(get("T3_FACTORY_BASE_URL"))
	if factoryBaseURL == "" {
		factoryBaseURL = fmt.Sprintf("http://%s:%d", defaultBaseHost, port)
	}
	factoryBaseURL = strings.TrimRight(factoryBaseURL, "/")

	var initialT3BaseURL *string
	if raw := strings.TrimSpace(get("T3_CODE_URL")); raw != "" {
		cleaned := strings.TrimRight(raw, "/")
		initialT3BaseURL = &cleaned
	}

	t3Bin := strings.TrimSpace(get("T3_BIN"))
	if t3Bin == "" {
		t3Bin = "t3"
	}

	var t3BaseDir *string
	if raw := expandHome(get("T3_CODE_HOME"), homeDir); raw != "" {
		t3BaseDir = &raw
	}

	explicitWebDist := expandHome(get("T3_FACTORY_WEB_DIST"), homeDir)
	if explicitWebDist == "" {
		explicitWebDist = expandHome(get("T3_FACTORY_WEB_DIR"), homeDir)
	}
	webDistDir := DiscoverWebDistDir(explicitWebDist)

	loopback := IsLoopbackHost(host)
	reqAuthVal, reqAuthSet := lookup("T3_FACTORY_REQUIRE_AUTH")
	requireAuth := parseBool(reqAuthVal, reqAuthSet, !loopback)

	allowLocalVal, allowLocalSet := lookup("T3_FACTORY_ALLOW_LOCALHOST_UI")
	allowLocalhostUIWithoutAuth := parseBool(allowLocalVal, allowLocalSet, true)

	serializeVal, serializeSet := lookup("T3_FACTORY_SERIALIZE_PER_REPO")
	defaultSerializePerRepo := parseBool(serializeVal, serializeSet, true)

	bootstrapAdminKey := strings.TrimSpace(get("T3_FACTORY_BOOTSTRAP_ADMIN_KEY"))

	var corsOrigins []string
	if raw := strings.TrimSpace(get("T3_FACTORY_CORS_ORIGINS")); raw != "" {
		for _, part := range strings.Split(raw, ",") {
			if trimmed := strings.TrimRight(strings.TrimSpace(part), "/"); trimmed != "" {
				corsOrigins = append(corsOrigins, trimmed)
			}
		}
	}

	return &RuntimeConfig{
		Port:                        port,
		Host:                        host,
		FactoryHome:                 factoryHome,
		DBPath:                      dbPath,
		OAuthStatePath:              filepath.Join(factoryHome, "t3-oauth.json"),
		FactoryBaseURL:              factoryBaseURL,
		InitialT3BaseURL:            initialT3BaseURL,
		T3Bin:                       t3Bin,
		T3BaseDir:                   t3BaseDir,
		WebDistDir:                  webDistDir,
		DefaultMaxConcurrency:       parseIntEnv(get("T3_FACTORY_MAX_CONCURRENCY"), 4, 1, 32),
		DefaultSerializePerRepo:     defaultSerializePerRepo,
		DefaultPollIntervalMs:       parseIntEnv(get("T3_FACTORY_POLL_INTERVAL_MS"), 5000, 1500, 60000),
		RequireAuth:                 requireAuth,
		AllowLocalhostUIWithoutAuth: allowLocalhostUIWithoutAuth,
		BootstrapAdminKey:           bootstrapAdminKey,
		CORSOrigins:                 corsOrigins,
	}, nil
}
