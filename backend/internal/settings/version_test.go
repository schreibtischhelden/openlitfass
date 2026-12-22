package settings

import "testing"

func TestVersionString(t *testing.T) {
	saved := [4]string{Version, Commit, CommitTime, BuildTime}
	t.Cleanup(func() { Version, Commit, CommitTime, BuildTime = saved[0], saved[1], saved[2], saved[3] })

	tests := []struct {
		version, commit, want string
	}{
		{"0.15.0", "1a2b3c4d5e6f", "openLitfass v0.15.0 (commit 1a2b3c4, committed 2026-12-21T18:04:00Z, built 2026-12-22T09:12:00Z)"},
		{"main", "abc", "openLitfass main (commit abc, committed 2026-12-21T18:04:00Z, built 2026-12-22T09:12:00Z)"},
	}
	for _, tt := range tests {
		Version, Commit, CommitTime, BuildTime = tt.version, tt.commit, "2026-12-21T18:04:00Z", "2026-12-22T09:12:00Z"
		if got := VersionString(); got != tt.want {
			t.Errorf("VersionString() = %q, want %q", got, tt.want)
		}
	}
}

func TestVersionStringDefaults(t *testing.T) {
	saved := [4]string{Version, Commit, CommitTime, BuildTime}
	t.Cleanup(func() { Version, Commit, CommitTime, BuildTime = saved[0], saved[1], saved[2], saved[3] })
	Version, Commit, CommitTime, BuildTime = "dev", "unknown", "unknown", "unknown"
	want := "openLitfass dev (commit unknown, committed unknown, built unknown)"
	if got := VersionString(); got != want {
		t.Errorf("VersionString() = %q, want %q", got, want)
	}
}
