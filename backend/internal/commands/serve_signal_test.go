//go:build unix

package commands

import (
	"bufio"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// envServeChild makes TestSecondSignalEndsServeAtOnce run serve in place of
// the test; its value is the public directory.
const envServeChild = "OL_TEST_SERVE_PUBLIC_DIR"

func TestSecondSignalEndsServeAtOnce(t *testing.T) {
	if public := os.Getenv(envServeChild); public != "" {
		os.Exit(Serve([]string{"-addr", "127.0.0.1:0", "-health-addr=", "-interval", "0", "-shutdown-delay", "1m",
			"-web", filepath.Join("..", "..", "..", "web"), "-public", public,
			filepath.Join("..", "..", "..", "example-instance")}, io.Discard, os.Stderr))
	}
	for _, sig := range []syscall.Signal{syscall.SIGTERM, syscall.SIGINT} {
		t.Run(sig.String(), func(t *testing.T) {
			// Arrange: serve with a delay of a minute, in its own process.
			child := startServeChild(t)
			child.await(t, "first build online")

			// Act: the first signal starts the delay, the second ends it.
			child.signal(t, sig)
			child.await(t, "shutdown delay, the site keeps serving")
			err := child.signalUntilExit(t, sig)

			// Assert: ended by the signal, long before the delay.
			var exit *exec.ExitError
			if !errors.As(err, &exit) {
				t.Fatalf("serve ended with %v, want death by %s", err, sig)
			}
			if ws, ok := exit.Sys().(syscall.WaitStatus); !ok || !ws.Signaled() || ws.Signal() != sig {
				t.Errorf("serve ended with %v, want death by %s", err, sig)
			}
		})
	}
}

// serveChild is serve running in its own process.
type serveChild struct {
	cmd    *exec.Cmd
	stderr io.Reader
	lines  *bufio.Scanner
}

func startServeChild(t *testing.T) serveChild {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestSecondSignalEndsServeAtOnce$")
	cmd.Env = append(os.Environ(), envServeChild+"="+t.TempDir(), "OL_UPDATE_CHECK=false")
	stderr, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	return serveChild{cmd: cmd, stderr: stderr, lines: bufio.NewScanner(stderr)}
}

// await reads the log until a line holds part.
func (c serveChild) await(t *testing.T, part string) {
	t.Helper()
	for c.lines.Scan() {
		if strings.Contains(c.lines.Text(), part) {
			return
		}
	}
	t.Fatalf("serve ended without logging %q", part)
}

func (c serveChild) signal(t *testing.T, sig syscall.Signal) {
	t.Helper()
	if err := c.cmd.Process.Signal(sig); err != nil {
		t.Fatal(err)
	}
}

// signalUntilExit sends sig until the process ends and returns what Wait
// reports. Signal handling is reset right after the first signal, but not
// for certain before the log line of the delay, so one more may be needed.
func (c serveChild) signalUntilExit(t *testing.T, sig syscall.Signal) error {
	t.Helper()
	done := make(chan error, 1)
	go func() {
		_, _ = io.Copy(io.Discard, c.stderr)
		done <- c.cmd.Wait()
	}()
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	timeout := time.After(10 * time.Second)
	for {
		_ = c.cmd.Process.Signal(sig)
		select {
		case err := <-done:
			return err
		case <-tick.C:
		case <-timeout:
			_ = c.cmd.Process.Kill()
			t.Fatal("the second signal did not end serve")
		}
	}
}
