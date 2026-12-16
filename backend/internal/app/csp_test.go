package app

import (
	"html"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestContentPolicy(t *testing.T) {
	tests := []struct {
		name         string
		customScript bool
		script       string
		connect      string
	}{
		{"site only", false, "script-src 'self';", "connect-src 'self';"},
		{"with custom script", true, "script-src 'self' https:;", "connect-src 'self' https:;"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Act
			got := ContentPolicy(tt.customScript) + ";"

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

func TestBuiltPagesCarryPolicyAndNoInlineScripts(t *testing.T) {
	// Arrange
	inst, webDir, out := embedInstance(t)

	// Act
	err := BuildSite(inst, webDir, out, SiteOptions{StaticPages: true, Embed: true})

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
		want := ContentPolicy(true)
		if rel == EmbedFile {
			want = ContentPolicy(false)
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

func TestServeSendsSecurityHeaders(t *testing.T) {
	// Arrange
	inst, webDir, _ := embedInstance(t)
	s := &Server{Instance: inst, WebDir: webDir, PublicDir: inst.Path("public")}
	if err := s.Rebuild(); err != nil {
		t.Fatal(err)
	}
	h := s.Handler()

	for _, path := range []string{"/", "/kalender/alle.ics", "/favicon.svg"} {
		t.Run(path, func(t *testing.T) {
			// Act
			r := get(t, h, path)

			// Assert
			if r.StatusCode != 200 {
				t.Fatalf("status %d", r.StatusCode)
			}
			want := map[string]string{
				"Content-Security-Policy": ContentPolicy(true) + "; frame-ancestors 'self'",
				"X-Frame-Options":         "SAMEORIGIN",
				"X-Content-Type-Options":  "nosniff",
				"Referrer-Policy":         "strict-origin-when-cross-origin",
			}
			for k, v := range want {
				if got := r.Header.Get(k); got != v {
					t.Errorf("%s = %q, want %q", k, got, v)
				}
			}
			if got := r.Header.Get("Permissions-Policy"); got != "camera=(), microphone=(), geolocation=(self), payment=(), usb=()" {
				t.Errorf("Permissions-Policy = %q, want geolocation for the site only", got)
			}
			if path == "/kalender/alle.ics" && r.Header.Get("Content-Type") != "text/calendar; charset=utf-8" {
				t.Errorf("Content-Type = %q", r.Header.Get("Content-Type"))
			}
		})
	}
}

func TestServePolicyFollowsCustomScript(t *testing.T) {
	// Arrange
	inst, webDir, _ := embedInstance(t)
	if err := os.Remove(filepath.Join(inst.Dir, "site", CustomScriptFile)); err != nil {
		t.Fatal(err)
	}
	s := &Server{Instance: inst, WebDir: webDir, PublicDir: inst.Path("public")}
	if err := s.Rebuild(); err != nil {
		t.Fatal(err)
	}

	// Act
	r := get(t, s.Handler(), "/")

	// Assert
	if got, want := r.Header.Get("Content-Security-Policy"), ContentPolicy(false)+"; frame-ancestors 'self'"; got != want {
		t.Errorf("Content-Security-Policy = %q, want %q", got, want)
	}
}
