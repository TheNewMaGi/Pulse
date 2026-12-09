// Command pulse collects VPS metrics, stores them in SQLite and serves the
// JSON API plus the static UI.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/crypto/bcrypt"

	"pulse/internal/alert"
	"pulse/internal/api"
	"pulse/internal/collect"
	"pulse/internal/config"
	"pulse/internal/report"
	"pulse/internal/store"
	"pulse/internal/telegram"
)

func main() {
	cfgPath := flag.String("config", "", "path to the JSON config file")
	hashOnly := flag.Bool("hash-password", false, "read a password from stdin, print its bcrypt hash and exit")
	flag.Parse()

	if *hashOnly {
		pw, err := io.ReadAll(io.LimitReader(os.Stdin, 4096))
		if err != nil {
			log.Fatalf("read password: %v", err)
		}
		plain := strings.TrimRight(string(pw), "\r\n")
		if plain == "" {
			log.Fatal("password is empty")
		}
		if len(plain) > 72 {
			log.Fatal("password is longer than 72 bytes")
		}
		h, err := bcrypt.GenerateFromPassword([]byte(plain), bcrypt.DefaultCost)
		if err != nil {
			log.Fatalf("hash: %v", err)
		}
		fmt.Println(string(h))
		return
	}

	// The database folder is needed before the settings file can be found, so
	// the file is read once on its own first.
	pre, err := config.Load(*cfgPath)
	if err != nil {
		log.Fatalf("config: %v", err)
	}
	settingsPath := filepath.Join(filepath.Dir(pre.DBFile), "settings.json")
	cs, err := config.Open(*cfgPath, settingsPath)
	if err != nil {
		log.Fatalf("config: %v", err)
	}
	cfg := cs.Get()

	st, err := store.Open(cfg.DBFile)
	if err != nil {
		log.Fatalf("database: %v", err)
	}
	defer st.Close()

	col := collect.New(cfg.IgnorePrefixes)
	host, _, _, _ := collect.SystemInfo()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	svc := api.New(st, col, cs)
	go collectLoop(ctx, st, col, svc, time.Duration(cfg.SampleSeconds)*time.Second)
	go rollupLoop(ctx, st, cfg)
	go alertLoop(ctx, cs, col, host)
	go telegramLoop(ctx, cs, st, col, host)

	srv := &http.Server{
		Addr:              cfg.Bind,
		Handler:           svc.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		// WriteTimeout stays 0: the event stream is a long response.
		IdleTimeout: 60 * time.Second,
	}
	go func() {
		<-ctx.Done()
		shut, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := srv.Shutdown(shut); err != nil {
			log.Printf("shutdown: %v", err)
		}
	}()

	log.Printf("pulse listening on %s, sample every %ds, db %s", cfg.Bind, cfg.SampleSeconds, cfg.DBFile)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("server: %v", err)
	}
	log.Print("stopped")
}

func collectLoop(ctx context.Context, st *store.Store, col *collect.Collector, svc *api.API, every time.Duration) {
	tick := func() {
		smp := col.Sample(time.Now())
		if err := st.Save(smp); err != nil {
			log.Printf("save: %v", err)
		}
		svc.Publish(smp)
	}
	tick() // prime the counters so the first stored sample has rates
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			tick()
		}
	}
}

// alertLoop looks at the newest sample every 30 seconds and sends a message
// when a limit is passed. It reads the limits again on every tick, so a change
// in the settings page works without a restart.
func alertLoop(ctx context.Context, cs *config.Store, col *collect.Collector, host string) {
	n := alert.New(cs.Get().Alerts, host)
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			n.Update(cs.Get().Alerts)
			if !n.Enabled() {
				continue
			}
			smp, ok := col.Last()
			if !ok {
				continue
			}
			disk, _ := collect.DiskUsage()
			n.Check(smp, disk, col.Interfaces())
		}
	}
}

// telegramLoop sends the short report on the timer from the settings page. It
// waits one full interval after a start, so a restart sends nothing.
func telegramLoop(ctx context.Context, cs *config.Store, st *store.Store, col *collect.Collector, host string) {
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	last := time.Now()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-t.C:
			tg := cs.Get().Telegram
			if !tg.Enabled() {
				last = now
				continue
			}
			if now.Sub(last) < time.Duration(tg.EveryMinutes)*time.Minute {
				continue
			}
			last = now
			text := report.Text(report.Collect(host, cs.Get().Interface, col, st))
			go func() {
				sendCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
				defer cancel()
				if err := telegram.Send(sendCtx, tg.BotToken, tg.ChatID, text); err != nil {
					log.Printf("telegram: %v", err)
					return
				}
				log.Print("telegram: report sent")
			}()
		}
	}
}

func rollupLoop(ctx context.Context, st *store.Store, cfg config.Config) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	lastRetention := time.Time{}
	if err := st.Rollup(time.Now().Unix()); err != nil { // fill the charts at start
		log.Printf("rollup: %v", err)
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			now := time.Now().Unix()
			if err := st.Rollup(now); err != nil {
				log.Printf("rollup: %v", err)
			}
			if time.Since(lastRetention) > time.Hour {
				if err := st.Retention(now, cfg.RawHours, cfg.FiveMinDays, cfg.HourlyDays); err != nil {
					log.Printf("retention: %v", err)
				}
				lastRetention = time.Now()
			}
		}
	}
}
