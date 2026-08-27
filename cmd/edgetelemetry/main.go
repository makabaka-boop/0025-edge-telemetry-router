// Command edgetelemetry is the entry point for the edge telemetry router.
package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"edgetelemetry/internal/config"
	"edgetelemetry/internal/model"
	"edgetelemetry/internal/parser"
	"edgetelemetry/internal/service"
	"edgetelemetry/internal/store"
	"edgetelemetry/internal/transport"
)

func main() {
	cfg := config.Load()
	if err := cfg.Validate(); err != nil {
		log.Fatalf("invalid configuration: %v", err)
	}

	st, err := store.Open(cfg.DBPath)
	if err != nil {
		log.Fatalf("open store: %v", err)
	}
	defer st.Close()

	reg := parser.NewRegistry()
	reg.Register(parser.TempSensorParser())
	reg.Register(parser.WaterMeterParser())
	reg.Register(parser.AirQualityParser())
	reg.Register(parser.PowerMeterParser())
	reg.Register(parser.GPSTrackerParser())

	svc := service.NewService(reg, st, cfg.EventStreamDir, cfg.StreamCriticalFile, cfg.ExpireWindow)

	sweeper := service.NewOfflineSweep(st, cfg.OfflineWindow, func(ev *model.Event) error {
		_, err := svc.RouteEvent(ev)
		return err
	})
	done := make(chan struct{})
	sweeper.Start(done, time.Minute)

	handler := transport.NewHandler(svc)

	srv := &http.Server{
		Addr:              cfg.ListenAddr(),
		Handler:           handler,
		ReadHeaderTimeout: cfg.ReadHeaderTimeout,
		ReadTimeout:       cfg.ReadTimeout,
		WriteTimeout:      cfg.WriteTimeout,
		IdleTimeout:       cfg.IdleTimeout,
	}

	go func() {
		log.Printf("edge telemetry router listening on %s", cfg.ListenAddr())
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("server error: %v", err)
		}
	}()

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	<-sig

	close(done)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		log.Printf("graceful shutdown error: %v", err)
	}
	log.Println("server stopped")
}
