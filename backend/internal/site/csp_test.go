package site

import (
	"html"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"openlitfass/backend/internal/settings"
)

func TestContentPolicies(t *testing.T) {
	tests := []struct {
		name    string
		policy  func() string
		script  string
		connect string
	}{
		{"site only", ContentPolicy, "script-src 'self';", "connect-src 'self';"},
		{"with custom script", ContentPolicyWithCustomScript, "script-src 'self' https:;", "connect-src 'self' https:;"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Act
			got := tt.policy() + ";"

			// Assert
			for _, want := range []string{tt.script, tt.connect, "default-src 'self';", "object-src 'none';", "base-uri 'self';", "img-src 'self' data: https:;"} {
				if !strings.Contains(got, want) {
					t.Errorf("policy %q lacks %q", got, want)
				}
			}
			for _, unwanted := range []string{"'unsafe-eval'", "frame-ancestors", "script-src 'self' 'unsafe-inline'"} {
				if strings.Contains(got, unwanted) {
					t.Errorf("policy %q contains %q", got, unwanted)
				}
			}
		})
	}
}

// metaCSP matches the policy meta tag; executable inline scripts are
// <script> tags without src, except JSON-LD.
var (
	metaCSP      = regexp.MustCompile(`<meta http-equiv="Content-Security-Policy" content="([^"]*)">`)
	inlineScript = regexp.MustCompile(`<script(?:\s+type="([^"]*)")?\s*>`)
)

//nolint:gocognit // existing code over the size and complexity limits, reduced on its next change (#238)
func TestBuiltPagesCarryPolicyAndNoInlineScripts(t *testing.T) {
	// Arrange
	inst, webDir, out := embedInstance(t)

	// Act
	err := Build(inst, webDir, out, settings.SiteOptions{StaticPages: true, Embed: true}, fixedNow, nil)

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	pages := 0
	err = filepath.WalkDir(out, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".html") {
			return err
		}
		rel, _ := filepath.Rel(out, p)
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		page := string(b)
		pages++
		m := metaCSP.FindStringSubmatch(page)
		if m == nil {
			t.Errorf("%s: no Content-Security-Policy meta tag", rel)
			return nil
		}
		want := ContentPolicyWithCustomScript()
		if rel == EmbedFile {
			want = ContentPolicy()
		}
		if got := html.UnescapeString(m[1]); got != want {
			t.Errorf("%s: policy %q, want %q", rel, got, want)
		}
		if i := strings.Index(page, m[0]); i > strings.Index(page, "<script") || i > strings.Index(page, "<link rel=\"stylesheet\"") {
			t.Errorf("%s: policy meta tag must come before scripts and stylesheets", rel)
		}
		for _, s := range inlineScript.FindAllStringSubmatch(page, -1) {
			if s[1] != "application/ld+json" {
				t.Errorf("%s: inline script %q", rel, s[0])
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if pages < 3 {
		t.Errorf("checked %d pages, want index, static pages and embed", pages)
	}
}
