// Command sirens-echo-seed runs the SEED forum sync once. It writes nothing
// without -write. See docs/sirens-echo-seed.md.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"

	"github.com/coilyco/sirens-echo/internal/community"
)

func run(write bool, timeout time.Duration) error {
	cfg, err := community.LoadSeedConfig(os.Getenv)
	if err != nil {
		return err
	}
	token := strings.TrimSpace(os.Getenv("DISCORD_TOKEN"))
	if !cfg.Enabled() || token == "" {
		return fmt.Errorf("set DISCORD_TOKEN and the three SIRENS_ECHO_SEED_ settings")
	}
	session, err := discordgo.New("Bot " + token)
	if err != nil {
		return fmt.Errorf("discord session: %w", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	result, err := community.NewSeedSync(session, cfg).Run(ctx, !write, time.Now())
	if err != nil {
		return err
	}
	fmt.Println(strings.Join(result.Report(), "\n"))
	if len(result.Failures) > 0 {
		return fmt.Errorf("%d part(s) of the sync failed", len(result.Failures))
	}
	return nil
}

func main() {
	write := flag.Bool("write", false, "write to Notion instead of reporting what would change")
	timeout := flag.Duration("timeout", 2*time.Minute, "bound on the whole run")
	flag.Parse()
	if err := run(*write, *timeout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
