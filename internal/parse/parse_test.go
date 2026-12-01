package parse

import (
	"reflect"
	"strings"
	"testing"

	"github.com/azubuikeokom/gcp-secret-manager-wrapper/internal/config"
	"github.com/azubuikeokom/gcp-secret-manager-wrapper/internal/model"
)

func TestParse(t *testing.T) {
	tests := []struct {
		name    string
		format  config.Format
		in      string
		opts    Options
		want    []model.Entry
		wantErr string
	}{
		{
			name:   "json flat sorted",
			format: config.FormatJSON,
			in:     `{"B":"2","A":"1","N":42,"T":true}`,
			want:   ents("A", "1", "B", "2", "N", "42", "T", "true"),
		},
		{
			name:   "json nested and arrays",
			format: config.FormatJSON,
			in:     `{"db":{"primary":{"password":"p"}},"list":["x","y"],"nil":null}`,
			want:   ents("db.primary.password", "p", "list.0", "x", "list.1", "y", "nil", ""),
		},
		{
			name:    "json error hides payload",
			format:  config.FormatJSON,
			in:      `{"k": supersecret}`,
			wantErr: "invalid json at byte",
		},
		{
			name:    "json top-level array rejected",
			format:  config.FormatJSON,
			in:      `["a"]`,
			wantErr: "expected an object",
		},
		{
			name:   "yaml nested",
			format: config.FormatYAML,
			in:     "db:\n  host: h\n  port: 5432\n",
			want:   ents("db.host", "h", "db.port", "5432"),
		},
		{
			name:   "env with comments, export, quotes",
			format: config.FormatEnv,
			in:     "# c\n\nexport A=1\nB=\"two words\"\nC='x=y'\nD=\n",
			want:   ents("A", "1", "B", "two words", "C", "x=y", "D", ""),
		},
		{
			name:    "env missing equals",
			format:  config.FormatEnv,
			in:      "A=1\nNOPE\n",
			wantErr: "line 2",
		},
		{
			name:   "raw",
			format: config.FormatRaw,
			in:     "-----BEGIN KEY-----\nabc\n",
			want:   ents("value", "-----BEGIN KEY-----\nabc\n"),
		},
		{
			name:   "include and rename",
			format: config.FormatEnv,
			in:     "A=1\nB=2\nC=3\n",
			opts:   Options{Include: []string{"A", "C"}, Rename: map[string]string{"C": "See"}},
			want:   ents("A", "1", "See", "3"),
		},
		{
			name:   "exclude",
			format: config.FormatEnv,
			in:     "A=1\nB=2\n",
			opts:   Options{Exclude: []string{"A"}},
			want:   ents("B", "2"),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Parse(tt.format, []byte(tt.in), tt.opts)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want containing %q", err, tt.wantErr)
				}
				if strings.Contains(err.Error(), "supersecret") {
					t.Fatalf("error leaks payload: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %v\nwant %v", got, tt.want)
			}
		})
	}
}

func ents(kv ...string) []model.Entry {
	out := make([]model.Entry, 0, len(kv)/2)
	for i := 0; i+1 < len(kv); i += 2 {
		out = append(out, model.Entry{Key: kv[i], Value: kv[i+1]})
	}
	return out
}
