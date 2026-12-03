// Package model holds the typed structs the template renders. Nothing below
// the render layer handles raw secret bytes once these are built.
package model

import (
	"sort"
	"time"
)

// Short, user-facing error reasons shown on the page. Full errors go to the
// server log only.
const (
	ErrNotAuthenticated = "not authenticated"
	ErrPermissionDenied = "permission denied"
	ErrNotFound         = "not found"
	ErrInvalid          = "invalid secret name or version"
	ErrRateLimited      = "rate limited, try Refresh shortly"
	ErrUnavailable      = "Secret Manager unavailable, try Refresh"
	ErrTimedOut         = "timed out"
	ErrFetchFailed      = "fetch failed, see server log"
)

// Entry is one key/value pair inside a secret.
type Entry struct {
	Key   string
	Value string
}

// Secret is one Secret Manager secret after fetching and parsing.
type Secret struct {
	Project   string
	Name      string
	Group     string
	Format    string
	Version   string
	UpdatedAt time.Time
	Labels    map[string]string
	Entries   []Entry
	// Error is set when the secret could not be fetched or parsed. The page
	// still renders; this secret shows the error instead of entries.
	Error string
}

// Group is a heading on the page with its secrets.
type Group struct {
	Project string
	Name    string
	Secrets []Secret
}

// PageData is everything the template needs.
type PageData struct {
	Groups      []Group
	FetchedAt   time.Time
	User        string
	SecretCount int
	EntryCount  int
	ErrorCount  int
	// AuthError is true when any secret failed because the server has no
	// valid Google Cloud credentials; the page shows one banner for it.
	AuthError bool
}

// BuildPage groups secrets by project then group, sorted for a stable page.
func BuildPage(secrets []Secret, fetchedAt time.Time, user string) PageData {
	type key struct{ project, group string }
	idx := map[key]int{}
	var groups []Group
	pd := PageData{FetchedAt: fetchedAt, User: user}
	for _, s := range secrets {
		k := key{s.Project, s.Group}
		i, ok := idx[k]
		if !ok {
			i = len(groups)
			idx[k] = i
			groups = append(groups, Group{Project: s.Project, Name: s.Group})
		}
		groups[i].Secrets = append(groups[i].Secrets, s)
		pd.SecretCount++
		pd.EntryCount += len(s.Entries)
		if s.Error != "" {
			pd.ErrorCount++
		}
		if s.Error == ErrNotAuthenticated {
			pd.AuthError = true
		}
	}
	sort.Slice(groups, func(a, b int) bool {
		if groups[a].Project != groups[b].Project {
			return groups[a].Project < groups[b].Project
		}
		return groups[a].Name < groups[b].Name
	})
	for i := range groups {
		ss := groups[i].Secrets
		sort.Slice(ss, func(a, b int) bool { return ss[a].Name < ss[b].Name })
	}
	pd.Groups = groups
	return pd
}
