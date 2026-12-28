package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"syscall"
	"time"
	_ "time/tzdata"

	"github.com/mihob/mihob/internal/agent"
)

var Version = "dev"

func main() {
	args := os.Args[1:]
	if len(args) > 0 {
		switch args[0] {
		case "version", "-v", "--version":
			fmt.Printf("mihob-agent %s\n", Version)
			return
		case "healthcheck":
			runHealthcheck(args[1:])
			return
		case "agent":
			args = args[1:]
		}
	}

	fs := flag.NewFlagSet("mihob-agent", flag.ExitOnError)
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

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func runHealthcheck(args []string) {
	fs := flag.NewFlagSet("healthcheck", flag.ExitOnError)
	dataDir := fs.String("data", envOr("MIHOB_DATA_DIR", "./agent-data"), "Agent data directory")
	_ = fs.Parse(args)

	var (
		network = "unix"
		addr    = filepath.Join(*dataDir, "mihomo.sock")
	)
	if runtime.GOOS == "windows" {
		network = "tcp"
		addr = "127.0.0.1:19090"
	}
	conn, err := net.DialTimeout(network, addr, 3*time.Second)
	if err != nil {
		fmt.Fprintf(os.Stderr, "agent healthcheck failed (%s %s): %v\n", network, addr, err)
		os.Exit(1)
	}
	_ = conn.Close()
}
