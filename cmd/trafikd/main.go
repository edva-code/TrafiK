// Command trafikd is the database server: it opens the database file and
// answers HTTP requests.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/edva-code/TrafiK/internal/api"
	"github.com/edva-code/TrafiK/internal/engine"
)

type config struct {
	dbPath          string
	addr            string
	pageSize        uint32
	checkpointBytes int64
	demoReadDelay   time.Duration
	serializeReads  bool
}

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	slog.SetDefault(logger)

	cfg, err := parseFlags(os.Args[1:])
	if errors.Is(err, flag.ErrHelp) {
		return
	}
	if err != nil {
		logger.Error("invalid command line", "err", err)
		os.Exit(2)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, cfg, logger); err != nil {
		logger.Error("trafikd stopped", "err", err)
		os.Exit(1)
	}
}

func parseFlags(args []string) (config, error) {
	var cfg config
	var pageSize uint64
	flags := flag.NewFlagSet("trafikd", flag.ContinueOnError)
	flags.StringVar(&cfg.dbPath, "db", "", "database file path (required)")
	flags.StringVar(&cfg.addr, "addr", "127.0.0.1:7070", "HTTP bind address")
	flags.Uint64Var(&pageSize, "page-size", 0, "page size for a new database")
	flags.Int64Var(&cfg.checkpointBytes, "checkpoint-bytes", engine.DefaultCheckpointBytes, "WAL size that triggers a checkpoint")
	flags.DurationVar(&cfg.demoReadDelay, "demo-read-delay", 0, "delay each read while holding its lock")
	flags.BoolVar(&cfg.serializeReads, "serialize-reads", false, "take the exclusive lock for reads")
	if err := flags.Parse(args); err != nil {
		return config{}, err
	}
	if cfg.dbPath == "" {
		return config{}, errors.New("-db is required")
	}
	if pageSize > uint64(^uint32(0)) {
		return config{}, errors.New("-page-size must fit in uint32")
	}
	if cfg.checkpointBytes < 0 {
		return config{}, errors.New("-checkpoint-bytes must not be negative")
	}
	if cfg.demoReadDelay < 0 {
		return config{}, errors.New("-demo-read-delay must not be negative")
	}
	cfg.pageSize = uint32(pageSize)
	return cfg, nil
}

func run(ctx context.Context, cfg config, logger *slog.Logger) error {
	db, err := engine.Open(cfg.dbPath, engine.Options{
		PageSize:        cfg.pageSize,
		CheckpointBytes: cfg.checkpointBytes,
		DemoReadDelay:   cfg.demoReadDelay,
		SerializeReads:  cfg.serializeReads,
	})
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	listener, err := net.Listen("tcp", cfg.addr)
	if err != nil {
		return errors.Join(fmt.Errorf("listen on %s: %w", cfg.addr, err), db.Close())
	}
	return serve(ctx, db, listener, logger)
}

func serve(ctx context.Context, db *engine.DB, listener net.Listener, logger *slog.Logger) error {
	if logger == nil {
		logger = slog.Default()
	}
	server := &http.Server{
		Handler:           api.New(db, logger),
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	logger.Warn("HTTP server is unauthenticated; anyone who can reach the bind address has full access",
		"addr", listener.Addr().String())

	serveDone := make(chan error, 1)
	go func() { serveDone <- server.Serve(listener) }()
	recoverDone := make(chan error, 1)
	go func() { recoverDone <- db.Recover(context.Background()) }()

	var serveCh <-chan error = serveDone
	var recoverCh <-chan error = recoverDone
	var runErr error
wait:
	for {
		select {
		case <-ctx.Done():
			break wait
		case err := <-recoverCh:
			recoverCh = nil
			if err != nil {
				runErr = fmt.Errorf("recover database: %w", err)
				break wait
			}
		case err := <-serveCh:
			serveCh = nil
			if err == nil {
				runErr = errors.New("HTTP server stopped unexpectedly")
			} else if !errors.Is(err, http.ErrServerClosed) {
				runErr = fmt.Errorf("serve HTTP: %w", err)
			} else {
				runErr = errors.New("HTTP server stopped unexpectedly")
			}
			break wait
		}
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	shutdownErr := server.Shutdown(shutdownCtx)
	cancel()
	if shutdownErr != nil {
		logger.Error("graceful shutdown timed out; closing HTTP connections", "err", shutdownErr)
		shutdownErr = errors.Join(shutdownErr, server.Close())
	}
	if recoverCh != nil {
		if err := <-recoverCh; err != nil {
			runErr = errors.Join(runErr, fmt.Errorf("recover database: %w", err))
		}
	}
	if serveCh != nil {
		if err := <-serveCh; err != nil && !errors.Is(err, http.ErrServerClosed) {
			runErr = errors.Join(runErr, fmt.Errorf("serve HTTP: %w", err))
		}
	}
	return errors.Join(runErr, shutdownErr, db.Close())
}
