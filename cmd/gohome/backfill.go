package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/joshp123/gohome/internal/config"
	"github.com/joshp123/gohome/plugins/growatt"
)

func backfillMain(args []string) {
	if len(args) == 0 {
		backfillUsage()
		os.Exit(2)
	}

	switch args[0] {
	case "growatt":
		growattBackfillCmd(args[1:])
	default:
		backfillUsage()
		os.Exit(2)
	}
}

func backfillUsage() {
	fmt.Println("gohome backfill <command> [args]")
	fmt.Println("")
	fmt.Println("Commands:")
	fmt.Println("  growatt [--max-weeks N] [--stop-after-empty-weeks N] [--chunk-delay 5m] [--config path] [--import-url url]")
}

func growattBackfillCmd(args []string) {
	flags := flag.NewFlagSet("growatt", flag.ExitOnError)
	maxWeeks := flags.Int("max-weeks", 520, "Maximum weeks to request (backfill stops early after empty weeks)")
	stopAfterEmptyWeeks := flags.Int("stop-after-empty-weeks", 6, "Stop after N consecutive empty weeks (0 disables)")
	chunkDelay := flags.Duration("chunk-delay", 5*time.Minute, "Delay between history chunk requests")
	configPath := flags.String("config", config.DefaultPath, "Path to config.pbtxt")
	importURL := flags.String("import-url", growatt.DefaultImportURL, "VictoriaMetrics import URL")
	_ = flags.Parse(args)
	if *maxWeeks < 1 || *stopAfterEmptyWeeks < 0 || *chunkDelay <= 0 {
		fatal("backfill growatt", fmt.Errorf("--max-weeks must be at least 1, --stop-after-empty-weeks at least 0 and --chunk-delay more than 0"))
	}

	cfg, err := config.Load(*configPath)
	if err != nil {
		fatal("backfill growatt", err)
	}
	if cfg.Growatt == nil {
		fatal("backfill growatt", fmt.Errorf("growatt config missing"))
	}

	runtimeCfg, err := growatt.ConfigFromProto(cfg.Growatt)
	if err != nil {
		fatal("backfill growatt", err)
	}
	client, err := growatt.NewClient(runtimeCfg)
	if err != nil {
		fatal("backfill growatt", err)
	}

	ctx := context.Background()
	plant, err := client.ResolvePlant(ctx, 0)
	if err != nil {
		fatal("backfill growatt", err)
	}

	opts := growatt.HistoryOptions{
		MaxWeeks:            *maxWeeks,
		StopAfterEmptyWeeks: *stopAfterEmptyWeeks,
		ImportURL:           *importURL,
		ChunkDelay:          *chunkDelay,
	}
	if err := client.ImportEnergyHistory(ctx, plant, opts); err != nil {
		fatal("backfill growatt", err)
	}
}
