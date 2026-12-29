package testutil

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/google/uuid"
	_ "github.com/lib/pq"
)

// DB creates a new database, builds it from the real migrations, and drops it
// when the test ends.
func DB(t *testing.T) *sql.DB {
	t.Helper()
	adminURL := Env(t, "TEST_DATABASE_URL")

	admin, err := sql.Open("postgres", adminURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { admin.Close() })

	name := "test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err := admin.Exec("CREATE DATABASE " + name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := admin.Exec("DROP DATABASE " + name + " WITH (FORCE)"); err != nil {
			t.Errorf("drop test database: %v", err)
		}
	})

	u, err := url.Parse(adminURL)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	db, err := sql.Open("postgres", u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })

	_, self, _, _ := runtime.Caller(0)
	files, err := filepath.Glob(filepath.Join(filepath.Dir(self), "../../database/migrations/*.up.sql"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no migrations found (err: %v)", err)
	}
	for _, f := range files { // Glob returns sorted names
		body, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(string(body)); err != nil {
			t.Fatalf("migration %s: %v", filepath.Base(f), err)
		}
	}
	return db
}

// User inserts a client user and returns its ID.
func User(t *testing.T, db *sql.DB) string {
	t.Helper()
	id := uuid.NewString()
	Exec(t, db, `INSERT INTO client_user (client_id, client_username, client_email, password_hash)
		VALUES ($1, $2, $3, 'x')`, id, "user-"+id, id+"@example.com")
	return id
}

// Delivery inserts a pending delivery with its outbox row and returns its ID.
func Delivery(t *testing.T, db *sql.DB) string {
	t.Helper()
	user, event, endpoint, delivery := User(t, db), uuid.NewString(), uuid.NewString(), uuid.NewString()
	payload := json.RawMessage(`{"n": 1}`)
	Exec(t, db, `INSERT INTO endpoints (endpoint_id, destination_reference, source, event_type, endpoint_url)
		VALUES ($1, $2, $3, 'order.created', 'http://example.test/hook')`, endpoint, "dest-"+endpoint, user)
	Exec(t, db, `INSERT INTO events (event_id, event_type, event_source, event_destination, payload)
		VALUES ($1, 'order.created', $2, $3, $4)`, event, user, "dest-"+endpoint, payload)
	Exec(t, db, `INSERT INTO delivery (id, event_id, endpoint_id) VALUES ($1, $2, $3)`, delivery, event, endpoint)
	Exec(t, db, `INSERT INTO outbox (id, delivery_id, endpoint, event_source, event_type, payload)
		VALUES ($1, $2, 'http://example.test/hook', $3, 'order.created', $4)`, uuid.NewString(), delivery, user, payload)
	return delivery
}

func Exec(t *testing.T, db *sql.DB, query string, args ...any) {
	t.Helper()
	if _, err := db.ExecContext(context.Background(), query, args...); err != nil {
		t.Fatal(err)
	}
}

func Count(t *testing.T, db *sql.DB, table string) int {
	t.Helper()
	var n int
	if err := db.QueryRow("SELECT count(*) FROM " + table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}
