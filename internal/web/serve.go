package web

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"time"

	"xm/internal/archive"
)

func Serve(ctx context.Context, path string, cfg archive.Config, s *archive.Store, address string, secure bool) error {
	l, err := net.Listen("tcp", address)
	if err != nil {
		return err
	}
	defer l.Close()
	a, err := New(path, cfg, s, secure)
	if err != nil {
		return err
	}
	// Finish recovery before accepting requests, so a migration cannot race
	// startup writes or leave previously running jobs unrecovered.
	if err = a.recoverWorkers(); err != nil {
		return err
	}

	fmt.Fprintln(os.Stderr, "XM 管理页面 · Local: http://"+l.Addr().String())
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer a.migrations.stop()
	server := &http.Server{Handler: a.Handler(), ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 1 << 20, BaseContext: func(net.Listener) context.Context { return ctx }}
	serverErr := make(chan error, 1)
	workerErr := make(chan error, 1)
	go func() { serverErr <- server.Serve(l) }()
	go func() { workerErr <- a.runWorkers(ctx) }()
	go a.updater.Run(ctx)
	select {
	case <-ctx.Done():
	case <-a.restart:
		err = ErrMigrationRestart
	case <-a.updater.restart:
		err = ErrUpdateRestart
	case err = <-serverErr:
	case err = <-workerErr:
		cancel()
		_ = server.Close()
		return err
	}
	cancel()
	shutdown, stop := context.WithTimeout(context.Background(), 5*time.Second)
	defer stop()
	if e := server.Shutdown(shutdown); e != nil {
		_ = server.Close()
	}
	workerResult := <-workerErr
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return workerResult
}
