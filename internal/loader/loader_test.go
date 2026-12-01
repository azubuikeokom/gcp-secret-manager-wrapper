package loader

import (
	"context"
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
