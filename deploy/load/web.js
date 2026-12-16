// The instance as visitors and signed-in users reach it, through the reverse proxy.
// BASE_URL is the instance; SESSION (optional) is a cvops_session cookie value of a test
// account: with it, a second scenario browses the app's read endpoints. Writes are left
// out on purpose: they are rate-limited per user. See README.md.
import http from 'k6/http'
import { check, group, sleep } from 'k6'

const BASE = (__ENV.BASE_URL || 'http://localhost:8080').replace(/\/$/, '')
const SESSION = __ENV.SESSION || ''
const PEAK = Number(__ENV.PEAK || 100)

const ramp = (peak) => ({
  executor: 'ramping-vus',
  stages: [
    { duration: '30s', target: Math.ceil(peak / 4) },
    { duration: '1m', target: Math.ceil(peak / 2) },
    { duration: '1m', target: peak },
    { duration: '1m', target: peak },
    { duration: '20s', target: 0 },
  ],
})

export const options = {
  scenarios: {
    visitors: { ...ramp(PEAK), exec: 'visitor' },
    ...(SESSION ? { users: { ...ramp(Math.ceil(PEAK / 2)), exec: 'user' } } : {}),
  },
  thresholds: {
    http_req_failed: ['rate<0.01'],
    'http_req_duration{scenario:visitors}': ['p(95)<800'],
    'http_req_duration{scenario:users}': ['p(95)<800'],
  },
}

// The landing page and what a browser fetches for it.
export function visitor() {
  group('landing', () => {
    const page = http.get(`${BASE}/`, { tags: { name: 'page' } })
    check(page, { 'landing 200': (r) => r.status === 200 })
    const assets = [...page.body.matchAll(/(?:src|href)="(\/assets\/[^"]+)"/g)].map((m) => ['GET', BASE + m[1], null, { tags: { name: 'asset' } }])
    assets.push(['GET', `${BASE}/api/v1/instance`, null, { tags: { name: 'instance' } }])
    http.batch(assets).forEach((r) => check(r, { 'asset 200': (x) => x.status === 200 }))
  })
  sleep(1 + Math.random() * 2)
}

// A signed-in user opening the CV list and a CV.
export function user() {
  const params = (name) => ({ tags: { name }, cookies: { cvops_session: SESSION } })
  const cvs = http.get(`${BASE}/api/v1/cvs`, params('cvs'))
  check(cvs, { 'cvs 200': (r) => r.status === 200 })
  const items = cvs.status === 200 ? cvs.json('items') : []
  http.get(`${BASE}/api/v1/me`, params('me'))
  if (items.length) {
    const id = items[Math.floor(Math.random() * items.length)].id
    const r = http.batch([
      ['GET', `${BASE}/api/v1/cvs/${id}`, null, params('cv')],
      ['GET', `${BASE}/api/v1/cvs/${id}/draft`, null, params('draft')],
      ['GET', `${BASE}/api/v1/cvs/${id}/versions`, null, params('versions')],
    ])
    r.forEach((x) => check(x, { 'cv read 200': (y) => y.status === 200 }))
  }
  sleep(1 + Math.random() * 2)
}
