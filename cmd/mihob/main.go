package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"
	_ "time/tzdata"

	"github.com/mihob/mihob/internal/agent"
	"github.com/mihob/mihob/internal/config"
	"github.com/mihob/mihob/internal/db"
	"github.com/mihob/mihob/internal/hub"
	"github.com/mihob/mihob/web"
)

var Version = "dev"

func main() {
	if len(os.Args) < 2 {
		printUsage()
		os.Exit(1)
	}

	switch os.Args[1] {
	case "hub":
		runHub(os.Args[2:])
	case "agent":
		runAgent(os.Args[2:])
	case "healthcheck":
		runHealthcheck(os.Args[2:])
	case "version", "-v", "--version":
		fmt.Printf("mihob %s\n", Version)
	default:
		printUsage()
		os.Exit(1)
	}
}

func printUsage() {
	fmt.Println(`mihob — Multi-node & multi-user Mihomo deployment control plane

Usage:
  mihob hub          [flags]   Start the central Hub management server
  mihob agent        [flags]   Start the Node Agent supervising mihomo
  mihob healthcheck  [flags]   Check Hub /healthz endpoint (for container health checks)
  mihob version                Show version`)
}

func runHealthcheck(args []string) {
	fs := flag.NewFlagSet("healthcheck", flag.ExitOnError)
	port := fs.String("port", envOr("MIHOB_PORT", "8080"), "Hub HTTP port")
	urlArg := fs.String("url", "", "Override healthcheck URL")
	_ = fs.Parse(args)

	target := *urlArg
	if target == "" {
		target = fmt.Sprintf("http://127.0.0.1:%s/healthz", *port)
	}
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get(target)
	if err != nil {
		fmt.Fprintf(os.Stderr, "healthcheck failed: %v\n", err)
		os.Exit(1)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		fmt.Fprintf(os.Stderr, "healthcheck returned HTTP %d\n", resp.StatusCode)
		os.Exit(1)
	}
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func runHub(args []string) {
	fs := flag.NewFlagSet("hub", flag.ExitOnError)
	configPath := fs.String("config", envOr("MIHOB_CONFIG", ""), "Path to Hub YAML config file (default: <data>/config.yaml)")
	host := fs.String("host", "", "HTTP listen host")
	port := fs.String("port", "", "HTTP listen port")
	dataDir := fs.String("data", envOr("MIHOB_DATA_DIR", "./data"), "Data directory for SQLite, config.yaml, and ACME")
	adminUser := fs.String("admin-user", envOr("MIHOB_ADMIN_USER", "admin"), "Initial admin username")
	adminPass := fs.String("admin-pass", envOr("MIHOB_ADMIN_PASS", ""), "Initial admin password")
	_ = fs.Parse(args)

	visitedFlags := map[string]bool{}
	fs.Visit(func(f *flag.Flag) {
		visitedFlags[f.Name] = true
	})

	resolvedConfigPath := *configPath
	if resolvedConfigPath == "" {
		resolvedConfigPath = filepath.Join(*dataDir, "config.yaml")
	}
	hubCfg, cfgCreated, err := config.LoadOrInitHub(resolvedConfigPath)
	if err != nil {
		log.Fatalf("[hub] load config: %v", err)
	}
	if cfgCreated {
		log.Printf("[hub] generated default config file at %s", resolvedConfigPath)
	}
	hubCfg.ApplyEnv()
	if visitedFlags["host"] && *host != "" {
		hubCfg.Server.Host = *host
	}
	if visitedFlags["port"] && *port != "" {
		hubCfg.Server.Port = *port
	}
	hubCfg.Normalize()

	listenAddr := net.JoinHostPort(hubCfg.Server.Host, hubCfg.Server.Port)

	store, err := db.Open(filepath.Join(*dataDir, "mihob.db"))
	if err != nil {
		log.Fatalf("[hub] open database: %v", err)
	}
	defer store.Close()

	created, initPass, err := store.EnsureAdmin(*adminUser, *adminPass)
	if err != nil {
		log.Fatalf("[hub] ensure admin: %v", err)
	}
	if created {
		if *adminPass == "" {
			log.Printf("[hub] initialized default admin account -> username: %s | generated password: %s", *adminUser, initPass)
		} else {
			log.Printf("[hub] initialized default admin account -> username: %s (password provided via flag/env)", *adminUser)
		}
	}

	webFS, err := web.FS()
	if err != nil {
		log.Printf("[hub] warning: embedded web UI unavailable: %v", err)
	}

	srv, err := hub.NewServer(hub.Config{
		Store:         store,
		DataDir:       *dataDir,
		ConfigPath:    resolvedConfigPath,
		RuntimeConfig: hubCfg,
		WebFS:         webFS,
		Version:       Version,
	})
	if err != nil {
		log.Fatalf("[hub] init server: %v", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	srv.StartBackground(ctx)

	httpSrv := &http.Server{
		Addr:              listenAddr,
		Handler:           srv.Router(),
		ReadHeaderTimeout: 15 * time.Second,
		ReadTimeout:       30 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}

	go func() {
		log.Printf("[hub] mihob %s listening on %s (data=%s)", Version, listenAddr, *dataDir)
		if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("[hub] listen error: %v", err)
		}
	}()

	<-ctx.Done()
	log.Printf("[hub] shutting down...")
	shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = httpSrv.Shutdown(shutCtx)
	srv.Shutdown()
}

func runAgent(args []string) {
	fs := flag.NewFlagSet("agent", flag.ExitOnError)
	hubURL := fs.String("hub", envOr("MIHOB_HUB_URL", ""), "Hub server URL (e.g. https://hub.example.com)")
	token := fs.String("token", envOr("MIHOB_NODE_TOKEN", ""), "Node authentication token")
	dataDir := fs.String("data", envOr("MIHOB_DATA_DIR", "./agent-data"), "Agent data directory")
	mihomoBin := fs.String("mihomo-bin", envOr("MIHOB_MIHOMO_BIN", "mihomo"), "Path to mihomo binary")
	_ = fs.Parse(args)

	if *hubURL == "" || *token == "" {
		log.Fatalf("[agent] --hub (MIHOB_HUB_URL) and --token (MIHOB_NODE_TOKEN) are required")
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	ag := agent.New(agent.Config{
		HubURL:      *hubURL,
		NodeToken:   *token,
		DataDir:     *dataDir,
		MihomoBin:   *mihomoBin,
		Version:     Version,
		Cloudflared: agent.CloudflaredConfigFromEnv(),
	})
	if err := ag.Run(ctx); err != nil {
		log.Fatalf("[agent] exited with error: %v", err)
	}
}
