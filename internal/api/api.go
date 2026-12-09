// Package api serves the JSON API.
package api

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"time"

	"pulse/internal/collect"
	"pulse/internal/config"
	"pulse/internal/store"
)

type API struct {
	st   *store.Store
	col  *collect.Collector
	set  *config.Store
	cfg  config.Config // values read once at start
	auth *auth
	hub  *hub

	// Host data that never changes, read once at start.
	host  string
	os    string
	cores int
}

func New(st *store.Store, col *collect.Collector, set *config.Store) *API {
	cfg := set.Get()
	host, osName, _, cores := collect.SystemInfo()
	return &API{
		st: st, col: col, set: set, cfg: cfg, auth: newAuth(cfg), hub: newHub(),
		host: host, os: osName, cores: cores,
	}
}

func (a *API) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /login", a.loginPage)
	mux.HandleFunc("POST /login", a.loginSubmit)
	mux.HandleFunc("POST /logout", a.logout)
	mux.HandleFunc("GET /api/system", a.system)
	mux.HandleFunc("GET /api/overview", a.overview)
	mux.HandleFunc("GET /api/interfaces", a.interfaces)
	mux.HandleFunc("GET /api/network", a.network)
	mux.HandleFunc("GET /api/traffic/hourly", a.hourly)
	mux.HandleFunc("GET /api/processes", a.processes)
	mux.HandleFunc("GET /api/settings", a.settingsGet)
	mux.HandleFunc("PUT /api/settings/alerts", a.settingsAlerts)
	mux.HandleFunc("PUT /api/settings/telegram", a.settingsTelegram)
	mux.HandleFunc("PUT /api/settings/view", a.settingsView)
	mux.HandleFunc("POST /api/settings/telegram/test", a.telegramTest)
	mux.HandleFunc("PUT /api/settings/password", a.settingsPassword)
	mux.HandleFunc("GET /api/stream", a.stream)
	if a.cfg.WebDir != "" {
		mux.Handle("/", http.FileServer(http.Dir(a.cfg.WebDir)))
	}
	return logRequests(securityHeaders(a.gate(mux)))
}

func securityHeaders(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "same-origin")
		h.ServeHTTP(w, r)
	})
}

func logRequests(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		h.ServeHTTP(w, r)
		log.Printf("%s %s %s", r.Method, r.URL.RequestURI(), time.Since(start).Round(time.Millisecond))
	})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("encode: %v", err)
	}
}

func fail(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func (a *API) rangeFrom(r *http.Request) (store.Range, bool) {
	key := r.URL.Query().Get("range")
	if key == "" {
		key = "24h"
	}
	return store.ParseRange(key)
}

type usage struct {
	Used    float64 `json:"used"`
	Total   float64 `json:"total"`
	Percent float64 `json:"percent"`
}

func (a *API) system(w http.ResponseWriter, r *http.Request) {
	memTotal, memUsed, swapTotal, swapUsed := collect.Memory()
	disk, err := collect.DiskUsage()
	if err != nil && !errors.Is(err, collect.ErrNotSupported) {
		log.Printf("disk: %v", err)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"hostname":       a.host,
		"os":             a.os,
		"uptime_seconds": int64(collect.Uptime().Seconds()),
		"cores":          a.cores,
		"sample_seconds": a.cfg.SampleSeconds,
		"mem":            usage{Used: memUsed, Total: memTotal, Percent: pct(memUsed, memTotal)},
		"swap":           usage{Used: swapUsed, Total: swapTotal, Percent: pct(swapUsed, swapTotal)},
		"disk":           disk,
	})
}

// processes returns the busiest processes. The collector caches the list for two
// seconds, so a page refresh cannot load the server.
func (a *API) processes(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"items": collect.Top(5)})
}

type latest struct {
	CPU  float64   `json:"cpu"`
	RAM  float64   `json:"ram"`
	Swap float64   `json:"swap"`
	Load []float64 `json:"load"`
}

