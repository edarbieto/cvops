// Rendering engine capacity: YAML → Typst conversions and validations, the work behind
// every live preview and every export. Runs inside the engine network (no auth, no rate
// limits), so it measures the engine alone. See README.md.
import http from 'k6/http'
import { check } from 'k6'

const BASE = __ENV.ENGINE_URL || 'http://engine-http:8000'
const PEAK = Number(__ENV.PEAK || 16)
const json = { headers: { 'Content-Type': 'application/json' } }

export const options = {
  scenarios: {
    ramp: {
      executor: 'ramping-vus',
      stages: [
        { duration: '30s', target: Math.max(1, Math.ceil(PEAK / 8)) },
        { duration: '1m', target: Math.ceil(PEAK / 4) },
        { duration: '1m', target: Math.ceil(PEAK / 2) },
        { duration: '1m', target: PEAK },
        { duration: '20s', target: 0 },
      ],
    },
  },
  thresholds: { http_req_failed: ['rate<0.01'] },
}

export function setup() {
  const r = http.post(`${BASE}/internal/sample`, JSON.stringify({ name: 'Load Test', locale: 'en' }), json)
  check(r, { 'sample 200': (x) => x.status === 200 })
  return { content: r.json('content') }
}

export default function ({ content }) {
  const body = JSON.stringify({ content })
  check(http.post(`${BASE}/internal/render/typst`, body, json, { tags: { name: 'render' } }), { 'render 200': (x) => x.status === 200 })
  check(http.post(`${BASE}/internal/validate`, body, json, { tags: { name: 'validate' } }), { 'validate 200': (x) => x.status === 200 })
}
