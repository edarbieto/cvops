package tasks

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/edarbieto/cvops/apps/api/internal/db/dbgen"
)

// DoneChannel is notified by engine-worker with the task id when a task ends.
const DoneChannel = "tasks_done"

const reconnectDelay = 2 * time.Second

// subscriberBuffer bounds memory per SSE client; a client that falls this far behind
// misses events and can recover with GET /tasks/{id}.
const subscriberBuffer = 32

// Events fans out finished tasks to their owner's subscribers. One connection per API
// process listens on tasks_done (ADR-003).
type Events struct {
	pool   *pgxpool.Pool
	logger *slog.Logger

	mu   sync.Mutex
	subs map[uuid.UUID]map[chan dbgen.Task]struct{}

	readyOnce sync.Once
	ready     chan struct{} // closed once LISTEN first succeeds
}

// NewEvents creates the hub. Call Run to start listening.
func NewEvents(pool *pgxpool.Pool, logger *slog.Logger) *Events {
	return &Events{
		pool: pool, logger: logger, subs: map[uuid.UUID]map[chan dbgen.Task]struct{}{},
		ready: make(chan struct{}),
	}
}

// Ready is closed once the listener is active.
func (e *Events) Ready() <-chan struct{} { return e.ready }

// Subscribe returns a channel of the user's finished tasks and a function that cancels
// the subscription.
func (e *Events) Subscribe(userID uuid.UUID) (<-chan dbgen.Task, func()) {
	ch := make(chan dbgen.Task, subscriberBuffer)
	e.mu.Lock()
	if e.subs[userID] == nil {
		e.subs[userID] = map[chan dbgen.Task]struct{}{}
	}
	e.subs[userID][ch] = struct{}{}
	e.mu.Unlock()
	return ch, func() {
		e.mu.Lock()
		delete(e.subs[userID], ch)
		if len(e.subs[userID]) == 0 {
			delete(e.subs, userID)
		}
		e.mu.Unlock()
	}
}

func (e *Events) publish(t dbgen.Task) {
	if !t.UserID.Valid {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	for ch := range e.subs[uuid.UUID(t.UserID.Bytes)] {
		select {
		case ch <- t:
		default:
			e.logger.Warn("task event dropped: subscriber is not reading", "task_id", t.ID)
		}
	}
}

// Run listens until ctx is done, reconnecting after errors.
func (e *Events) Run(ctx context.Context) {
	for ctx.Err() == nil {
		if err := e.listen(ctx); err != nil && ctx.Err() == nil {
			e.logger.Warn("task events listener failed; reconnecting", "error", err)
			select {
			case <-ctx.Done():
			case <-time.After(reconnectDelay):
			}
		}
	}
}

func (e *Events) listen(ctx context.Context) error {
	pooled, err := e.pool.Acquire(ctx)
	if err != nil {
		return err
	}
	// The connection carries LISTEN state: take it out of the pool for good.
	conn := pooled.Hijack()
	defer conn.Close(context.Background())

	if _, err := conn.Exec(ctx, "LISTEN "+DoneChannel); err != nil {
		return err
	}
	e.readyOnce.Do(func() { close(e.ready) })
	q := dbgen.New(e.pool)
	for {
		n, err := conn.WaitForNotification(ctx)
		if err != nil {
			return err
		}
		id, err := uuid.Parse(n.Payload)
		if err != nil {
			continue
		}
		task, err := q.GetTask(ctx, id)
		if err != nil {
			e.logger.Warn("load finished task", "task_id", id, "error", err)
			continue
		}
		e.publish(task)
	}
}
