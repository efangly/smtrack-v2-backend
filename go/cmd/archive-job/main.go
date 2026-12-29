// Command archive-job moves old months to object storage. It runs on a
// schedule; see src/cli/archive-job.ts, which it replaces.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"

	"github.com/efangly/smtrack-backend/config"
	"github.com/efangly/smtrack-backend/internal/adapters/driven/database"
	"github.com/efangly/smtrack-backend/internal/core/domain"
	"github.com/efangly/smtrack-backend/internal/core/services"
	"github.com/efangly/smtrack-backend/internal/wiring"
	"github.com/efangly/smtrack-backend/pkg/logger"
)

var commands = []string{"export-and-drop", "cleanup-restored", "backfill", "verify"}

func usage() string {
	names := make([]string, len(domain.ArchiveTables))
	for i, t := range domain.ArchiveTables {
		names[i] = t.Name
	}
	return `usage: archive-job <` + strings.Join(commands, "|") + `> [options]
  --dry-run                   (export-and-drop, cleanup-restored, backfill) show what would happen
  --table=<name>[,<name>]     (export-and-drop, backfill, verify)
  --from=YYYY-MM --to=YYYY-MM (backfill, verify) inclusive month range
tables: ` + strings.Join(names, ", ")
}

func parse(args []string) (string, services.JobOptions, error) {
	var o services.JobOptions
	command := ""
	if len(args) > 0 {
		command, args = args[0], args[1:]
	}
	if !slices.Contains(commands, command) {
		return "", o, errors.New("unknown command: " + command)
	}
	for _, flag := range args {
		name, value, _ := strings.Cut(flag, "=")
		switch {
		case flag == "--dry-run":
			if command == "verify" {
				return "", o, errors.New("--dry-run is not valid for verify (it never writes)")
			}
			o.DryRun = true
		case strings.HasPrefix(flag, "--table="):
			if command == "cleanup-restored" {
				return "", o, errors.New("--table is not valid for cleanup-restored")
			}
			var unknown []string
			o.Tables = nil
			for _, n := range strings.Split(value, ",") {
				if n == "" {
					continue
				}
				if t, ok := domain.ArchiveTableNamed(n); ok {
					o.Tables = append(o.Tables, t)
				} else {
					unknown = append(unknown, n)
				}
			}
			if len(unknown) > 0 {
				return "", o, errors.New("unknown table: " + strings.Join(unknown, ", "))
			}
		case strings.HasPrefix(flag, "--from="), strings.HasPrefix(flag, "--to="):
			if command != "backfill" && command != "verify" {
				return "", o, fmt.Errorf("%s is only valid for backfill and verify", name)
			}
			if !domain.IsMonth(value) {
				return "", o, fmt.Errorf("%s must be YYYY-MM, got \"%s\"", name, value)
			}
			if name == "--from" {
				o.From = value
			} else {
				o.To = value
			}
		default:
			return "", o, errors.New("unknown option: " + flag)
		}
	}
	if o.From != "" && o.To != "" && o.From > o.To {
		return "", o, fmt.Errorf("--from (%s) is after --to (%s)", o.From, o.To)
	}
	return command, o, nil
}

func main() {
	config.LoadDotEnv()
	command, options, err := parse(os.Args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		fmt.Fprintln(os.Stderr, usage())
		os.Exit(2)
	}
	cfg := config.Load()
	logger.Init(os.Stdout, cfg.Telemetry.LogLevel, "archive-job")
	ok, err := run(cfg, command, options)
	if err != nil {
		slog.Error(command + " failed: " + err.Error())
	}
	if !ok {
		os.Exit(1)
	}
}

func run(cfg config.Config, command string, o services.JobOptions) (bool, error) {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	db, err := database.Open(cfg.DatabaseURL)
	if err != nil {
		return false, err
	}
	sqlDB, err := db.DB()
	if err != nil {
		return false, err
	}
	defer sqlDB.Close()
	job, err := wiring.Archive(cfg, db)
	if err != nil {
		return false, err
	}

	runs := map[string]func(context.Context, services.JobOptions) (services.JobOutcome, error){
		"export-and-drop":  job.ExportAndDrop,
		"cleanup-restored": job.CleanupRestored,
		"backfill":         job.Backfill,
		"verify":           job.Verify,
	}
	outcome, err := runs[command](ctx, o)
	if err != nil {
		return false, err
	}
	if outcome.Skipped {
		slog.Warn("skipped: another instance is running")
	}
	for _, failure := range outcome.Failures {
		slog.Error(failure)
	}
	if len(outcome.Failures) > 0 {
		slog.Info(fmt.Sprintf("%s failed (%d error(s))", command, len(outcome.Failures)))
		return false, nil
	}
	slog.Info(command + " finished")
	return true, nil
}
