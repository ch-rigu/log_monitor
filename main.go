package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/aur1/log_monitor/internal/config"
	"github.com/aur1/log_monitor/internal/sshconn"
	"github.com/aur1/log_monitor/internal/ui"
	tea "github.com/charmbracelet/bubbletea"
)

func main() {
	var cfgPath string
	flag.StringVar(&cfgPath, "c", "config.yaml", "path to config.yaml")
	flag.Parse()

	if _, err := os.Stat(cfgPath); err != nil {
		// fallback: try ~/.config/log_monitor/config.yaml
		if home, herr := os.UserHomeDir(); herr == nil {
			alt := filepath.Join(home, ".config", "log_monitor", "config.yaml")
			if _, e2 := os.Stat(alt); e2 == nil {
				cfgPath = alt
			}
		}
	}

	cfg, err := config.Load(cfgPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "config error:", err)
		os.Exit(1)
	}
	if len(cfg.Logs) == 0 {
		fmt.Fprintln(os.Stderr, "no logs configured")
		os.Exit(1)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	sigc := make(chan os.Signal, 1)
	signal.Notify(sigc, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-sigc
		cancel()
	}()

	auth := sshconn.NewAuthBuilder()

	// Pre-load auth for every distinct key BEFORE starting the TUI so any
	// passphrase prompt (via ssh-add) happens in the normal terminal.
	seen := map[string]bool{}
	for _, l := range cfg.Logs {
		s := cfg.Servers[l.Server]
		if seen[s.Key] {
			continue
		}
		seen[s.Key] = true
		if err := auth.PreloadKey(s.Key); err != nil {
			fmt.Fprintln(os.Stderr, "auth error:", err)
			os.Exit(1)
		}
	}

	pool := sshconn.NewPool(cfg.Servers, auth)
	defer pool.Close()

	lines := make(chan sshconn.Line, 1024)
	for i, l := range cfg.Logs {
		go pool.Tail(ctx, i, l, lines)
	}

	m := ui.New(cfg, lines)
	p := tea.NewProgram(m, tea.WithAltScreen(), tea.WithMouseAllMotion())
	if _, err := p.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "ui error:", err)
		os.Exit(1)
	}
}
