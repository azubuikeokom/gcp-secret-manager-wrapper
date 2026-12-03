package source

import (
	"context"
	"errors"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestMapErr(t *testing.T) {
	tests := []struct {
		name string
		in   error
		want error
	}{
		{"unauthenticated code", status.Error(codes.Unauthenticated, "request had invalid authentication credentials"), ErrUnauthenticated},
		{"expired gcloud login", status.Error(codes.Unavailable, `transport: per-RPC creds failed due to error: oauth2: "invalid_grant" "reauth related error (invalid_rapt)"`), ErrUnauthenticated},
		{"no ADC, plain error", errors.New("credentials: could not find default credentials. See https://cloud.google.com/docs/authentication/external/set-up-adc"), ErrUnauthenticated},
		{"not found", status.Error(codes.NotFound, "Secret [projects/1/secrets/x] not found"), ErrNotFound},
		{"permission denied", status.Error(codes.PermissionDenied, "Permission 'secretmanager.versions.access' denied"), ErrPermissionDenied},
		{"invalid", status.Error(codes.InvalidArgument, "bad name"), ErrInvalid},
		{"disabled version", status.Error(codes.FailedPrecondition, "version is disabled"), ErrInvalid},
		{"rate limited", status.Error(codes.ResourceExhausted, "quota"), ErrRateLimited},
		{"unavailable", status.Error(codes.Unavailable, "connection refused"), ErrUnavailable},
		{"deadline", status.Error(codes.DeadlineExceeded, "slow"), context.DeadlineExceeded},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := mapErr(tt.in)
			if !errors.Is(got, tt.want) {
				t.Fatalf("mapErr(%v) = %v, want errors.Is %v", tt.in, got, tt.want)
			}
		})
	}
}

func TestPermanent(t *testing.T) {
	if !Permanent(mapErr(status.Error(codes.Unauthenticated, "x"))) {
		t.Error("unauthenticated should not be retried")
	}
	if Permanent(mapErr(status.Error(codes.Unavailable, "x"))) {
		t.Error("unavailable should be retried")
	}
}