func (a *API) overview(w http.ResponseWriter, r *http.Request) {
	rng, ok := a.rangeFrom(r)
	if !ok {
		fail(w, http.StatusBadRequest, "range must be 1h, 6h, 24h or 7d")
		return
	}
	now := time.Now().Unix()
	cpu, ram, swap, err := a.st.ResourceSeries(rng, now)
	if err != nil {
		log.Printf("overview: %v", err)
		fail(w, http.StatusInternalServerError, "database error")
		return
	}
	lat := latest{Load: []float64{0, 0, 0}}
	if smp, ok := a.col.Last(); ok {
		lat.CPU, lat.RAM, lat.Swap = smp.CPU, smp.RAM, smp.Swap
		lat.Load = []float64{smp.Load1, smp.Load5, smp.Load15}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"range":        rng.Key,
		"step_seconds": rng.Step,
		"latest":       lat,
		"series": map[string]any{
			"cpu":  cpu,
			"ram":  ram,
			"swap": swap,
		},
	})
}

type ifaceResp struct {
	Name    string  `json:"name"`
	IPv4    string  `json:"ipv4"`
	Up      bool    `json:"up"`
	RxBps   float64 `json:"rx_bps"`
	TxBps   float64 `json:"tx_bps"`
	RxToday float64 `json:"rx_today"`
	TxToday float64 `json:"tx_today"`
}

func (a *API) interfaces(w http.ResponseWriter, r *http.Request) {
	smp, _ := a.col.Last()
	totals, err := a.st.InterfaceTotals(startOfDay(time.Now()))
	if err != nil {
		log.Printf("interface totals: %v", err)
	}
	out := []ifaceResp{}
	for _, ifc := range a.col.Interfaces() {
		row := ifaceResp{Name: ifc.Name, IPv4: ifc.Addr, Up: ifc.Up}
		if rate, ok := smp.Net[ifc.Name]; ok {
			row.RxBps = round(rate.RxBps)
			row.TxBps = round(rate.TxBps)
		}
		if b, ok := totals[ifc.Name]; ok {
			row.RxToday, row.TxToday = b.Rx, b.Tx
		}
		out = append(out, row)
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *API) network(w http.ResponseWriter, r *http.Request) {
	rng, ok := a.rangeFrom(r)
	if !ok {
		fail(w, http.StatusBadRequest, "range must be 1h, 6h, 24h or 7d")
		return
	}
	iface := r.URL.Query().Get("iface")
	if iface == "" {
		iface = a.defaultIface()
	}
	if iface == "" {
		fail(w, http.StatusServiceUnavailable, "no interface found")
		return
	}
	now := time.Now().Unix()
	rx, tx, err := a.st.NetSeries(rng, iface, now)
	if err != nil {
		log.Printf("network: %v", err)
		fail(w, http.StatusInternalServerError, "database error")
		return
	}
	var nowRx, nowTx float64
	if smp, ok := a.col.Last(); ok {
		if rate, ok := smp.Net[iface]; ok {
			nowRx, nowTx = round(rate.RxBps), round(rate.TxBps)
		}
	}
	totRx, totTx, err := a.st.Totals(iface, now-86400)
	if err != nil {
		log.Printf("network totals: %v", err)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"iface":        iface,
		"range":        rng.Key,
		"step_seconds": rng.Step,
		"now":          map[string]float64{"rx_bps": nowRx, "tx_bps": nowTx},
		"totals_24h":   map[string]float64{"rx_bytes": totRx, "tx_bytes": totTx},
		"series":       map[string]any{"rx": rx, "tx": tx},
	})
}

func (a *API) hourly(w http.ResponseWriter, r *http.Request) {
	iface := r.URL.Query().Get("iface")
	if iface == "" {
		iface = a.defaultIface()
	}
	if iface == "" {
		fail(w, http.StatusServiceUnavailable, "no interface found")
		return
	}
	hours, err := a.st.Hourly(iface, time.Now().Unix())
	if err != nil {
		log.Printf("hourly: %v", err)
		fail(w, http.StatusInternalServerError, "database error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"iface": iface, "hours": hours})
}

// defaultIface returns the interface from the settings when the host has it,
// else the first one.
func (a *API) defaultIface() string {
	ifaces := a.col.Interfaces()
	want := a.set.Get().Interface
	for _, ifc := range ifaces {
		if ifc.Name == want {
			return want
		}
	}
	if len(ifaces) > 0 {
		return ifaces[0].Name
	}
	return ""
}

func pct(part, whole float64) float64 {
	if whole <= 0 {
		return 0
	}
	return round(100 * part / whole)
}

func startOfDay(t time.Time) int64 {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, t.Location()).Unix()
}

func round(v float64) float64 {
	return float64(int64(v*100+0.5)) / 100
}
