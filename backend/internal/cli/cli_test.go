package cli

import (
	"bytes"
	"flag"
	"strings"
	"testing"

	"openlitfass/backend/internal/settings"
)

func parse(t *testing.T, args ...string) (done bool, code int, stdout, stderr string, fs *flag.FlagSet) {
	t.Helper()
	fs = flag.NewFlagSet("demo", flag.ContinueOnError)
	fs.Bool("static-pages", false, "static event pages")
	var out, errOut bytes.Buffer
	done, code = Parse(fs, "Demo does things.", "demo [-static-pages] [DIR]", args, &out, &errOut)
	return done, code, out.String(), errOut.String(), fs
}

func TestParseVersion(t *testing.T) {
	done, code, stdout, stderr, _ := parse(t, "-version")
	if !done || code != 0 {
		t.Fatalf("done=%v code=%d, want true/0", done, code)
	}
	if want := settings.VersionString() + "\n"; stdout != want {
		t.Errorf("stdout = %q, want %q", stdout, want)
	}
	if stderr != "" {
		t.Errorf("stderr = %q, want empty", stderr)
	}
}

func TestParseHelp(t *testing.T) {
	for _, flagName := range []string{"-h", "-help", "--help"} {
		done, code, stdout, stderr, _ := parse(t, flagName)
		if !done || code != 0 {
			t.Fatalf("%s: done=%v code=%d, want true/0", flagName, done, code)
		}
		for _, want := range []string{"Demo does things.", "demo [-static-pages] [DIR]", "-static-pages", "-version"} {
			if !strings.Contains(stdout, want) {
				t.Errorf("%s: stdout lacks %q:\n%s", flagName, want, stdout)
			}
		}
		if stderr != "" {
			t.Errorf("%s: stderr = %q, want empty", flagName, stderr)
		}
	}
}

func TestParseUnknownFlag(t *testing.T) {
	done, code, stdout, stderr, _ := parse(t, "-nope")
	if !done || code != ExitUsage {
		t.Fatalf("done=%v code=%d, want true/2", done, code)
	}
	if stdout != "" {
		t.Errorf("stdout = %q, want empty", stdout)
	}
	if !strings.Contains(stderr, "-nope") || !strings.Contains(stderr, "Usage:") {
		t.Errorf("stderr lacks the flag and the usage:\n%s", stderr)
	}
}

func TestParseSurplusArgument(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		surplus string // "" means the arguments are accepted
	}{
		{"no argument", nil, ""},
		{"instance directory", []string{"inst"}, ""},
		{"directory after --", []string{"--", "-inst"}, ""},
		{"help after the directory", []string{".", "-h"}, "-h"},
		{"option after the directory", []string{".", "-static-pages"}, "-static-pages"},
		{"option with value after the directory", []string{"/instance", "-interval", "0"}, "-interval"},
		{"two directories", []string{"a", "b", "c"}, "b"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Act
			done, code, stdout, stderr, _ := parse(t, tt.args...)

			// Assert
			if tt.surplus == "" {
				if done || code != ExitOK || stderr != "" {
					t.Errorf("done=%v code=%d stderr=%q, want false/0/empty", done, code, stderr)
				}
				return
			}
			if !done || code != ExitUsage || stdout != "" {
				t.Errorf("done=%v code=%d stdout=%q, want true/2/empty", done, code, stdout)
			}
			want := `unexpected argument "` + tt.surplus + `": options go before INSTANCE_DIR`
			if !strings.Contains(stderr, want) || !strings.Contains(stderr, "Usage:") {
				t.Errorf("stderr lacks %q and the usage:\n%s", want, stderr)
			}
		})
	}
}

func TestParseRuns(t *testing.T) {
	done, code, stdout, stderr, fs := parse(t, "-static-pages", "inst")
	if done || code != 0 || stdout != "" || stderr != "" {
		t.Fatalf("done=%v code=%d stdout=%q stderr=%q, want false/0/empty", done, code, stdout, stderr)
	}
	if got := fs.Args(); len(got) != 1 || got[0] != "inst" {
		t.Errorf("Args = %v, want [inst]", got)
	}
}
