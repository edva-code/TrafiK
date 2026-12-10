package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/edva-code/TrafiK/internal/engine"
	"github.com/edva-code/TrafiK/internal/storage"
)

func TestParseFlagsDefaultsAndOptions(t *testing.T) {
	cfg, err := parseFlags([]string{"-db", "people.db"})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.addr != "127.0.0.1:7070" || cfg.pageSize != 0 ||
		cfg.checkpointBytes != engine.DefaultCheckpointBytes ||
		cfg.demoReadDelay != 0 || cfg.serializeReads {
		t.Fatalf("default config = %+v", cfg)
	}

	cfg, err = parseFlags([]string{
		"-db", "people.db",
		"-addr", "127.0.0.1:0",
		"-page-size", "8192",
		"-checkpoint-bytes", "2048",
		"-demo-read-delay", "200ms",
		"-serialize-reads",
	})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.addr != "127.0.0.1:0" || cfg.pageSize != 8192 ||
		cfg.checkpointBytes != 2048 || cfg.demoReadDelay != 200*time.Millisecond ||
		!cfg.serializeReads {
		t.Fatalf("parsed config = %+v", cfg)
	}
}

func TestParseFlagsRequiresDBAndValidValues(t *testing.T) {
	for _, args := range [][]string{
		{},
		{"-db", "people.db", "-page-size", "4294967296"},
		{"-db", "people.db", "-checkpoint-bytes", "-1"},
		{"-db", "people.db", "-demo-read-delay", "-1s"},
	} {
		if _, err := parseFlags(args); err == nil {
			t.Errorf("parseFlags(%q) succeeded, want an error", args)
		}
	}
}

func TestServeGracefulShutdown(t *testing.T) {
	path := filepath.Join(t.TempDir(), "people.db")
	db, err := engine.Open(path, engine.Options{NoSync: true})
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	done := make(chan error, 1)
	go func() { done <- serve(ctx, db, listener, logger) }()
	finished := false
	t.Cleanup(func() {
		cancel()
		if !finished {
			select {
			case err := <-done:
				if err != nil {
					t.Errorf("stop server: %v", err)
				}
			case <-time.After(5 * time.Second):
				t.Error("server did not stop after cancellation")
			}
		}
	})

	client := &http.Client{Timeout: time.Second}
	baseURL := "http://" + listener.Addr().String()
	deadline := time.Now().Add(5 * time.Second)
	for {
		res, err := client.Get(baseURL + "/stats")
		if err == nil {
			status := res.StatusCode
			_, _ = io.Copy(io.Discard, res.Body)
			_ = res.Body.Close()
			if status == http.StatusOK {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatal("server did not become ready")
		}
		time.Sleep(10 * time.Millisecond)
	}

	res, err := client.Post(baseURL+"/collections", "application/json", strings.NewReader(`{"name":"people","bucketCount":1}`))
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("create collection status=%d", res.StatusCode)
	}
	if _, err := io.Copy(io.Discard, res.Body); err != nil {
		t.Fatal(err)
	}
	if err := res.Body.Close(); err != nil {
		t.Fatal(err)
	}
	res, err = client.Post(baseURL+"/people", "application/json", strings.NewReader(`{"id":"one","value":"persisted"}`))
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("insert record status=%d", res.StatusCode)
	}
	if _, err := io.Copy(io.Discard, res.Body); err != nil {
		t.Fatal(err)
	}
	if err := res.Body.Close(); err != nil {
		t.Fatal(err)
	}

	cancel()
	select {
	case err := <-done:
		finished = true
		if err != nil {
			t.Fatalf("serve returned %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("server did not shut down")
	}

	headerFile, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	headerBytes := make([]byte, storage.HeaderSize)
	_, readErr := io.ReadFull(headerFile, headerBytes)
	closeErr := headerFile.Close()
	if err := errors.Join(readErr, closeErr); err != nil {
		t.Fatal(err)
	}
	header, err := storage.DecodeHeader(headerBytes)
	if err != nil {
		t.Fatal(err)
	}
	if !header.CleanShutdown {
		t.Fatal("shutdown left the database marked unclean")
	}
	if entries, err := os.ReadDir(filepath.Dir(path)); err != nil {
		t.Fatal(err)
	} else if len(entries) != 1 || entries[0].Name() != filepath.Base(path) {
		t.Fatalf("files after shutdown = %v, want only %s", entries, filepath.Base(path))
	}

	reopened, err := engine.Open(path, engine.Options{NoSync: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := reopened.Recover(context.Background()); err != nil {
		_ = reopened.Close()
		t.Fatal(err)
	}
	record, err := reopened.Get(context.Background(), "people", "one")
	closeErr = reopened.Close()
	if err != nil {
		t.Fatal(err)
	}
	if closeErr != nil {
		t.Fatal(closeErr)
	}
	if string(record) != `{"id":"one","value":"persisted"}` {
		t.Fatalf("record after restart = %s", record)
	}
}
