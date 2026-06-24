package main

import "testing"

func TestGermanFromString(t *testing.T) {
	cases := map[string]string{
		"2023-02-14 18:34:23":        "14.02.2023 18:34:23",
		"2022-04-26 15:12:14.782654": "26.04.2022 15:12:14",
		"":                           "—",
		"not a date":                 "not a date",
	}
	for in, want := range cases {
		if got := germanFromString(in); got != want {
			t.Errorf("germanFromString(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestGermanFromUnix(t *testing.T) {
	if got := germanFromUnix(0); got != "—" {
		t.Errorf("germanFromUnix(0) = %q, want %q", got, "—")
	}
	// Format must be DD.MM.YYYY HH:MM:SS (length 19, dots at 3 and 6).
	got := germanFromUnix(1676399663)
	if len(got) != 19 || got[2] != '.' || got[5] != '.' {
		t.Errorf("germanFromUnix returned unexpected format: %q", got)
	}
}
