package settings

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolveWebDir(t *testing.T) {
	flagDir, envDir, builtin := t.TempDir(), t.TempDir(), t.TempDir()
	missing := filepath.Join(t.TempDir(), "missing")
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name, flag, env, builtin string
		want, wantErr            string
	}{
		{"flag wins", flagDir, envDir, builtin, flagDir, ""},
		{"variable wins over built-in", "", envDir, builtin, envDir, ""},
		{"built-in if it exists", "", "", builtin, builtin, ""},
		{"nothing exists", "", "", missing, "", "-web or OL_WEB_DIR"},
		{"flag missing does not fall through", missing, envDir, builtin, "", "-web"},
		{"variable missing does not fall through", "", missing, builtin, "", "OL_WEB_DIR"},
		{"flag is a file", file, "", builtin, "", "not a directory"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv(EnvWebDir, tt.env)
			got, err := resolveWebDir(tt.flag, tt.builtin)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("error = %v, want one containing %q", err, tt.wantErr)
				}
				return
			}
			if err != nil || got != tt.want {
				t.Fatalf("got %q, %v; want %q", got, err, tt.want)
			}
		})
	}
}

func TestResolveHealthAddr(t *testing.T) {
	t.Run("unset gives the default", func(t *testing.T) {
		unsetEnv(t, EnvHealthAddr)
		if got := ResolveHealthAddr("", false); got != DefaultHealthAddr {
			t.Fatalf("got %q", got)
		}
	})
	t.Run("variable wins over the default", func(t *testing.T) {
		t.Setenv(EnvHealthAddr, "127.0.0.1:9000")
		if got := ResolveHealthAddr("", false); got != "127.0.0.1:9000" {
			t.Fatalf("got %q", got)
		}
	})
	t.Run("empty variable switches it off", func(t *testing.T) {
		t.Setenv(EnvHealthAddr, "")
		if got := ResolveHealthAddr("", false); got != "" {
			t.Fatalf("got %q", got)
		}
	})
	t.Run("flag wins over the variable", func(t *testing.T) {
		t.Setenv(EnvHealthAddr, "127.0.0.1:9000")
		if got := ResolveHealthAddr("127.0.0.1:9100", true); got != "127.0.0.1:9100" {
			t.Fatalf("got %q", got)
		}
	})
	t.Run("empty flag switches it off", func(t *testing.T) {
		t.Setenv(EnvHealthAddr, "127.0.0.1:9000")
		if got := ResolveHealthAddr("", true); got != "" {
			t.Fatalf("got %q", got)
		}
	})
}

// unsetEnv removes key for the test and restores it afterwards.
func unsetEnv(t *testing.T, key string) {
	t.Helper()
	t.Setenv(key, "")
	if err := os.Unsetenv(key); err != nil {
		t.Fatal(err)
	}
}
