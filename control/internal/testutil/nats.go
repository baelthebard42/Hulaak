// Package testutil provides the NATS server and databases used by integration tests.
package testutil

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/nats-io/nats.go"
)

const Stream = "DELIVERIES"

// Env returns a required test setting. Without it the test is skipped locally,
// but fails in CI so that integration tests can never be skipped there unnoticed.
func Env(t *testing.T, key string) string {
	t.Helper()
	v := os.Getenv(key)
	if v == "" {
		if os.Getenv("CI") != "" {
			t.Fatalf("%s must be set in CI", key)
		}
		t.Skipf("%s not set; run `make test`", key)
	}
	return v
}

// KnownBug skips a test that documents a bug which is not fixed yet.
// Set RUN_KNOWN_BUGS=1 to see it fail. Remove the call when fixing the bug.
func KnownBug(t *testing.T, reason string) {
	t.Helper()
	if os.Getenv("RUN_KNOWN_BUGS") == "" {
		t.Skip("known bug: " + reason)
	}
}

// NATS returns the server URL and a JetStream context with no stream present.
// The stream name is fixed in the application code, so tests that use NATS take
// turns through a file lock, even across packages and modules.
func NATS(t *testing.T) (string, nats.JetStreamContext) {
	t.Helper()
	url := Env(t, "TEST_NATS_URL")

	lock, err := os.OpenFile(filepath.Join(os.TempDir(), "hulaak-test-nats.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { lock.Close() }) // closing releases the lock
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}

	nc, err := nats.Connect(url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(nc.Close)
	js, err := nc.JetStream()
	if err != nil {
		t.Fatal(err)
	}
	if err := js.DeleteStream(Stream); err != nil && err != nats.ErrStreamNotFound {
		t.Fatal(err)
	}
	return url, js
}
