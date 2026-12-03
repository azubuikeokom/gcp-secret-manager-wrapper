package source

import (
	"context"
	"errors"
	"fmt"
	"path"
	"sort"
	"strings"

	secretmanager "cloud.google.com/go/secretmanager/apiv1"
	"cloud.google.com/go/secretmanager/apiv1/secretmanagerpb"
	"google.golang.org/api/iterator"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// GCP reads from Google Cloud Secret Manager using Application Default
// Credentials (a service account on Cloud Run/GKE, or `gcloud auth
// application-default login` locally).
type GCP struct {
	client *secretmanager.Client
}

func NewGCP(ctx context.Context) (*GCP, error) {
	c, err := secretmanager.NewClient(ctx)
	if err != nil {
		if IsAuthError(err) {
			return nil, errors.New("no usable Google Cloud credentials: run `gcloud auth application-default login`, or set GOOGLE_APPLICATION_CREDENTIALS")
		}
		return nil, fmt.Errorf("secret manager client: %w", err)
	}
	return &GCP{client: c}, nil
}

func (g *GCP) Close() error { return g.client.Close() }

func (g *GCP) Access(ctx context.Context, project, name, version string) (Payload, error) {
	secretName := fmt.Sprintf("projects/%s/secrets/%s", project, name)
	versionName := fmt.Sprintf("%s/versions/%s", secretName, version)

	resp, err := g.client.AccessSecretVersion(ctx, &secretmanagerpb.AccessSecretVersionRequest{Name: versionName})
	if err != nil {
		return Payload{}, mapErr(err)
	}
	p := Payload{Data: resp.GetPayload().GetData(), Version: path.Base(resp.GetName())}

	// Metadata is best-effort: a missing permission here must not hide the value.
	if v, err := g.client.GetSecretVersion(ctx, &secretmanagerpb.GetSecretVersionRequest{Name: resp.GetName()}); err == nil {
		p.UpdatedAt = v.GetCreateTime().AsTime()
	}
	if s, err := g.client.GetSecret(ctx, &secretmanagerpb.GetSecretRequest{Name: secretName}); err == nil {
		p.Labels = s.GetLabels()
	}
	return p, nil
}

func (g *GCP) List(ctx context.Context, project string, labels map[string]string) ([]Ref, error) {
	keys := make([]string, 0, len(labels))
	for k := range labels {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	filters := make([]string, 0, len(keys))
	for _, k := range keys {
		filters = append(filters, fmt.Sprintf("labels.%s=%s", k, labels[k]))
	}
	it := g.client.ListSecrets(ctx, &secretmanagerpb.ListSecretsRequest{
		Parent: "projects/" + project,
		Filter: strings.Join(filters, " AND "),
	})
	var out []Ref
	for {
		s, err := it.Next()
		if err == iterator.Done {
			break
		}
		if err != nil {
			return nil, mapErr(err)
		}
		out = append(out, Ref{Name: path.Base(s.GetName()), Labels: s.GetLabels()})
	}
	return out, nil
}

// mapErr wraps SDK errors in this package's sentinels. The original error is
// kept in the chain for the server log; the page only shows the sentinel.
func mapErr(err error) error {
	if err == nil {
		return nil
	}
	if IsAuthError(err) {
		return fmt.Errorf("%w: %w", ErrUnauthenticated, err)
	}
	switch status.Code(err) {
	case codes.NotFound:
		return fmt.Errorf("%w: %w", ErrNotFound, err)
	case codes.PermissionDenied:
		return fmt.Errorf("%w: %w", ErrPermissionDenied, err)
	case codes.InvalidArgument, codes.FailedPrecondition:
		return fmt.Errorf("%w: %w", ErrInvalid, err)
	case codes.ResourceExhausted:
		return fmt.Errorf("%w: %w", ErrRateLimited, err)
	case codes.Unavailable:
		return fmt.Errorf("%w: %w", ErrUnavailable, err)
	case codes.DeadlineExceeded:
		return fmt.Errorf("%w: %w", context.DeadlineExceeded, err)
	}
	return err
}

// authMarkers are substrings of credential failures that the auth libraries
// do not always surface as codes.Unauthenticated (expired gcloud login,
// reauth required, missing ADC, token endpoint errors).
var authMarkers = []string{
	"invalid_grant",
	"invalid_rapt",
	"reauth related error",
	"could not find default credentials",
	"cannot fetch token",
	"per-rpc creds failed",
	"oauth2:",
	"credentials: ",
}

// IsAuthError reports whether err means the process has no valid Google
// Cloud credentials, as opposed to a credential that lacks a permission.
func IsAuthError(err error) bool {
	if err == nil {
		return false
	}
	switch status.Code(err) {
	case codes.Unauthenticated:
		return true
	case codes.NotFound, codes.PermissionDenied, codes.InvalidArgument,
		codes.FailedPrecondition, codes.ResourceExhausted:
		// The server answered, so the credentials worked.
		return false
	}
	msg := strings.ToLower(err.Error())
	for _, m := range authMarkers {
		if strings.Contains(msg, m) {
			return true
		}
	}
	return false
}
