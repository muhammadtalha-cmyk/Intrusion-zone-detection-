package main

import (
	"context"
	"flag"
	"intrusionguard/internal/api"
	"intrusionguard/internal/camera"
	"intrusionguard/internal/config"
	"intrusionguard/internal/model"
	"intrusionguard/internal/recorder"
	"intrusionguard/internal/store"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"
	_ "time/tzdata"
)

func main() {
	path := flag.String("config", "", "optional JSON config")
	flag.Parse()
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	if e := run(*path); e != nil {
		slog.Error("startup failed", "error", e.Error())
		os.Exit(1)
	}
}
func run(path string) error {
	c, e := config.Load(path)
	if e != nil {
		return e
	}
	s, e := store.Open(c.DataDir, c.AdminUser, c.AdminPassword)
	if e != nil {
		return e
	}
	defer s.DB.Close()
	if c.Demo {
		cs, e := s.Cameras()
		if e != nil {
			return e
		}
		if len(cs) == 0 {
			abs, e := filepath.Abs("demo.mp4")
			if e != nil {
				return e
			}
			cam := model.Camera{Name: "Demo field · synthetic detector", URL: abs, Enabled: true, FPS: 5, Settings: model.DefaultSettings()}
			if e = s.SaveCamera(&cam); e != nil {
				return e
			}
			z := model.DefaultZone()
			z.Name = "Fence zone"
			z.CameraID = cam.ID
			z.Points = []model.Point{{X: .3, Y: .2}, {X: .7, Y: .2}, {X: .7, Y: .95}, {X: .3, Y: .95}}
			if e = s.SaveZone(&z); e != nil {
				return e
			}
		}
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	hub := api.NewHub()
	mgr := camera.New(ctx, c, s, hub.Publish)
	defer mgr.Close()
	cs, e := s.Cameras()
	if e != nil {
		return e
	}
	for _, cam := range cs {
		mgr.Apply(cam)
	}
	srv := &http.Server{Addr: c.Listen, Handler: api.New(ctx, c, s, mgr, hub).Handler(), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16384}
	errch := make(chan error, 1)
	go func() { errch <- srv.ListenAndServe() }()
	slog.Info("server ready", "listen", c.Listen, "detector", c.Detector)
	tick := time.NewTicker(10 * time.Second)
	defer tick.Stop()
	for {
		select {
		case e := <-errch:
			cancel()
			if e == http.ErrServerClosed {
				return nil
			}
			return e
		case <-ctx.Done():
			shutdown, stop := context.WithTimeout(context.Background(), 5*time.Second)
			defer stop()
			srv.Shutdown(shutdown)
			srv.Close()
			return nil
		case <-tick.C:
			if e := recorder.Retain(c); e != nil {
				slog.Warn("media retention pressure", "error", e.Error())
				hub.Publish("error", e.Error())
			}
			hub.Publish("status", nil)
		}
	}
}
