package app

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/gofrs/flock"
	"github.com/lizhian/oce-go/internal/api"
	"github.com/lizhian/oce-go/internal/config"
	"github.com/lizhian/oce-go/internal/engine"
	"github.com/lizhian/oce-go/internal/models"
	"github.com/lizhian/oce-go/internal/native"
	"github.com/lizhian/oce-go/internal/queue"
	"github.com/lizhian/oce-go/internal/store"
	"github.com/lizhian/oce-go/internal/vector"
	"gopkg.in/natefinch/lumberjack.v2"
)

const usage = `oce-go <command> [options]
  init      initialize a private data directory and .env
  serve     start the OCE HTTP service
  doctor    verify storage and send a fixed probe to the embedding endpoint
  optimize  compact existing vector indexes offline without model calls
  reindex   rebuild from stored source (requires downtime and model calls)
  version   print build information
Options: --data-dir PATH, --env-file PATH, --host ADDRESS, --port NUMBER`

func Run(ctx context.Context, args []string, version, commit string) (err error) {
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" || args[0] == "-h" {
		fmt.Println(usage)
		return nil
	}
	command := args[0]
	switch command {
	case "version", "--version":
		fmt.Printf("oce-go %s (%s %s/%s)\n", version, commit, runtime.GOOS, runtime.GOARCH)
		return nil
	case "serve", "init", "doctor", "optimize", "reindex":
	default:
		return fmt.Errorf("unknown command %q\n%s", command, usage)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	fs := flag.NewFlagSet(command, flag.ContinueOnError)
	dir := fs.String("data-dir", filepath.Join(home, ".oce-go"), "configuration, database, indexes and native libraries")
	env := fs.String("env-file", "", "explicit configuration file")
	host := fs.String("host", "", "listening address")
	port := fs.Int("port", 0, "HTTP port")
	if err = fs.Parse(args[1:]); errors.Is(err, flag.ErrHelp) {
		return nil
	} else if err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	root, err := filepath.Abs(*dir)
	if err != nil {
		return err
	}
	if command == "serve" || command == "init" {
		if err = os.MkdirAll(root, 0700); err != nil {
			return err
		}
	}
	lock := flock.New(filepath.Join(root, "service.lock"))
	acquired, err := lock.TryLock()
	if err != nil {
		return err
	}
	if !acquired {
		return errors.New("data directory is in use; stop the running service first")
	}
	defer lock.Unlock()
	if command == "serve" || command == "init" {
		if err = config.Init(root); err != nil {
			return err
		}
	}
	if command == "init" {
		fmt.Println("Configuration:", filepath.Join(root, ".env"))
		return nil
	}
	cfg, err := config.Read(root, *env)
	if err != nil {
		return err
	}
	if *host != "" {
		cfg.Host = *host
	}
	if *port != 0 {
		cfg.Port = *port
	}
	if cfg.Port < 1 || cfg.Port > 65535 {
		return errors.New("invalid port")
	}
	closeLog, err := logging(cfg)
	if err != nil {
		return err
	}
	defer closeLog()
	lib, err := native.Load(filepath.Join(root, "runtime"))
	if err != nil {
		return err
	}
	if err = vector.Init(lib.Zvec); err != nil {
		return err
	}
	defer func() { err = errors.Join(err, vector.Shutdown()) }()
	db, err := store.Open(filepath.Join(root, "pb_data"))
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	if command != "doctor" {
		if err = db.InterruptBuilds(ctx); err != nil {
			return err
		}
	}
	if command == "doctor" || command == "reindex" {
		cfg, _, err = db.LoadSettings(ctx, cfg)
		if err != nil {
			return err
		}
	}
	switch command {
	case "optimize":
		return engine.Optimize(ctx, db, root)
	case "reindex":
		return engine.Reindex(ctx, cfg, db, lib)
	case "doctor":
		return doctor(ctx, cfg, db, lib)
	}
	e, err := engine.Open(ctx, cfg, db, lib)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, e.Close()) }()
	h, err := api.New(e)
	if err != nil {
		return err
	}
	addr := net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.Port))
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	srv := http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 2 * time.Minute, IdleTimeout: 90 * time.Second,
		BaseContext: func(net.Listener) context.Context { return ctx }}
	slog.Info("oce-go ready", "address", ln.Addr(), "configuration", filepath.Join(root, ".env"), "version", version)
	done := make(chan error, 1)
	go func() { done <- srv.Serve(ln) }()
	select {
	case err = <-done:
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err = srv.Shutdown(shutdown); err != nil {
			srv.Close()
			return err
		}
		if err = <-done; !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	}
}
func doctor(ctx context.Context, c config.Config, d *store.DB, lib *native.Libraries) error {
	var check string
	if err := d.Read.QueryRowContext(ctx, "PRAGMA quick_check").Scan(&check); err != nil {
		return err
	}
	if check != "ok" {
		return fmt.Errorf("SQLite integrity: %s", check)
	}
	fmt.Printf("SQLite OK, Zvec loaded, %d Tree-sitter grammars\n", len(lib.Languages))
	if c.RedisURL != "" {
		q, err := queue.Open(ctx, c.RedisURL, c.QueueName)
		if err != nil {
			return err
		}
		q.Close()
		fmt.Println("Redis OK")
	}
	creds, err := d.Credentials(ctx)
	if err != nil {
		return err
	}
	m, err := models.New(c, creds, nil)
	if err != nil {
		return err
	}
	if err = engine.Check(ctx, d, m.Cfg); err != nil {
		return err
	}
	if !c.Embed.Enabled {
		fmt.Println("Embedding disabled")
		return nil
	}
	fmt.Println("Sending fixed embedding probe (may incur charges)")
	v, err := m.Query(ctx, "oce-go connectivity check")
	if err != nil {
		return err
	}
	fmt.Printf("Embedding OK (%d dimensions)\n", len(v))
	return nil
}

func logging(c config.Config) (func(), error) {
	var dest io.Writer = os.Stderr
	closeLog := func() {}
	if c.Log.FileEnabled {
		name := c.Log.FilePath
		if name == "" {
			name = filepath.Join(c.Dir, "logs", "oce-go.log")
		}
		if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
			return nil, err
		}
		w := &lumberjack.Logger{Filename: name, Compress: true}
		var unit string
		if _, err := fmt.Sscanf(c.Log.Rotation, "%d %s", &w.MaxSize, &unit); err != nil || !strings.EqualFold(unit, "MB") || w.MaxSize < 1 {
			return nil, errors.New("LOG_ROTATION must use positive MB")
		}
		var n int
		if _, err := fmt.Sscanf(c.Log.Retention, "%d %s", &n, &unit); err != nil || n < 1 {
			return nil, errors.New("invalid LOG_RETENTION")
		}
		switch unit {
		case "files", "file":
			w.MaxBackups = n
		case "day", "days":
			w.MaxAge = n
		default:
			return nil, errors.New("LOG_RETENTION must use days or files")
		}
		dest = io.MultiWriter(os.Stderr, w)
		closeLog = func() { w.Close() }
	}
	var level slog.Level
	if err := level.UnmarshalText([]byte(strings.ReplaceAll(c.Log.Level, "WARNING", "WARN"))); err != nil {
		return nil, err
	}
	opts := &slog.HandlerOptions{Level: level}
	var h slog.Handler = slog.NewTextHandler(dest, opts)
	if c.Log.FormatJSON {
		h = slog.NewJSONHandler(dest, opts)
	}
	slog.SetDefault(slog.New(h))
	return closeLog, nil
}
