package source

import (
	"context"
	"fmt"
	"os"
	"time"

	"gopkg.in/yaml.v3"
)

// Fake is an in-memory source for local development and tests. Load it from
// a YAML file with LoadFake so the UI can be run with no GCP access.
type Fake struct {
	// Secrets maps project -> secret name -> fake secret.
	Secrets map[string]map[string]FakeSecret `yaml:"secrets"`
}

type FakeSecret struct {
	Data   string            `yaml:"data"`
	Labels map[string]string `yaml:"labels"`
	Denied bool              `yaml:"denied"`
}

func LoadFake(path string) (*Fake, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var f Fake
	if err := yaml.Unmarshal(b, &f); err != nil {
		return nil, fmt.Errorf("decode fake secrets: %w", err)
	}
	return &f, nil
}

func (f *Fake) Close() error { return nil }

func (f *Fake) Access(_ context.Context, project, name, version string) (Payload, error) {
	s, ok := f.Secrets[project][name]
	if !ok {
		return Payload{}, fmt.Errorf("%w: projects/%s/secrets/%s", ErrNotFound, project, name)
	}
	if s.Denied {
		return Payload{}, fmt.Errorf("%w: projects/%s/secrets/%s", ErrPermissionDenied, project, name)
	}
	if version == "latest" {
		version = "1"
	}
	return Payload{
		Data:      []byte(s.Data),
		Version:   version,
		UpdatedAt: time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC),
		Labels:    s.Labels,
	}, nil
}

func (f *Fake) List(_ context.Context, project string, labels map[string]string) ([]Ref, error) {
	var out []Ref
	for name, s := range f.Secrets[project] {
		match := true
		for k, v := range labels {
			if s.Labels[k] != v {
				match = false
				break
			}
		}
		if match {
			out = append(out, Ref{Name: name, Labels: s.Labels})
		}
	}
	return out, nil
}
