package site

import (
	"html"
	"html/template"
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
		style   string
	}{
		{"site only", ContentPolicy, "script-src 'self';", "connect-src 'self';", "style-src 'self';"},
		{"with custom script", ContentPolicyWithCustomScript, "script-src 'self' https:;", "connect-src 'self' https:;", "style-src 'self' 'unsafe-inline';"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Act
			got := tt.policy() + ";"

			// Assert
			for _, want := range []string{tt.script, tt.connect, tt.style, "default-src 'self';", "object-src 'none';", "base-uri 'self';", "img-src 'self' data: https:;"} {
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

func TestPagePolicyAllowsInlineStylesOnlyForTheLogo(t *testing.T) {
	tests := []struct {
		name   string
		logo   template.HTML
		inline bool
	}{
		{"attributes only", `<svg class="logo-mark" stroke-width="2"><path fill="none"/></svg>`, false},
		{"style attribute", `<svg><path STYLE = "fill:red"/></svg>`, true},
		{"style element", `<svg><style>path{fill:red}</style></svg>`, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := (&page{Logo: tt.logo}).CSP()
			if strings.Contains(got, "style-src 'self' 'unsafe-inline'") != tt.inline {
				t.Errorf("policy %q, want inline styles %v", got, tt.inline)
			}
		})
	}
}

// Styles in the web files would be blocked by ContentPolicy.
func TestWebFilesHaveNoInlineStyles(t *testing.T) {
	webDir := filepath.Join("..", "..", "..", "web")
	checked := 0
	err := filepath.WalkDir(webDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || (filepath.Ext(p) != ".html" && filepath.Ext(p) != ".svg") {
			return err
		}
		b, err := os.ReadFile(p)
		checked++
		if m := inlineStyle.Find(b); m != nil {
			t.Errorf("%s: inline style %q", p, m)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if checked < 5 {
		t.Errorf("checked %d files, want index.html, the templates and the logo", checked)
	}
}

// metaCSP matches the policy meta tag; executable inline scripts are
// <script> tags without src, except data (JSON-LD, the texts).
var (
	metaCSP      = regexp.MustCompile(`<meta http-equiv="Content-Security-Policy" content="([^"]*)">`)
	inlineScript = regexp.MustCompile(`<script\b([^>]*)>`)
)

//nolint:gocognit // accepted: over the size or complexity limit, split when next changed
func TestBuiltPagesCarryPolicyAndNoInlineScripts(t *testing.T) {
	// Arrange
	inst, webDir, out := embedInstance(t)

	// Act
	err := Build(t.Context(), inst, webDir, out, settings.SiteOptions{StaticPages: true, Embed: true}, fixedNow, nil)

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
		if strings.Contains(page, `http-equiv="refresh"`) && !strings.Contains(page, "<main") {
			return nil // it only leads on
		}
		pages++
		m := metaCSP.FindStringSubmatch(page)
		if m == nil {
			t.Errorf("%s: no Content-Security-Policy meta tag", rel)
			return nil
		}
		want := ContentPolicyWithCustomScript()
		if name := filepath.Base(rel); name == EmbedFile || name == embedLaterFile {
			want = ContentPolicy()
		}
		if got := html.UnescapeString(m[1]); got != want {
			t.Errorf("%s: policy %q, want %q", rel, got, want)
		}
		if i := strings.Index(page, m[0]); i > strings.Index(page, "<script") || i > strings.Index(page, "<link rel=\"stylesheet\"") {
			t.Errorf("%s: policy meta tag must come before scripts and stylesheets", rel)
		}
		for _, s := range inlineScript.FindAllStringSubmatch(page, -1) {
			if !strings.Contains(s[1], " src=") && !strings.HasPrefix(s[1], ` type="application/ld+json"`) && !strings.HasPrefix(s[1], ` type="application/json"`) {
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
