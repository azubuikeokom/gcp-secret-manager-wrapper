// Package loader runs the fetch -> parse -> marshal pipeline for every
// secret in config, concurrently, and never fails the whole set for one bad secret.
package loader

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/azubuikeokom/gcp-secret-manager-wrapper/internal/config"
	"github.com/azubuikeokom/gcp-secret-manager-wrapper/internal/model"
	"github.com/azubuikeokom/gcp-secret-manager-wrapper/internal/parse"
	"github.com/azubuikeokom/gcp-secret-manager-wrapper/internal/source"
)

type Loader struct {
	cfg *config.Config
	src source.SecretSource
}

func New(cfg *config.Config, src source.SecretSource) *Loader {
	return &Loader{cfg: cfg, src: src}
}

type job struct {
	project string
	secret  config.Secret
}

// Load resolves discovery, then fetches and parses every secret.
func (l *Loader) Load(ctx context.Context) []model.Secret {
	var jobs []job
	var out []model.Secret

	for _, src := range l.cfg.Sources {
		for _, s := range src.Secrets {
			jobs = append(jobs, job{src.Project, s})
		}
		if d := src.Discover; d != nil {
			ctxT, cancel := context.WithTimeout(ctx, l.cfg.Server.FetchTimeout)
			refs, err := l.src.List(ctxT, src.Project, d.Labels)
			cancel()
			if err != nil {
				slog.Warn("secret discovery failed", "project", src.Project, "labels", d.Labels, "err", err)
				out = append(out, model.Secret{
					Project: src.Project, Name: discoverName(d.Labels),
					Group: d.Group, Error: describe(err),
				})
				continue
			}
			for _, r := range refs {
				if hasExplicit(src.Secrets, r.Name) {
					continue
				}
				jobs = append(jobs, job{src.Project, config.Secret{
					Name: r.Name, Group: d.Group, Format: d.Format, Version: "latest",
				}})
			}
		}
	}

	results := make([]model.Secret, len(jobs))
	sem := make(chan struct{}, l.cfg.Server.Concurrency)
	var wg sync.WaitGroup
	for i, j := range jobs {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int, j job) {
			defer wg.Done()
			defer func() { <-sem }()
			results[i] = l.loadOne(ctx, j)
		}(i, j)
	}
	wg.Wait()
	return append(out, results...)
}

func (l *Loader) loadOne(ctx context.Context, j job) model.Secret {
	ms := model.Secret{
		Project: j.project, Name: j.secret.Name, Group: j.secret.Group,
		Format: string(j.secret.Format), Version: j.secret.Version,
	}
	p, err := withRetry(ctx, 3, func(ctx context.Context) (source.Payload, error) {
		ctxT, cancel := context.WithTimeout(ctx, l.cfg.Server.FetchTimeout)
		defer cancel()
		return l.src.Access(ctxT, j.project, j.secret.Name, j.secret.Version)
	})
	if err != nil {
		slog.Warn("secret fetch failed", "project", j.project, "secret", j.secret.Name, "err", err)
		ms.Error = describe(err)
		return ms
	}
	ms.Version, ms.UpdatedAt, ms.Labels = p.Version, p.UpdatedAt, p.Labels

	entries, err := parse.Parse(j.secret.Format, p.Data, parse.Options{
		Include: j.secret.Include, Exclude: j.secret.Exclude, Rename: j.secret.Rename,
	})
	if err != nil {
		ms.Error = "parse failed: " + err.Error()
		return ms
	}
	ms.Entries = entries
	return ms
}

// withRetry retries transient errors with exponential backoff; not-found and
// permission errors are permanent and return at once.
func withRetry(ctx context.Context, attempts int, fn func(context.Context) (source.Payload, error)) (source.Payload, error) {
	var p source.Payload
	var err error
	delay := 200 * time.Millisecond
	for i := 0; i < attempts; i++ {
		p, err = fn(ctx)
		if err == nil || source.Permanent(err) {
			return p, err
		}
		if i == attempts-1 {
			break
		}
		select {
		case <-ctx.Done():
			return p, ctx.Err()
		case <-time.After(delay):
		}
		delay *= 2
	}
	return p, err
}

// describe turns an error into a short reason for the page.
func describe(err error) string {
	switch {
	case errors.Is(err, source.ErrUnauthenticated):
		return model.ErrNotAuthenticated
	case errors.Is(err, source.ErrPermissionDenied):
		return model.ErrPermissionDenied
	case errors.Is(err, source.ErrNotFound):
		return model.ErrNotFound
	case errors.Is(err, source.ErrInvalid):
		return model.ErrInvalid
	case errors.Is(err, source.ErrRateLimited):
		return model.ErrRateLimited
	case errors.Is(err, source.ErrUnavailable):
		return model.ErrUnavailable
	case errors.Is(err, context.DeadlineExceeded):
		return model.ErrTimedOut
	}
	return model.ErrFetchFailed
}

// discoverName labels a failed discovery on the page.
func discoverName(labels map[string]string) string {
	if len(labels) == 0 {
		return "discover (all secrets)"
	}
	return fmt.Sprintf("discover %v", labels)
}

func hasExplicit(ss []config.Secret, name string) bool {
	for _, s := range ss {
		if s.Name == name {
			return true
		}
	}
	return false
}
