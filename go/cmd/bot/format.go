package main

import (
	"time"
	_ "time/tzdata" // embed zoneinfo so Europe/Berlin resolves on Windows too
)

const germanLayout = "02.01.2006 15:04:05"

// berlin is the display timezone; falls back to local if zoneinfo is missing.
var berlin = func() *time.Location {
	if loc, err := time.LoadLocation("Europe/Berlin"); err == nil {
		return loc
	}
	return time.Local
}()

// germanFromUnix formats a unix timestamp as DD.MM.YYYY HH:MM:SS (Berlin time).
func germanFromUnix(sec int64) string {
	if sec <= 0 {
		return "—"
	}
	return time.Unix(sec, 0).In(berlin).Format(germanLayout)
}

// germanFromString reformats an API datetime string ("2006-01-02 15:04:05",
// optionally with fractional seconds) to the German format. Unparseable input
// is returned unchanged.
func germanFromString(s string) string {
	if s == "" {
		return "—"
	}
	for _, layout := range []string{
		"2006-01-02 15:04:05.999999",
		"2006-01-02 15:04:05",
		"15:04:05 02.01.2006", // Datalix backup created_on, e.g. "17:33:28 22.06.2026"
		time.RFC3339,
	} {
		if t, err := time.ParseInLocation(layout, s, berlin); err == nil {
			return t.Format(germanLayout)
		}
	}
	return s
}
