// Package source reads secrets from a backing store. GCP Secret Manager is
// the v1 implementation; the interface leaves room for AWS or Vault later.
package source

import (
	"context"
	"errors"
	"time"
)

// Payload is the raw data and metadata for one secret version.
type Payload struct {
	Data      []byte
	Version   string // resolved version number, e.g. "7"
	UpdatedAt time.Time
	Labels    map[string]string
}

// Ref names a secret discovered by label.
type Ref struct {
	Name   string
	Labels map[string]string
}

// SecretSource is implemented by each backing store.
type SecretSource interface {
	Access(ctx context.Context, project, name, version string) (Payload, error)
	List(ctx context.Context, project string, labels map[string]string) ([]Ref, error)
	Close() error
}

// Sentinel errors so the page can show a clear reason per secret.
var (
	ErrNotFound         = errors.New("secret not found")
	ErrPermissionDenied = errors.New("permission denied")
)
