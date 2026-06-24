package main

import (
	"io"
	"testing"

	"datalixbot/internal/datalix"
)

func TestTrafficChart(t *testing.T) {
	pts := []datalix.TrafficPoint{
		{Date: "2026-06-20 02:00:00", In: 800, Out: 1500},
		{Date: "2026-06-21 02:00:00", In: 1200, Out: 2600},
		{Date: "2026-06-22 02:00:00", In: 1795, Out: 3822},
	}
	f := trafficChartFile(pts)
	if f == nil {
		t.Fatal("chart returned nil")
	}
	b, err := io.ReadAll(f.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if len(b) < 1000 || string(b[1:4]) != "PNG" {
		t.Fatalf("not a PNG (len=%d)", len(b))
	}
	t.Logf("PNG rendered (%d pts), %d bytes", len(pts), len(b))
}

func TestTrafficChartOnePoint(t *testing.T) {
	f := trafficChartFile([]datalix.TrafficPoint{{Date: "2026-06-22 02:00:00", In: 1795, Out: 3822}})
	if f == nil {
		t.Fatal("1-point chart returned nil")
	}
	b, _ := io.ReadAll(f.Reader)
	t.Logf("1-point PNG: %d bytes", len(b))
}

func TestCPUChart(t *testing.T) {
	for _, n := range []int{1, 2, 12} {
		s := make([]float64, n)
		for i := range s {
			s[i] = float64(i*7%100) + 3
		}
		f := cpuChart(s)
		if f == nil {
			t.Fatalf("cpuChart(%d samples) returned nil", n)
		}
		b, _ := io.ReadAll(f.Reader)
		t.Logf("cpuChart %d samples -> %d bytes", n, len(b))
	}
}
