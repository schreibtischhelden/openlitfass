package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"openlitfass/backend/internal/instance"
	"openlitfass/backend/internal/model"
	"openlitfass/backend/internal/settings"
	"openlitfass/backend/internal/site"
)

// scriptInstance writes an instance with a base URL, two events tomorrow
// and site/custom-script.js, and returns it with the real web directory.
func scriptInstance(t *testing.T) (instance.Instance, string) {
	t.Helper()
	webDir, err := filepath.Abs(filepath.Join("..", "..", "..", "web"))
	if err != nil {
		t.Fatal(err)
	}
	instDir := filepath.Join(t.TempDir(), "inst")
	loc, err := model.LoadLocation(model.DefaultTimezone)
	if err != nil {
		t.Fatal(err)
	}
	day := time.Now().In(loc).AddDate(0, 0, 1).Format("2006-01-02")
	files := map[string]string{
		"instance.json": `{"name":"Testkiez","baseUrl":"https://musterstadt.test"}`,
		filepath.Join("data", "events.json"): `{"events":[
	  {"id":"film-1","title":"Film <am> Hof","category":"Kino","date":"` + day + `","startTime":"20:00","location":{"name":"KINO Hof"},"price":{"free":true,"amount":null},"cancelled":true},
	  {"id":"markt-1","title":"Markt","category":"Markt","date":"` + day + `","location":{"name":"Platz"},"price":{"free":false,"amount":null}}]}`,
		filepath.Join("data", "categories.json"): `{"categories":[
	  {"name":"Kultur","icon":["M1 1"]},{"name":"Kino","icon":["M2 2"],"group":"Kultur"}]}`,
		filepath.Join("site", site.CustomScriptFile): `// statistics`,
	}
	for rel, content := range files {
		p := filepath.Join(instDir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	inst, err := instance.Load(instDir)
	if err != nil {
		t.Fatal(err)
	}
	return inst, webDir
}

func TestServeSendsSecurityHeaders(t *testing.T) {
	// Arrange
	inst, webDir := scriptInstance(t)
	s := &Server{Instance: inst, WebDir: webDir, PublicDir: inst.Path("public")}
	if err := s.Rebuild(t.Context()); err != nil {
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
				"Content-Security-Policy": site.ContentPolicyWithCustomScript() + "; frame-ancestors 'self'",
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
	inst, webDir := scriptInstance(t)
	if err := os.Remove(filepath.Join(inst.Dir, "site", site.CustomScriptFile)); err != nil {
		t.Fatal(err)
	}
	s := &Server{Instance: inst, WebDir: webDir, PublicDir: inst.Path("public")}
	if err := s.Rebuild(t.Context()); err != nil {
		t.Fatal(err)
	}

	// Act
	r := get(t, s.Handler(), "/")

	// Assert
	if got, want := r.Header.Get("Content-Security-Policy"), site.ContentPolicy()+"; frame-ancestors 'self'"; got != want {
		t.Errorf("Content-Security-Policy = %q, want %q", got, want)
	}
}

// The legal pages of existing instances have style attributes.
func TestServeAllowsInlineStylesOnlyOnInstancePages(t *testing.T) {
	// Arrange
	inst, webDir := scriptInstance(t)
	if err := os.Remove(filepath.Join(inst.Dir, "site", site.CustomScriptFile)); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"impressum.html", "hilfe/index.html", "index.txt"} {
		p := filepath.Join(inst.Dir, "site", filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(`<p style="color:red">x</p>`), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s := &Server{Instance: inst, WebDir: webDir, PublicDir: inst.Path("public"), Options: settings.SiteOptions{StaticPages: true}}
	if err := s.Rebuild(t.Context()); err != nil {
		t.Fatal(err)
	}
	h := s.Handler()

	for path, inline := range map[string]bool{
		"/": false, "/events/": false, "/js/main.js": false, "/index.txt": false,
		"/impressum.html": true, "/hilfe/": true,
	} {
		t.Run(path, func(t *testing.T) {
			// Act
			r := get(t, h, path)

			// Assert
			if r.StatusCode != 200 {
				t.Fatalf("status %d", r.StatusCode)
			}
			csp := r.Header.Get("Content-Security-Policy")
			if strings.Contains(csp, "style-src 'self' 'unsafe-inline'") != inline {
				t.Errorf("Content-Security-Policy = %q, want inline styles %v", csp, inline)
			}
			if !strings.Contains(csp, "script-src 'self';") {
				t.Errorf("Content-Security-Policy = %q, want scripts from the site only", csp)
			}
		})
	}
}

func TestEmbedPageMayBeFramed(t *testing.T) {
	// Arrange
	inst, webDir := scriptInstance(t)
	s := &Server{Instance: inst, WebDir: webDir, PublicDir: inst.Path("public"), Options: settings.SiteOptions{Embed: true}}
	if err := s.Rebuild(t.Context()); err != nil {
		t.Fatal(err)
	}
	h := s.Handler()

	// Act
	embed := get(t, h, "/"+site.EmbedFile)
	index := get(t, h, "/")

	// Assert
	if csp := embed.Header.Get("Content-Security-Policy"); embed.StatusCode != 200 || !strings.HasSuffix(csp, "; frame-ancestors *") {
		t.Errorf("embed.html: %d, Content-Security-Policy %q", embed.StatusCode, csp)
	}
	if xfo := embed.Header.Get("X-Frame-Options"); xfo != "" {
		t.Errorf("embed.html X-Frame-Options = %q, want none", xfo)
	}
	if csp := index.Header.Get("Content-Security-Policy"); !strings.HasSuffix(csp, "; frame-ancestors 'self'") {
		t.Errorf("index Content-Security-Policy = %q, want frame-ancestors 'self'", csp)
	}
	if xfo := index.Header.Get("X-Frame-Options"); xfo != "SAMEORIGIN" {
		t.Errorf("index X-Frame-Options = %q, want SAMEORIGIN", xfo)
	}
	if pp := embed.Header.Get("Permissions-Policy"); !strings.Contains(pp, "geolocation=()") {
		t.Errorf("embed.html Permissions-Policy = %q, want geolocation blocked", pp)
	}
	if pp := index.Header.Get("Permissions-Policy"); !strings.Contains(pp, "geolocation=(self)") {
		t.Errorf("index Permissions-Policy = %q, want geolocation=(self)", pp)
	}
}
