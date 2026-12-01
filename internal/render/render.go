// Package render turns PageData into HTML with html/template (auto-escaping on).
// Secret values are never written into the page; the browser asks for one
// value at a time through the reveal endpoint, which is audited.
package render

import (
	"embed"
	"html/template"
	"io"
	"io/fs"
	"strings"
	"time"

	"github.com/azubuikeokom/gcp-secret-manager-wrapper/internal/model"
)

//go:embed templates/*.html
var templateFS embed.FS

//go:embed static
var staticFS embed.FS

// Static returns the embedded CSS and JS, served under /static/.
func Static() fs.FS {
	sub, _ := fs.Sub(staticFS, "static")
	return sub
}

type Renderer struct {
	page *template.Template
}

func New() (*Renderer, error) {
	t, err := template.New("page.html").Funcs(template.FuncMap{
		"when": func(t time.Time) string {
			if t.IsZero() {
				return "unknown"
			}
			return t.UTC().Format("2006-01-02 15:04 UTC")
		},
		"lower": strings.ToLower,
		"searchText": func(s model.Secret) string {
			var b strings.Builder
			b.WriteString(strings.ToLower(s.Project + " " + s.Group + " " + s.Name))
			for _, e := range s.Entries {
				b.WriteString(" " + strings.ToLower(e.Key))
			}
			return b.String()
		},
	}).ParseFS(templateFS, "templates/*.html")
	if err != nil {
		return nil, err
	}
	return &Renderer{page: t}, nil
}

func (r *Renderer) Page(w io.Writer, data model.PageData) error {
	return r.page.ExecuteTemplate(w, "page.html", data)
}
