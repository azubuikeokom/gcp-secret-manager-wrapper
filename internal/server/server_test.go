package server

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/azubuikeokom/gcp-secret-manager-wrapper/internal/model"
	"github.com/azubuikeokom/gcp-secret-manager-wrapper/internal/render"
)

func newTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	r, err := render.New()
	if err != nil {
		t.Fatal(err)
	}
	load := func(context.Context) []model.Secret {
		return []model.Secret{{
			Project: "p", Name: "api", Group: "G", Format: "env", Version: "3",
			Entries: []model.Entry{{Key: "TOKEN", Value: "hunter2"}, {Key: "HTML", Value: "<script>x</script>"}},
		}}
	}
	s := New(Options{CacheTTL: time.Minute}, load, r, slog.New(slog.NewTextHandler(io.Discard, nil)))
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)
	return ts
}

func TestPageNeverContainsValues(t *testing.T) {
	ts := newTestServer(t)
	res, err := http.Get(ts.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	body := string(b)
	if res.StatusCode != 200 || !strings.Contains(body, "TOKEN") {
		t.Fatalf("status %d, body missing key", res.StatusCode)
	}
	if strings.Contains(body, "hunter2") {
		t.Fatal("page leaked a secret value")
	}
	if res.Header.Get("Cache-Control") != "no-store" || res.Header.Get("Content-Security-Policy") == "" {
		t.Fatal("missing security headers")
	}
}

func TestReveal(t *testing.T) {
	ts := newTestServer(t)
	post := func(body string, withHeader bool) *http.Response {
		req, _ := http.NewRequest("POST", ts.URL+"/api/reveal", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if withHeader {
			req.Header.Set("X-Requested-With", "smw")
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}

	res := post(`{"project":"p","secret":"api","key":"TOKEN"}`, true)
	b, _ := io.ReadAll(res.Body)
	if res.StatusCode != 200 || !strings.Contains(string(b), "hunter2") {
		t.Fatalf("reveal: %d %s", res.StatusCode, b)
	}
	if res := post(`{"project":"p","secret":"api","key":"TOKEN"}`, false); res.StatusCode != http.StatusForbidden {
		t.Fatalf("missing CSRF header should be 403, got %d", res.StatusCode)
	}
	if res := post(`{"project":"p","secret":"api","key":"NOPE"}`, true); res.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown key should be 404, got %d", res.StatusCode)
	}
}

func TestHealth(t *testing.T) {
	ts := newTestServer(t)
	if res, _ := http.Get(ts.URL + "/healthz"); res.StatusCode != 200 {
		t.Fatalf("healthz %d", res.StatusCode)
	}
}
