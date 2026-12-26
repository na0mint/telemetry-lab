package main

import (
	"encoding/json"
	"fmt"
	"math"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWindowUsesPreviousFifty(t *testing.T) {
	var w window
	for i := 1; i <= 50; i++ {
		r := w.observe(metric{RPS: float64(i)}, "test").analyze()
		if r.Ready || r.Anomaly {
			t.Fatalf("premature decision at observation %d", i)
		}
	}
	r := w.observe(metric{RPS: 500}, "test").analyze()
	if !r.Ready || r.Count != 50 || r.Forecast != 25.5 || !r.Anomaly {
		t.Fatalf("unexpected report: %+v", r)
	}
	r = w.observe(metric{RPS: 500}, "test").analyze()
	if r.Forecast != (25.5*50-1+500)/50 {
		t.Fatalf("oldest observation not evicted: %+v", r)
	}
}

func TestConstantBaseline(t *testing.T) {
	var w window
	for i := 0; i < windowSize; i++ {
		w.observe(metric{RPS: 100}, "test")
	}
	r := w.observe(metric{RPS: 100}, "test").analyze()
	if r.Anomaly || r.Z != nil {
		t.Fatalf("unexpected flag on constant baseline: %+v", r)
	}
	r = w.observe(metric{RPS: 200}, "test").analyze()
	if !r.Anomaly || r.Z != nil {
		t.Fatalf("departure with zero sigma: %+v", r)
	}
	if _, err := json.Marshal(r); err != nil {
		t.Fatal(err)
	}
}

func TestSyntheticSignal(t *testing.T) {
	var w window
	rng := rand.New(rand.NewSource(42))
	var tp, tn, fp, fn, correct, regular int
	var absoluteError float64
	for i := 0; i < 10050; i++ {
		rps := 500 + 16*math.Sin(float64(i)/125) + 10*rng.NormFloat64()
		isSpike := i >= 50 && i%83 == 0
		if isSpike {
			rps += 120
		}
		a := w.observe(metric{CPU: 35, RPS: rps}, "synthetic").analyze()
		if !a.Ready {
			continue
		}
		switch {
		case isSpike && a.Anomaly:
			tp++
		case isSpike:
			fn++
		case a.Anomaly:
			fp++
		default:
			tn++
		}
		if !isSpike {
			regular++
			err := math.Abs(a.Forecast - rps)
			absoluteError += err
			if err/rps <= .1 {
				correct++
			}
		}
	}
	forecastAccuracy := 100 * float64(correct) / float64(regular)
	fpr := 100 * float64(fp) / float64(fp+tn)
	accuracy := float64(tp+tn) / float64(tp+tn+fp+fn)
	recall := float64(tp) / float64(tp+fn)
	precision := float64(tp) / float64(tp+fp)
	fmt.Printf("seed=42 warmup=50 scored=%d regular=%d TP=%d TN=%d FP=%d FN=%d\n", tp+tn+fp+fn, regular, tp, tn, fp, fn)
	fmt.Printf("forecast_hit_10pct=%.2f%% MAE=%.3f RPS accuracy=%.2f%% recall=%.2f%% precision=%.2f%% FPR=%.2f%%\n", forecastAccuracy, absoluteError/float64(regular), 100*accuracy, 100*recall, 100*precision, fpr)
	if forecastAccuracy <= 70 || accuracy <= .7 || recall <= .7 || fpr >= 10 {
		t.Fail()
	}
}

func TestRejectMalformedInput(t *testing.T) {
	s := &service{jobs: make(chan job, 1)}
	for _, body := range []string{
		`{}`,
		`{"timestamp":"2026-01-01T12:00:00Z","cpu":50}`,
		`{"timestamp":"2026-01-01T12:00:00Z","cpu":101,"rps":0}`,
		`{"timestamp":"2026-01-01T12:00:00Z","cpu":0,"rps":0}{}`,
		`{"timestamp":"2026-01-01T12:00:00Z","cpu":null,"rps":0}`,
	} {
		w := httptest.NewRecorder()
		s.routes().ServeHTTP(w, httptest.NewRequest("POST", "/metrics", strings.NewReader(body)))
		if w.Code != http.StatusBadRequest {
			t.Fatalf("%s returned %d", body, w.Code)
		}
	}
}
