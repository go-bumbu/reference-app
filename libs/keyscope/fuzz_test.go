package keyscope

import (
	"errors"
	"maps"
	"strings"
	"testing"
)

// FuzzParse feeds Parse scope lists it was not written for. A fuzz target cannot
// take a []string, so the input is the scopes joined with "\n", and "" is no
// scopes at all. Parse must not panic, must fail with a *ParseError, and a grant
// it returns must parse back from its Scopes to the same grant.
//
// `make test` runs the seeds below and testdata/fuzz/FuzzParse; `make fuzz`
// explores further.
func FuzzParse(f *testing.F) {
	for _, seed := range []string{
		"notes:read",
		"notes:write\njobs:read\nsearch:write",
		"",
		"notes",
		"notes:none",
		"notes:read\nnotes:write",
		"tags:read",
		":read",
	} {
		f.Add(seed)
	}
	g := registry(f, Area("notes"), Area("jobs"), AreaAt("search", Read))
	f.Fuzz(func(t *testing.T, joined string) {
		var scopes []string
		if joined != "" {
			scopes = strings.Split(joined, "\n")
		}
		grant, err := g.Parse(scopes)
		if err != nil {
			if _, ok := errors.AsType[*ParseError](err); !ok {
				t.Fatalf("Parse(%q): got %T %v, want a *ParseError", scopes, err, err)
			}
			return
		}
		back, err := g.Parse(grant.Scopes())
		if err != nil {
			t.Fatalf("Parse(%q) of the Scopes of Parse(%q): %v", grant.Scopes(), scopes, err)
		}
		if !maps.Equal(back.levels, grant.levels) {
			t.Fatalf("Parse(%q) = %v, but parsing its Scopes gives %v", scopes, grant.levels, back.levels)
		}
	})
}
