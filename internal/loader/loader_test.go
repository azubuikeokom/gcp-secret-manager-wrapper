package loader

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/azubuikeokom/gcp-secret-manager-wrapper/internal/config"
	"github.com/azubuikeokom/gcp-secret-manager-wrapper/internal/model"
	"github.com/azubuikeokom/gcp-secret-manager-wrapper/internal/source"
)

func TestLoad(t *testing.T) {
	fake := &source.Fake{Secrets: map[string]map[string]source.FakeSecret{
		"p": {
			"good":   {Data: `{"A":"1"}`, Labels: map[string]string{"team": "x"}},
			"broken": {Data: `{nope`, Labels: map[string]string{"team": "x"}},
			"locked": {Data: `{}`, Denied: true},
		},
	}}
	cfg := &config.Config{
		Server: config.Server{FetchTimeout: time.Second, Concurrency: 2},
		Sources: []config.Source{{
			Project: "p",
			Secrets: []config.Secret{
				{Name: "good", Group: "G", Format: config.FormatJSON, Version: "latest"},
				{Name: "locked", Group: "G", Format: config.FormatJSON, Version: "latest"},
				{Name: "missing", Group: "G", Format: config.FormatJSON, Version: "latest"},
			},
			Discover: &config.Discover{Labels: map[string]string{"team": "x"}, Format: config.FormatJSON, Group: "D"},
		}},
	}

	got := map[string]model.Secret{}
	for _, s := range New(cfg, fake).Load(context.Background()) {
		got[s.Name] = s
	}

	if len(got) != 4 {
		t.Fatalf("want 4 secrets (good once, broken via discovery, locked, missing), got %d: %v", len(got), got)
	}
	if g := got["good"]; g.Error != "" || len(g.Entries) != 1 || g.Entries[0].Value != "1" || g.Group != "G" {
		t.Errorf("good: %+v", g)
	}
	if b := got["broken"]; b.Group != "D" || b.Error == "" {
		t.Errorf("broken should be discovered with a parse error: %+v", b)
	}
	if l := got["locked"]; l.Error != "permission denied" {
		t.Errorf("locked: %+v", l)
	}
	if m := got["missing"]; m.Error != "not found" {
		t.Errorf("missing: %+v", m)
	}
}

func TestDiscoverEmptyLabelsLoadsAll(t *testing.T) {
	fake := &source.Fake{Secrets: map[string]map[string]source.FakeSecret{
		"p": {
			"labelled":   {Data: `{"A":"1"}`, Labels: map[string]string{"team": "x"}},
			"unlabelled": {Data: `{"B":"2"}`},
		},
		"other": {"elsewhere": {Data: `{"C":"3"}`}},
	}}
	cfg := &config.Config{
		Server: config.Server{FetchTimeout: time.Second, Concurrency: 2},
		Sources: []config.Source{{
			Project:  "p",
			Discover: &config.Discover{Format: config.FormatJSON, Group: "All"},
		}},
	}
	got := map[string]bool{}
	for _, s := range New(cfg, fake).Load(context.Background()) {
		if s.Error != "" {
			t.Errorf("%s: %s", s.Name, s.Error)
		}
		got[s.Name] = true
	}
	if len(got) != 2 || !got["labelled"] || !got["unlabelled"] {
		t.Fatalf("want both secrets in project p only, got %v", got)
	}
}

// errSource fails every call with err.
type errSource struct{ err error }

func (e errSource) Access(context.Context, string, string, string) (source.Payload, error) {
	return source.Payload{}, e.err
}
func (e errSource) List(context.Context, string, map[string]string) ([]source.Ref, error) {
	return nil, e.err
}
func (errSource) Close() error { return nil }

func TestErrorsAreShort(t *testing.T) {
	long := `rpc error: code = Unavailable desc = transport: per-RPC creds failed due to error: oauth2: "invalid_grant" "reauth related error (invalid_rapt)"`
	tests := map[string]struct {
		err  error
		want string
	}{
		"unauthenticated": {fmt.Errorf("%w: %s", source.ErrUnauthenticated, long), model.ErrNotAuthenticated},
		"unavailable":     {fmt.Errorf("%w: boom", source.ErrUnavailable), model.ErrUnavailable},
		"unknown":         {errors.New(long), model.ErrFetchFailed},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			cfg := &config.Config{
				Server: config.Server{FetchTimeout: time.Second, Concurrency: 1},
				Sources: []config.Source{
					{Project: "p", Secrets: []config.Secret{{Name: "s", Group: "G", Format: config.FormatJSON, Version: "latest"}}},
					{Project: "q", Discover: &config.Discover{Format: config.FormatJSON, Group: "D"}},
				},
			}
			got := New(cfg, errSource{tt.err}).Load(context.Background())
			if len(got) != 2 {
				t.Fatalf("want 2 results (one secret, one discovery), got %d", len(got))
			}
			for _, s := range got {
				if s.Error != tt.want {
					t.Errorf("%s: error = %q, want %q", s.Name, s.Error, tt.want)
				}
			}
			page := model.BuildPage(got, time.Now(), "")
			if page.AuthError != (tt.want == model.ErrNotAuthenticated) {
				t.Errorf("AuthError = %v", page.AuthError)
			}
		})
	}
}
