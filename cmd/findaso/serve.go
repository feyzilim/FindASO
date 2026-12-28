package main

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"findaso/internal/apple"
	"findaso/internal/httpapi"
	"findaso/internal/search"
	"github.com/jackc/pgx/v5/pgxpool"
)

func panelHealth(ctx context.Context) error {
	addr := os.Getenv("FINDASO_HTTP_ADDR")
	if addr == "" {
		return nil
	}
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return err
	}
	return probePanel(ctx, port, "")
}

func probePanel(ctx context.Context, port, token string) error {
	client := &http.Client{Timeout: 2 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	for _, p := range []string{"/", "/api/v1/status"} {
		req, err := http.NewRequestWithContext(ctx, "GET", "http://127.0.0.1:"+port+p, nil)
		if err != nil {
			return err
		}
		if token != "" {
			req.SetBasicAuth("findaso", token)
		}
		res, err := client.Do(req)
		if err != nil {
			return err
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK || (p == "/" && !strings.HasPrefix(res.Header.Get("Content-Type"), "text/html")) {
			return errors.New("local panel unavailable")
		}
		if p == "/api/v1/status" {
			var health struct {
				Live    bool                `json:"live"`
				Workers search.WorkerStatus `json:"workers"`
			}
			// Disk protection pauses intake deliberately. The scheduler and
			// the archive are still expected to run during that pause.
			if err := json.NewDecoder(res.Body).Decode(&health); err != nil || !health.Live || !health.Workers.Ready {
				return errors.New("scheduler or River is not ready")
			}
		}
	}
	return nil
}

func configureWorkers(s *search.Service, client *apple.Client, password string) {
	s.Ads.SetSessionKey([]byte(password))
	s.SetAIKey([]byte(password))
	s.AdsClient = client
}

func serve(parent context.Context, pool *pgxpool.Pool, s *search.Service) error {
	addr := os.Getenv("FINDASO_HTTP_ADDR")
	if addr == "" {
		return s.Run(parent)
	}
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	return servePanel(parent, s, listener, httpapi.New(pool, s, os.DirFS("/panel")))
}

func servePanel(parent context.Context, s *search.Service, listener net.Listener, handler http.Handler) error {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	server := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 35 * time.Second, IdleTimeout: 60 * time.Second,
		MaxHeaderBytes: 32 << 10,
		BaseContext:    func(net.Listener) context.Context { return ctx },
	}
	slog.Info("serving local FindASO panel", "addr", listener.Addr().String())
	done := make(chan error, 1)
	go func() {
		err := server.Serve(listener)
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
		done <- err
		cancel()
	}()
	stopped := make(chan error, 1)
	go func() {
		<-ctx.Done()
		drain, stop := context.WithTimeout(context.Background(), 8*time.Second)
		defer stop()
		stopped <- server.Shutdown(drain)
	}()
	workers := s.Run(ctx)
	cancel()
	return errors.Join(workers, <-done, <-stopped)
}
