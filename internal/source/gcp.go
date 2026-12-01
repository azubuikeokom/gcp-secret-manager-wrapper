package source

import (
	"context"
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

func mapErr(err error) error {
	switch status.Code(err) {
	case codes.NotFound:
		return fmt.Errorf("%w: %v", ErrNotFound, err)
	case codes.PermissionDenied:
		return fmt.Errorf("%w: %v", ErrPermissionDenied, err)
	}
	return err
}
