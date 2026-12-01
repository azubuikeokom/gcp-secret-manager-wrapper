// Package parse turns a raw secret payload into ordered key/value entries
// according to the format declared in config.
package parse

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/azubuikeokom/gcp-secret-manager-wrapper/internal/config"
	"github.com/azubuikeokom/gcp-secret-manager-wrapper/internal/model"
)

// Options are the per-secret key filters and renames from config.
type Options struct {
	Include []string
	Exclude []string
	Rename  map[string]string
}

// Parse decodes payload by format, flattens nested objects to dot paths
// (db.primary.password), then applies include/exclude/rename.
func Parse(format config.Format, payload []byte, opts Options) ([]model.Entry, error) {
	var entries []model.Entry
	var err error
	switch format {
	case config.FormatJSON:
		entries, err = parseJSON(payload)
	case config.FormatYAML:
		entries, err = parseYAML(payload)
	case config.FormatEnv:
		entries, err = parseEnv(payload)
	case config.FormatRaw:
		entries = []model.Entry{{Key: "value", Value: string(payload)}}
	default:
		return nil, fmt.Errorf("unsupported format %q", format)
	}
	if err != nil {
		return nil, err
	}
	return applyOptions(entries, opts), nil
}

func parseJSON(b []byte) ([]model.Entry, error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		// Report the position only: decoder messages can quote payload bytes.
		var se *json.SyntaxError
		if errors.As(err, &se) {
			return nil, fmt.Errorf("invalid json at byte %d", se.Offset)
		}
		return nil, errors.New("invalid json")
	}
	return flattenRoot(v)
}

func parseYAML(b []byte) ([]model.Entry, error) {
	var v any
	if err := yaml.Unmarshal(b, &v); err != nil {
		return nil, fmt.Errorf("invalid yaml: %w", err)
	}
	return flattenRoot(v)
}

func flattenRoot(v any) ([]model.Entry, error) {
	switch v.(type) {
	case map[string]any:
	default:
		return nil, fmt.Errorf("expected an object at the top level, got %T", v)
	}
	var out []model.Entry
	flatten("", v, &out)
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out, nil
}

func flatten(prefix string, v any, out *[]model.Entry) {
	join := func(k string) string {
		if prefix == "" {
			return k
		}
		return prefix + "." + k
	}
	switch t := v.(type) {
	case map[string]any:
		for k, child := range t {
			flatten(join(k), child, out)
		}
	case []any:
		for i, child := range t {
			flatten(join(strconv.Itoa(i)), child, out)
		}
	case nil:
		*out = append(*out, model.Entry{Key: prefix, Value: ""})
	case string:
		*out = append(*out, model.Entry{Key: prefix, Value: t})
	default:
		*out = append(*out, model.Entry{Key: prefix, Value: fmt.Sprint(t)})
	}
}

// parseEnv reads KEY=VALUE lines. Blank lines and # comments are skipped,
// an optional "export " prefix is allowed, and matching quotes are stripped.
func parseEnv(b []byte) ([]model.Entry, error) {
	var out []model.Entry
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	line := 0
	for sc.Scan() {
		line++
		s := strings.TrimSpace(sc.Text())
		if s == "" || strings.HasPrefix(s, "#") {
			continue
		}
		s = strings.TrimPrefix(s, "export ")
		k, v, ok := strings.Cut(s, "=")
		if !ok {
			return nil, fmt.Errorf("invalid env line %d: missing '='", line)
		}
		k = strings.TrimSpace(k)
		if k == "" {
			return nil, fmt.Errorf("invalid env line %d: empty key", line)
		}
		v = strings.TrimSpace(v)
		if len(v) >= 2 && (v[0] == '"' || v[0] == '\'') && v[len(v)-1] == v[0] {
			v = v[1 : len(v)-1]
		}
		out = append(out, model.Entry{Key: k, Value: v})
	}
	return out, sc.Err()
}

func applyOptions(in []model.Entry, o Options) []model.Entry {
	inc := toSet(o.Include)
	exc := toSet(o.Exclude)
	out := make([]model.Entry, 0, len(in))
	for _, e := range in {
		if len(inc) > 0 && !inc[e.Key] {
			continue
		}
		if exc[e.Key] {
			continue
		}
		if r, ok := o.Rename[e.Key]; ok && r != "" {
			e.Key = r
		}
		out = append(out, e)
	}
	return out
}

func toSet(ss []string) map[string]bool {
	m := make(map[string]bool, len(ss))
	for _, s := range ss {
		m[s] = true
	}
	return m
}
