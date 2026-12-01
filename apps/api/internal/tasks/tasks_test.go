package tasks_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/edarbieto/cvops/apps/api/internal/db/dbtest"
	"github.com/edarbieto/cvops/apps/api/internal/tasks"
)

// listen returns a connection subscribed to tasks_new.
func listen(t *testing.T, pool *pgxpool.Pool) *pgxpool.Conn {
	t.Helper()
	conn, err := pool.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(conn.Release)
	if _, err := conn.Exec(context.Background(), "LISTEN tasks_new"); err != nil {
		t.Fatal(err)
	}
	return conn
}

func waitNotification(conn *pgxpool.Conn, d time.Duration) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	n, err := conn.Conn().WaitForNotification(ctx)
	if err != nil {
		return "", err
	}
	return n.Payload, nil
}

func TestEnqueueCommitStoresTaskAndNotifies(t *testing.T) {
	pool := dbtest.New(t)
	ctx := context.Background()
	conn := listen(t, pool)

	userID := uuid.Must(uuid.NewV7())
	if _, err := pool.Exec(ctx, "INSERT INTO users (id, email) VALUES ($1, 'a@example.test')", userID); err != nil {
		t.Fatal(err)
	}

	var taskID uuid.UUID
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		task, err := tasks.Enqueue(ctx, tx, &userID, tasks.KindExport, map[string]string{"format": "pdf"})
		taskID = task.ID
		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	payload, err := waitNotification(conn, 2*time.Second)
	if err != nil {
		t.Fatalf("no notification: %v", err)
	}
	if payload != taskID.String() {
		t.Fatalf("notification payload = %q, want %q", payload, taskID)
	}

	var status, kind string
	var attempts, maxAttempts int32
	var body []byte
	var owner uuid.UUID
	err = pool.QueryRow(ctx,
		"SELECT status, kind, attempts, max_attempts, payload, user_id FROM tasks WHERE id = $1", taskID,
	).Scan(&status, &kind, &attempts, &maxAttempts, &body, &owner)
	if err != nil {
		t.Fatal(err)
	}
	if status != "queued" || kind != "export" || attempts != 0 || maxAttempts != 3 || owner != userID {
		t.Fatalf("task = %s %s attempts=%d max=%d user=%s", status, kind, attempts, maxAttempts, owner)
	}
	var got map[string]string
	if err := json.Unmarshal(body, &got); err != nil || got["format"] != "pdf" {
		t.Fatalf("payload = %s (%v)", body, err)
	}
}

func TestEnqueueRollbackLeavesNothing(t *testing.T) {
	pool := dbtest.New(t)
	ctx := context.Background()
	conn := listen(t, pool)

	errAbort := errors.New("abort")
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tasks.Enqueue(ctx, tx, nil, tasks.KindTranslate, map[string]string{}); err != nil {
			return err
		}
		return errAbort
	})
	if !errors.Is(err, errAbort) {
		t.Fatalf("err = %v", err)
	}

	var n int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM tasks").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("tasks after rollback = %d, want 0", n)
	}
	if _, err := waitNotification(conn, 300*time.Millisecond); err == nil {
		t.Fatal("got a notification for a rolled-back task")
	}
}

func TestEnqueueRejectsUnknownKind(t *testing.T) {
	pool := dbtest.New(t)
	ctx := context.Background()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tasks.Enqueue(ctx, tx, nil, tasks.Kind("bogus"), nil); err == nil {
		t.Fatal("expected an error for an unknown kind")
	}
}
