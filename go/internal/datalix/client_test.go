package datalix

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

func TestRedact(t *testing.T) {
	cases := map[string]string{
		"https://backend.datalix.de/v1/service/abc/start?token=SECRET":  "https://backend.datalix.de/v1/service/abc/start?token=***",
		"https://backend.datalix.de/v1/user/apikey/SECRET?token=SECRET": "https://backend.datalix.de/v1/user/apikey/***?token=***",
		"https://backend.datalix.de/v1/user/apikey/SECRET":              "https://backend.datalix.de/v1/user/apikey/***",
		"https://backend.datalix.de/v1/service/list":                    "https://backend.datalix.de/v1/service/list",
	}
	for in, want := range cases {
		if got := redact(in); got != want {
			t.Errorf("redact(%q)\n  = %q\n  want %q", in, got, want)
		}
	}
}

// TestTransportErrorRedaction ensures a transport-level failure never leaks the
// token: net/http wraps the full request URL (incl. token=) into a *url.Error,
// so doURL must redact it before the error escapes to logs or users.
func TestTransportErrorRedaction(t *testing.T) {
	c := &Client{HTTP: &http.Client{}, BaseURL: "http://127.0.0.1:1/v1"}
	// A cancelled context yields an immediate transport error and skips the retry
	// backoff (doURL returns at once when ctx is already done).
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	url := c.serviceURL("svc123", "SUPERSECRET", "start")
	err := c.doURL(ctx, http.MethodGet, url, nil, nil)
	if err == nil {
		t.Fatal("expected a transport error, got nil")
	}
	if strings.Contains(err.Error(), "SUPERSECRET") {
		t.Errorf("token leaked in error: %q", err.Error())
	}
	if !strings.Contains(err.Error(), "token=***") {
		t.Errorf("expected redacted token in error, got: %q", err.Error())
	}
}

func TestFlexBool(t *testing.T) {
	cases := map[string]bool{
		"true": true, "false": false, "1": true, "0": false,
		"0.0": false, "1.0": true, `"true"`: true, `"0"`: false,
		"null": false, `""`: false,
	}
	for in, want := range cases {
		var f FlexBool
		if err := f.UnmarshalJSON([]byte(in)); err != nil {
			t.Errorf("FlexBool(%q): %v", in, err)
			continue
		}
		if bool(f) != want {
			t.Errorf("FlexBool(%q) = %v, want %v", in, bool(f), want)
		}
	}
}
