package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	_ "net/http/pprof"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/redis/go-redis/v9"
)

const cacheKey = "telemetry:latest:v1"

var (
	requests = promauto.NewCounterVec(prometheus.CounterOpts{Name: "telemetry_http_requests_total", Help: "Completed API requests."}, []string{"route", "code"})
	latency  = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name: "telemetry_http_duration_seconds", Help: "API handler duration.",
		Buckets: []float64{.00025, .0005, .001, .0025, .005, .01, .025, .05, .1, .25, .5, 1},
	}, []string{"route", "mode"})
	observations = promauto.NewCounter(prometheus.CounterOpts{Name: "telemetry_scored_total", Help: "Observations scored against a full baseline."})
	anomalies    = promauto.NewCounter(prometheus.CounterOpts{Name: "telemetry_anomalies_total", Help: "Observations with absolute z-score above two."})
	cacheErrors  = promauto.NewCounter(prometheus.CounterOpts{Name: "telemetry_cache_errors_total", Help: "Redis read and write errors."})
	queueDrops   = promauto.NewCounter(prometheus.CounterOpts{Name: "telemetry_queue_dropped_total", Help: "Requests rejected by the bounded analytics queue."})
)

type result struct {
	body []byte
	err  error
}

type job struct {
	metric metric
	done   chan result
}

type service struct {
	redis *redis.Client
	jobs  chan job
	pod   string
}

func (s *service) run(ctx context.Context) {
	var baseline window
	var lastLog time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case j := <-s.jobs:
			frame := baseline.observe(j.metric, s.pod)
			report := frame.analyze()
			if report.Ready {
				observations.Inc()
			}
			if report.Anomaly {
				anomalies.Inc()
				if time.Since(lastLog) >= 5*time.Second {
					slog.Info("anomaly", "pod", s.pod, "seq", report.Sequence, "rps", report.Metric.RPS, "forecast", report.Forecast, "z", report.Z)
					lastLog = time.Now()
				}
			}
			body, err := json.Marshal(report)
			if err == nil {
				var raw []byte
				raw, err = json.Marshal(frame)
				if err == nil {
					err = s.redis.HSet(ctx, cacheKey, "report", body, "raw", raw).Err()
					if err != nil {
						cacheErrors.Inc()
					}
				}
			}
			j.done <- result{body: body, err: err}
		}
	}
}

func validMetric(m metric) bool {
	return !m.Timestamp.IsZero() && m.CPU >= 0 && m.CPU <= 100 && m.RPS >= 0 && m.RPS <= 1e9
}

func (s *service) ingest(w http.ResponseWriter, r *http.Request) (int, []byte) {
	defer r.Body.Close()
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	d.DisallowUnknownFields()
	var input struct {
		Timestamp time.Time `json:"timestamp"`
		CPU       *float64  `json:"cpu"`
		RPS       *float64  `json:"rps"`
	}
	if d.Decode(&input) != nil || input.CPU == nil || input.RPS == nil || d.Decode(new(any)) != io.EOF {
		return http.StatusBadRequest, []byte(`{"error":"expected timestamp, cpu and rps"}`)
	}
	m := metric{Timestamp: input.Timestamp, CPU: *input.CPU, RPS: *input.RPS}
	if !validMetric(m) {
		return http.StatusBadRequest, []byte(`{"error":"expected timestamp, cpu (0..100), rps (0..1e9)"}`)
	}
	j := job{metric: m, done: make(chan result, 1)}
	select {
	case s.jobs <- j:
	default:
		queueDrops.Inc()
		return http.StatusServiceUnavailable, []byte(`{"error":"analytics queue full"}`)
	}
	select {
	case out := <-j.done:
		if out.err != nil {
			return http.StatusServiceUnavailable, []byte(`{"error":"snapshot publication failed"}`)
		}
		return http.StatusAccepted, out.body
	case <-r.Context().Done():
		return http.StatusRequestTimeout, []byte(`{"error":"request canceled"}`)
	}
}

func (s *service) getAnalysis(r *http.Request, mode string) (int, []byte) {
	field := "report"
	if mode == "raw" {
		field = "raw"
	}
	body, err := s.redis.HGet(r.Context(), cacheKey, field).Bytes()
	if errors.Is(err, redis.Nil) {
		return http.StatusNotFound, []byte(`{"error":"submit a metric first"}`)
	}
	if err != nil {
		cacheErrors.Inc()
		return http.StatusServiceUnavailable, []byte(`{"error":"snapshot unavailable"}`)
	}
	if mode == "raw" {
		var frame snapshot
		if err = json.Unmarshal(body, &frame); err == nil {
			body, err = json.Marshal(frame.analyze())
		}
		if err != nil {
			return http.StatusInternalServerError, []byte(`{"error":"invalid snapshot"}`)
		}
	}
	return http.StatusOK, body
}

func reply(w http.ResponseWriter, route, mode string, start time.Time, code int, body []byte) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_, _ = w.Write(body)
	requests.WithLabelValues(route, http.StatusText(code)).Inc()
	latency.WithLabelValues(route, mode).Observe(time.Since(start).Seconds())
}

func (s *service) routes() *http.ServeMux {
	mux := http.NewServeMux()
	mux.Handle("GET /metrics", promhttp.Handler())
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		if s.redis.Ping(r.Context()).Err() != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("POST /metrics", func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		code, body := s.ingest(w, r)
		reply(w, "ingest", "standard", start, code, body)
	})
	mux.HandleFunc("GET /analyze", func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		mode := r.URL.Query().Get("mode")
		switch mode {
		case "", "cached":
			mode = "cached"
		case "raw":
		default:
			reply(w, "analyze", "invalid", start, http.StatusBadRequest, []byte(`{"error":"mode must be cached or raw"}`))
			return
		}
		code, body := s.getAnalysis(r, mode)
		reply(w, "analyze", mode, start, code, body)
	})
	return mux
}

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	address := os.Getenv("REDIS_ADDR")
	if address == "" {
		address = "127.0.0.1:6379"
	}
	pod, _ := os.Hostname()
	s := &service{
		redis: redis.NewClient(&redis.Options{
			Addr: address, Password: os.Getenv("REDIS_PASSWORD"), MaxRetries: -1,
			DialTimeout: 250 * time.Millisecond, ReadTimeout: 250 * time.Millisecond, WriteTimeout: 250 * time.Millisecond,
		}),
		jobs: make(chan job, 128),
		pod:  pod,
	}
	defer s.redis.Close()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	workerCtx, stopWorker := context.WithCancel(context.Background())
	defer stopWorker()
	go s.run(workerCtx)

	api := &http.Server{Addr: ":8080", Handler: s.routes(), ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 5 * time.Second, WriteTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second}
	debug := &http.Server{Addr: "127.0.0.1:6060", ReadHeaderTimeout: 3 * time.Second}
	go func() {
		if err := debug.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("pprof server", "error", err)
		}
	}()
	go func() {
		if err := api.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("API server", "error", err)
			stop()
		}
	}()
	slog.Info("service started", "pod", s.pod, "window", windowSize)
	<-ctx.Done()
	drain, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	_ = api.Shutdown(drain)
	_ = debug.Shutdown(drain)
}
