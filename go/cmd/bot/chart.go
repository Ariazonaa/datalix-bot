package main

import (
	"bytes"
	"io"
	"strings"

	"github.com/bwmarrin/discordgo"
	chart "github.com/wcharczuk/go-chart/v2"
	"github.com/wcharczuk/go-chart/v2/drawing"

	"datalixbot/internal/datalix"
)

// Dark, Discord-matching chart palette.
var (
	chartBG     = drawing.Color{R: 43, G: 45, B: 49, A: 255}    // #2B2D31 embed bg
	chartText   = drawing.Color{R: 181, G: 186, B: 193, A: 255} // #B5BAC1 muted text
	chartGrid   = drawing.Color{R: 60, G: 63, B: 69, A: 255}    // subtle grid
	chartAccent = drawing.Color{R: 88, G: 101, B: 242, A: 255}  // #5865F2 blurple
)

// trafficChartFile renders a modern daily-traffic bar chart (GB/day) as a PNG.
func trafficChartFile(points []datalix.TrafficPoint) *discordgo.File {
	if len(points) == 0 {
		return nil
	}
	if len(points) > 20 {
		points = points[len(points)-20:]
	}
	bars := make([]chart.Value, 0, len(points))
	maxVal := 0.0
	for _, p := range points {
		gb := (p.In.Float() + p.Out.Float()) / 1024
		if gb > maxVal {
			maxVal = gb
		}
		bars = append(bars, chart.Value{
			Value: gb,
			Label: shortDate(p.Date),
			Style: chart.Style{FillColor: chartAccent, StrokeColor: chartAccent},
		})
	}
	yMax := maxVal * 1.25
	if yMax < 0.1 { // a single bar gives min==max ("invalid data range")
		yMax = 1
	}
	bc := chart.BarChart{
		Title:      "Traffic pro Tag (GB)",
		TitleStyle: chart.Style{FontColor: chartText, FontSize: 15},
		Background: chart.Style{FillColor: chartBG, Padding: chart.Box{Top: 55, Left: 20, Right: 25, Bottom: 25}},
		Canvas:     chart.Style{FillColor: chartBG},
		Width:      820,
		Height:     360,
		BarWidth:   48,
		BarSpacing: 16,
		XAxis:      chart.Style{FontColor: chartText, StrokeColor: chartGrid},
		YAxis: chart.YAxis{
			Style:          chart.Style{FontColor: chartText, StrokeColor: chartGrid},
			GridMajorStyle: chart.Style{StrokeColor: chartGrid, StrokeWidth: 1},
			Range:          &chart.ContinuousRange{Min: 0, Max: yMax},
		},
		Bars: bars,
	}
	return renderPNG(bc, "traffic.png")
}

// cpuChart renders a modern filled line chart of CPU% samples (the /live graph).
func cpuChart(samples []float64) *discordgo.File {
	if len(samples) == 0 {
		return nil
	}
	xs := make([]float64, len(samples))
	for i := range samples {
		xs[i] = float64(i)
	}
	xMax := float64(len(samples) - 1)
	if xMax < 1 {
		xMax = 1
	}
	graph := chart.Chart{
		Title:      "CPU-Auslastung (%)",
		TitleStyle: chart.Style{FontColor: chartText, FontSize: 14},
		Background: chart.Style{FillColor: chartBG, Padding: chart.Box{Top: 45, Left: 10, Right: 20, Bottom: 15}},
		Canvas:     chart.Style{FillColor: chartBG},
		Width:      720,
		Height:     280,
		XAxis:      chart.XAxis{Style: chart.Hidden(), Range: &chart.ContinuousRange{Min: 0, Max: xMax}},
		YAxis: chart.YAxis{
			Style:          chart.Style{FontColor: chartText, StrokeColor: chartGrid},
			GridMajorStyle: chart.Style{StrokeColor: chartGrid, StrokeWidth: 1},
			Range:          &chart.ContinuousRange{Min: 0, Max: 100},
		},
		Series: []chart.Series{
			chart.ContinuousSeries{
				XValues: xs,
				YValues: samples,
				Style: chart.Style{
					StrokeColor: chartAccent,
					StrokeWidth: 2.6,
					FillColor:   chartAccent.WithAlpha(55),
				},
			},
		},
	}
	return renderPNG(graph, "live.png")
}

// renderPNG renders any go-chart to a PNG discordgo.File (nil on error).
func renderPNG(c interface {
	Render(chart.RendererProvider, io.Writer) error
}, name string) *discordgo.File {
	var buf bytes.Buffer
	if err := c.Render(chart.PNG, &buf); err != nil {
		return nil
	}
	return &discordgo.File{Name: name, ContentType: "image/png", Reader: &buf}
}

// shortDate turns "2026-06-22 02:00:00" into "22.06".
func shortDate(s string) string {
	fields := strings.Fields(s)
	if len(fields) == 0 {
		return s
	}
	if p := strings.Split(fields[0], "-"); len(p) == 3 {
		return p[2] + "." + p[1]
	}
	return fields[0]
}
