import { getTask, type Task } from './api'

// One SSE connection per tab delivers finished tasks (api.md "Exports and tasks").
// Events are not replayed, so pending tasks are re-read on every (re)connect and on a slow
// safety-net interval.

const SAFETY_POLL_MS = 10_000

type Waiter = { resolve: (t: Task) => void; reject: (e: Error) => void }

const waiters = new Map<string, Waiter>()
let source: EventSource | null = null
let poller: number | undefined

function settle(task: Task) {
  if (task.status !== 'done' && task.status !== 'failed') return
  const w = waiters.get(task.id)
  if (!w) return
  waiters.delete(task.id)
  w.resolve(task)
  if (waiters.size === 0) stop()
}

function pollPending() {
  for (const [id, w] of waiters) {
    getTask(id).then(settle, (e: Error) => {
      waiters.delete(id)
      w.reject(e)
    })
  }
}

function onEvent(e: MessageEvent<string>) {
  try {
    settle(JSON.parse(e.data) as Task)
  } catch {
    // Ignore malformed events; the poll will catch up.
  }
}

function start() {
  if (source) return
  source = new EventSource('/api/v1/tasks/events')
  source.addEventListener('task.completed', onEvent)
  source.addEventListener('task.failed', onEvent)
  source.addEventListener('open', pollPending)
  poller = window.setInterval(pollPending, SAFETY_POLL_MS)
}

function stop() {
  source?.close()
  source = null
  window.clearInterval(poller)
}

/** The error code a failed task's message starts with ("CODE: details"), if any. */
export function taskErrorCode(message: string | undefined) {
  return /^([A-Z][A-Z_]+):/.exec(message ?? '')?.[1]
}

/** Resolves with the task once it is done or failed. */
export function waitForTask(id: string): Promise<Task> {
  start()
  return new Promise((resolve, reject) => {
    waiters.set(id, { resolve, reject })
    // Covers a task that finished before this waiter was registered.
    getTask(id).then(settle, () => {})
  })
}
