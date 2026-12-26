package main

import (
	"math"
	"time"
)

const windowSize = 50

type metric struct {
	Timestamp time.Time `json:"timestamp"`
	CPU       float64   `json:"cpu"`
	RPS       float64   `json:"rps"`
}

type point struct {
	CPU float64
	RPS float64
}

type snapshot struct {
	Current  metric
	Previous []point
	Pod      string
	Sequence uint64
}

type analysis struct {
	Metric   metric   `json:"metric"`
	Pod      string   `json:"pod"`
	Sequence uint64   `json:"sequence"`
	Count    int      `json:"baseline_count"`
	Ready    bool     `json:"baseline_ready"`
	Forecast float64  `json:"forecast_rps"`
	MeanCPU  float64  `json:"mean_cpu"`
	Sigma    float64  `json:"sigma_rps"`
	Z        *float64 `json:"z_score"`
	Anomaly  bool     `json:"anomaly"`
}

type window struct {
	data     [windowSize]point
	next     int
	count    int
	sequence uint64
}

func (w *window) observe(m metric, pod string) snapshot {
	// Copy the baseline before inserting the observation being scored.
	previous := make([]point, w.count)
	copy(previous, w.data[:w.count])
	w.data[w.next] = point{CPU: m.CPU, RPS: m.RPS}
	w.next = (w.next + 1) % windowSize
	w.count = min(w.count+1, windowSize)
	w.sequence++
	return snapshot{Current: m, Previous: previous, Pod: pod, Sequence: w.sequence}
}

func (s snapshot) analyze() analysis {
	n := len(s.Previous)
	out := analysis{Metric: s.Current, Count: n, Ready: n == windowSize, Pod: s.Pod, Sequence: s.Sequence}
	if n == 0 {
		return out
	}
	for _, p := range s.Previous {
		out.Forecast += p.RPS
		out.MeanCPU += p.CPU
	}
	out.Forecast /= float64(n)
	out.MeanCPU /= float64(n)
	var squares float64
	for _, p := range s.Previous {
		delta := p.RPS - out.Forecast
		squares += delta * delta
	}
	out.Sigma = math.Sqrt(squares / float64(n))
	if !out.Ready {
		return out
	}
	delta := s.Current.RPS - out.Forecast
	if out.Sigma == 0 {
		out.Anomaly = delta != 0
		return out
	}
	z := delta / out.Sigma
	out.Z, out.Anomaly = &z, math.Abs(z) > 2
	return out
}
