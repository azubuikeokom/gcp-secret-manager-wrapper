package config

import (
	"strings"
	"testing"
	"time"
)

func TestParseDefaults(t *testing.T) {
	c, err := Parse([]byte(`
sources:
  - project: p1
    secrets:
      - name: s1
        format: json
`))
	if err != nil {
		t.Fatal(err)
	}
	if c.Server.Port != 8080 || c.Server.CacheTTL != 5*time.Minute || c.Server.Concurrency != 8 {
		t.Fatalf("defaults not applied: %+v", c.Server)
	}
	s := c.Sources[0].Secrets[0]
	if s.Version != "latest" || s.Group != "Ungrouped" {
		t.Fatalf("secret defaults not applied: %+v", s)
	}
}

func TestParseRejects(t *testing.T) {
	tests := map[string]struct{ in, want string }{
		"unknown field": {"sources:\n  - project: p\n    bogus: 1\n", "bogus"},
		"no sources":    {"server:\n  port: 1\n", "at least one source"},
		"bad format": {`
sources:
  - project: p
    secrets:
      - name: s
        format: xml
`, "not one of"},
		"duplicate": {`
sources:
  - project: p
    secrets:
      - {name: s, format: json}
      - {name: s, format: env}
`, "duplicate"},
		"include and exclude": {`
sources:
  - project: p
    secrets:
      - {name: s, format: json, include: [a], exclude: [b]}
`, "not both"},
		"discover without labels": {`
sources:
  - project: p
    discover: {format: json}
`, "labels: required"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := Parse([]byte(tt.in))
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("err = %v, want containing %q", err, tt.want)
			}
		})
	}
}
