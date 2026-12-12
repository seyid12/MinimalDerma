package main

import (
	"context"
	"encoding/json"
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

	"salon-saas/internal/desktop"
	"salon-saas/internal/localstore"
)

const defaultDesktopAddr = "127.0.0.1:18420"

func main() {
	var (
		dataDir   = flag.String("data", "", "Veri klasörü (boş bırakılırsa otomatik Belgeler/SalonTakip)")
		addr      = flag.String("addr", defaultDesktopAddr, "Yerel dinleme adresi")
		noBrowser = flag.Bool("no-browser", false, "Tarayıcı penceresini otomatik açma")
	)
	flag.Parse()

	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))

	// If SalonTakip is already running on the default local port, simply focus/open it.
	if isAlreadyRunning(*addr) {
		url := "http://" + *addr
		logger.Info("salon_desktop_already_running", "url", url)
		if !*noBrowser {
			openAppWindow(url)
		}
		return
	}

	dir := *dataDir
	if dir == "" {
		var err error
		dir, err = localstore.DefaultDataDir()
		if err != nil {
			logger.Error("failed to resolve data directory", "error", err)
			os.Exit(1)
		}
	}

	store, err := localstore.Open(dir)
	if err != nil {
		logger.Error("failed to open local store", "dir", dir, "error", err)
		os.Exit(1)
	}

	rootCtx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	srv, err := desktop.NewServer(store, logger, stop)
	if err != nil {
		logger.Error("failed to initialize desktop server", "error", err)
		os.Exit(1)
	}

	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		// Fall back to an ephemeral localhost port if 18420 is occupied by another program.
		ln, err = net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			logger.Error("failed to bind local port", "error", err)
			os.Exit(1)
		}
	}
	actualURL := fmt.Sprintf("http://%s", ln.Addr().String())

	httpServer := &http.Server{
		Handler:           srv.Router(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		logger.Info("salon_desktop_started", "url", actualURL, "data_dir", store.Dir())
		if err := httpServer.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	if !*noBrowser {
		go func() {
			time.Sleep(250 * time.Millisecond)
			openAppWindow(actualURL)
		}()
	}

	select {
	case err := <-errCh:
		if err != nil {
			logger.Error("desktop server error", "error", err)
		}
	case <-rootCtx.Done():
		logger.Info("salon_desktop_shutting_down")
	}

	shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = httpServer.Shutdown(shutCtx)
}

func isAlreadyRunning(addr string) bool {
	client := &http.Client{Timeout: 400 * time.Millisecond}
	resp, err := client.Get("http://" + addr + "/healthz")
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false
	}
	var payload map[string]string
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return false
	}
	return payload["mode"] == "desktop"
}
