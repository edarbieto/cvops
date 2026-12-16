// Package tasks enqueues background work for engine-worker (ADR-003).
//
// Enqueue runs inside the caller's transaction, so a task exists if and only if the data
// it depends on was committed. The NOTIFY it issues is delivered by Postgres on commit.
package tasks

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/edarbieto/cvops/apps/api/internal/db/dbgen"
)

// Kind is the type of work a task carries; engine-worker has one handler per kind.
type Kind string

const (
	KindExport    Kind = "export"
	KindTranslate Kind = "translate"
	KindImport    Kind = "import"
	KindTailor    Kind = "tailor"
)

// maxAttempts per kind. Retry backoff and lock timeouts are owned by engine-worker.
var maxAttempts = map[Kind]int32{
	KindExport:    3,
	KindTranslate: 3,
	// Each run of an import calls the model again; one retry covers a passing outage.
	KindImport: 2,
	KindTailor: 2,
}

// Enqueue inserts a queued task and wakes the workers when tx commits. userID is nil for
// system tasks. payload is stored as JSON (see api.md "Task payloads").
func Enqueue(ctx context.Context, tx pgx.Tx, userID *uuid.UUID, kind Kind, payload any) (dbgen.Task, error) {
	attempts, ok := maxAttempts[kind]
	if !ok {
		return dbgen.Task{}, fmt.Errorf("enqueue: unknown task kind %q", kind)
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return dbgen.Task{}, fmt.Errorf("enqueue: encode payload: %w", err)
	}
	var owner pgtype.UUID
	if userID != nil {
		owner = pgtype.UUID{Bytes: *userID, Valid: true}
	}

	q := dbgen.New(tx)
	task, err := q.CreateTask(ctx, dbgen.CreateTaskParams{
		ID:          uuid.Must(uuid.NewV7()),
		UserID:      owner,
		Kind:        string(kind),
		Payload:     body,
		MaxAttempts: attempts,
	})
	if err != nil {
		return dbgen.Task{}, fmt.Errorf("enqueue: insert task: %w", err)
	}
	if err := q.NotifyTaskQueued(ctx, task.ID.String()); err != nil {
		return dbgen.Task{}, fmt.Errorf("enqueue: notify: %w", err)
	}
	return task, nil
}
