// Package config loads and validates the YAML file that declares which
// secrets to read and how to parse them.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"time"

	"gopkg.in/yaml.v3"
)

// Format is how a secret payload is parsed.
type Format string

const (
	FormatJSON Format = "json"
	FormatYAML Format = "yaml"
	FormatEnv  Format = "env"
	FormatRaw  Format = "raw"
)

func (f Format) Valid() bool {
	switch f {
	case FormatJSON, FormatYAML, FormatEnv, FormatRaw:
		return true
	}
	return false
}

type Config struct {
	Server  Server   `yaml:"server"`
	Sources []Source `yaml:"sources"`
}

type Server struct {
	Port         int           `yaml:"port"`
	CacheTTL     time.Duration `yaml:"cache_ttl"`
	FetchTimeout time.Duration `yaml:"fetch_timeout"`
	Concurrency  int           `yaml:"concurrency"`
}

type Source struct {
	Project  string    `yaml:"project"`
	Secrets  []Secret  `yaml:"secrets"`
	Discover *Discover `yaml:"discover"`
}

type Secret struct {
	Name    string            `yaml:"name"`
	Group   string            `yaml:"group"`
	Format  Format            `yaml:"format"`
	Version string            `yaml:"version"`
	Include []string          `yaml:"include"`
	Exclude []string          `yaml:"exclude"`
	Rename  map[string]string `yaml:"rename"`
}

// Discover loads secrets by label instead of by name. Empty or omitted
// Labels means every secret in the project.
type Discover struct {
	Labels map[string]string `yaml:"labels"`
	Format Format            `yaml:"format"`
	Group  string            `yaml:"group"`
}

// Load reads, decodes (rejecting unknown fields), defaults and validates a config file.
func Load(path string) (*Config, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}
	return Parse(b)
}

func Parse(b []byte) (*Config, error) {
	var c Config
	dec := yaml.NewDecoder(bytes.NewReader(b))
	dec.KnownFields(true)
	if err := dec.Decode(&c); err != nil {
		return nil, fmt.Errorf("decode config: %w", err)
	}
	c.applyDefaults()
	if err := c.Validate(); err != nil {
		return nil, err
	}
	return &c, nil
}

func (c *Config) applyDefaults() {
	if c.Server.Port == 0 {
		c.Server.Port = 8080
	}
	if c.Server.CacheTTL == 0 {
		c.Server.CacheTTL = 5 * time.Minute
	}
	if c.Server.FetchTimeout == 0 {
		c.Server.FetchTimeout = 10 * time.Second
	}
	if c.Server.Concurrency == 0 {
		c.Server.Concurrency = 8
	}
	for i := range c.Sources {
		for j := range c.Sources[i].Secrets {
			s := &c.Sources[i].Secrets[j]
			if s.Version == "" {
				s.Version = "latest"
			}
			if s.Group == "" {
				s.Group = "Ungrouped"
			}
		}
		if d := c.Sources[i].Discover; d != nil && d.Group == "" {
			d.Group = "Discovered"
		}
	}
}

// Validate returns every problem found, joined, so a bad config is fixed in one pass.
func (c *Config) Validate() error {
	var errs []error
	if len(c.Sources) == 0 {
		errs = append(errs, errors.New("sources: at least one source is required"))
	}
	for i, src := range c.Sources {
		p := fmt.Sprintf("sources[%d]", i)
		if src.Project == "" {
			errs = append(errs, fmt.Errorf("%s.project: required", p))
		}
		if len(src.Secrets) == 0 && src.Discover == nil {
			errs = append(errs, fmt.Errorf("%s: needs secrets or discover", p))
		}
		seen := map[string]bool{}
		for j, s := range src.Secrets {
			sp := fmt.Sprintf("%s.secrets[%d]", p, j)
			if s.Name == "" {
				errs = append(errs, fmt.Errorf("%s.name: required", sp))
			}
			if seen[s.Name] {
				errs = append(errs, fmt.Errorf("%s.name: duplicate %q", sp, s.Name))
			}
			seen[s.Name] = true
			if !s.Format.Valid() {
				errs = append(errs, fmt.Errorf("%s.format: %q is not one of json, yaml, env, raw", sp, s.Format))
			}
			if len(s.Include) > 0 && len(s.Exclude) > 0 {
				errs = append(errs, fmt.Errorf("%s: use include or exclude, not both", sp))
			}
		}
		if d := src.Discover; d != nil {
			if !d.Format.Valid() {
				errs = append(errs, fmt.Errorf("%s.discover.format: %q is not one of json, yaml, env, raw", p, d.Format))
			}
		}
	}
	return errors.Join(errs...)
}
