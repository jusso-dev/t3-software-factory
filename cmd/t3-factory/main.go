package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/jusso-dev/t3-software-factory/internal/cli"
	"github.com/jusso-dev/t3-software-factory/internal/config"
	"github.com/jusso-dev/t3-software-factory/internal/db"
	"github.com/jusso-dev/t3-software-factory/internal/engine"
	"github.com/jusso-dev/t3-software-factory/internal/eventbus"
	"github.com/jusso-dev/t3-software-factory/internal/server"
	"github.com/jusso-dev/t3-software-factory/internal/t3"
)

// Compile-time verification that *t3.HybridBridge implements the full 24-method engine.T3Bridge contract.
var _ engine.T3Bridge = (*t3.HybridBridge)(nil)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	code := cli.Run(ctx, os.Args[1:], os.Stdin, os.Stdout, os.Stderr, serveCommand)
	os.Exit(code)
}

func serveCommand(ctx context.Context, args []string) error {
	cfg, err := config.LoadRuntimeConfig()
	if err != nil {
		return fmt.Errorf("load runtime config: %w", err)
	}

	if err := applyServeFlags(cfg, args, os.LookupEnv); err != nil {
		return err
	}

	store, err := db.Open(cfg.DBPath)
	if err != nil {
		return fmt.Errorf("open database %q: %w", cfg.DBPath, err)
	}
	defer func() { _ = store.Close() }()

	if cfg.InitialT3BaseURL != nil && strings.TrimSpace(*cfg.InitialT3BaseURL) != "" {
		existing, err := store.GetSetting("t3BaseUrl")
		if err == nil && (existing == nil || strings.TrimSpace(*existing) == "") {
			_ = store.SetSetting("t3BaseUrl", strings.TrimSpace(*cfg.InitialT3BaseURL))
		}
	}

	bus := eventbus.New()
	defer bus.Close()

	bridge := t3.NewHybridBridge(*cfg, store)
	eng := engine.New(store, bridge, bus, *cfg)

	statusCtx, cancelStatus := context.WithTimeout(ctx, 3*time.Second)
	conn, err := bridge.GetConnectionStatus(statusCtx, false)
	cancelStatus()
	t3Mode := "disconnected"
	if err == nil && conn.Mode != "" {
		t3Mode = string(conn.Mode)
	}

	webDir := cfg.WebDistDir
	if webDir == "" {
		webDir = "(not built; run pnpm build:web)"
	}
	fmt.Printf("  T3 Bridge:    mode=%s url=%s\n", t3Mode, bridge.GetT3BaseURL())
	fmt.Printf("  Web UI dir:   %s\n", webDir)

	eng.Start(ctx)
	defer eng.Stop()

	return server.ListenAndServe(ctx, *cfg, store, bus, bridge, eng)
}

func applyServeFlags(cfg *config.RuntimeConfig, args []string, lookupEnv func(string) (string, bool)) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(io.Discard)

	var (
		hostFlag   string
		portFlag   int
		webDirFlag string
	)
	fs.StringVar(&hostFlag, "host", cfg.Host, "Bind host address")
	fs.IntVar(&portFlag, "port", cfg.Port, "Bind TCP port (0 for ephemeral)")
	fs.StringVar(&webDirFlag, "web-dir", cfg.WebDistDir, "Path to built web UI directory")

	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("parse serve flags: %w", err)
	}

	hostSet := false
	portSet := false
	webDirSet := false
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "host":
			hostSet = true
		case "port":
			portSet = true
		case "web-dir":
			webDirSet = true
		}
	})

	if hostSet {
		if trimmed := strings.TrimSpace(hostFlag); trimmed != "" {
			cfg.Host = trimmed
			if _, envAuthSet := lookupEnv("T3_FACTORY_REQUIRE_AUTH"); !envAuthSet {
				cfg.RequireAuth = !config.IsLoopbackHost(cfg.Host)
			}
		}
	}
	if portSet {
		if portFlag < 0 || portFlag > 65535 {
			return fmt.Errorf("invalid --port %d (expected 0-65535)", portFlag)
		}
		cfg.Port = portFlag
	}
	if (hostSet || portSet) && !envHasValue(lookupEnv, "T3_FACTORY_BASE_URL") {
		baseHost := cfg.Host
		if baseHost == "" || baseHost == "0.0.0.0" || baseHost == "::" {
			baseHost = "127.0.0.1"
		}
		cfg.FactoryBaseURL = fmt.Sprintf("http://%s:%d", baseHost, cfg.Port)
	}
	if webDirSet {
		cfg.WebDistDir = config.DiscoverWebDistDir(webDirFlag)
	}
	return nil
}

func envHasValue(lookupEnv func(string) (string, bool), key string) bool {
	if lookupEnv == nil {
		return false
	}
	val, ok := lookupEnv(key)
	return ok && strings.TrimSpace(val) != ""
}
