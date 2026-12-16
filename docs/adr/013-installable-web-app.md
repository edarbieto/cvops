# ADR-013: Installable web app, online only

- Status: **Accepted**
- Date: 2026-12-16
- Deciders: Project maintainer

## Context and Problem Statement

M4.2 makes the signed-in app usable on phones and lets people add it to the home screen
of Android and iOS, so it opens in its own window like an app. The layout work (phone
breakpoints, touch targets) reuses the M4.0 components and needs no decision. What it
takes to be installable does: a web app manifest, and possibly a service worker for
offline start and caching.

CVOps is online by nature: every screen reads its data from the API, the draft is
saved to the server by autosave (ADR-006), and the preview turns YAML into Typst on the
server (ADR-004). Offline, there is nothing useful to show beyond the app's frame.

A service worker sits between the page and the network for every request in its scope.
One that caches the wrong response could show a CV to the next person on a shared
device, keep serving a share link after it was turned off, or keep a signed-out user
looking signed in. Is it worth having, and what happens when the connection drops?

### Decision drivers

- Add to home screen on Android (Chrome) and iOS (Safari), opening in its own window
- No user data cached on the device, so signing out or sharing a device needs no
  cleanup 🔒
- A turned-off share link stops working at once
- Edits are not lost when the connection drops for a moment while editing
- Few moving parts for one maintainer

## Considered Options

| Option | Description |
|--------|-------------|
| A | Online only: a web app manifest and the page's meta tags, no service worker; the page itself handles a lost connection |
| B | A hand-written service worker that caches the app's build files (shell and the Typst compiler WASM) for offline start and faster loads |
| C | vite-plugin-pwa (Workbox): a generated service worker with precache and runtime caching rules |

## Decision Outcome

Chosen option: **A**, because installing needs only the manifest in current Chrome and
Safari, and a service worker would buy an offline start that cannot do anything useful
without the API, at the cost of the one piece of M4.2 that can leak data if written
wrong, plus an update flow and a build step to maintain.

### Manifest and page

- `/manifest.webmanifest`, static in `public/`: `name` and `short_name` "CVOps",
  `start_url` and `scope` `/`, `display: standalone`, `background_color` and
  `theme_color` from the light theme, icons 192 and 512 px plus a maskable 512 px
  drawn from the logo.
- `index.html`: the manifest link, `theme-color` metas per colour scheme (browsers
  prefer them over the manifest's single colour), `viewport-fit=cover` for safe areas,
  and the existing `apple-touch-icon.png` for iOS.
- No service worker is registered, and nothing is cached beyond what the browser's HTTP
  cache does today (hashed build files and Typst assets are already long-lived).

### Standalone window

Installed, the app has no address bar and no browser back button (iOS has no system
back gesture for it either). Every screen must offer its own way back through the top
bar or a back link, and links that leave the app (job postings, share pages, the
source code link) open outside it (`target="_blank"`). Sign-in goes through the
provider's pages inside the window and returns to it.

### Lost connection

- A banner under the top bar while the browser is offline (`navigator.onLine` and the
  `online`/`offline` events): "You are offline. Your changes stay on this page and are
  saved when the connection returns."
- Autosave keeps the edits in the page while offline (state "Offline, not saved yet"
  instead of an error) and saves them when the `online` event fires. Saving a version,
  exporting, translating and sharing are disabled while offline; the banner says why,
  and the save buttons say it in their tooltip. The preview keeps its last render and
  runs again on reconnect.
- Screens that fail to load show their existing error with **Try again**.
- Drafts are not written to device storage. Closing the page with unsaved edits shows
  the existing `beforeunload` warning, which Safari may skip for an installed app.

### Positive consequences

- Installable on both platforms with a static file and a few meta tags.
- Nothing on the device holds user data; sign-out, shared devices and turned-off share
  links need no extra handling.
- A new version reaches users on their next load, as today: no update prompt.

### Negative consequences

- Opening the installed app without a connection shows the browser's error page.
- Start-up is as fast as the HTTP cache allows; mobile browsers may evict the 28 MB
  Typst compiler WASM, which then downloads again (10.8 MB gzipped).
- On iOS an installed app has its own cookies: users sign in again inside it.

### Revisit trigger

Phone start-up proves slow because the compiler WASM keeps downloading, or people need
to open the app without a connection: add a service worker that caches build files
only (option B), under a new ADR.

## Pros and Cons of the Options

### A — Online only

- Good, because installable with no code that touches requests.
- Good, because nothing to update, version or clear on the device.
- Bad, because no offline start and no control over how long the WASM stays cached.

### B — Hand-written service worker for build files

- Good, because the app opens offline, starts from cache and keeps the WASM.
- Bad, because the worker, its precache list and its update prompt are ours to write,
  review and test, and a mistake in its rules can cache user data.
- Bad, because the offline start shows a frame with no data: CVOps needs the API.

### C — vite-plugin-pwa (Workbox)

- Good, because precache, strategies and update prompts come built in.
- Bad, because the generated worker is harder to review, and a routing rule written too
  wide in config can cache `/api/` responses unnoticed.
- Bad, because it adds a build plugin and Workbox to the web build for the offline
  start of option B, which is of little use here.

## Links

- [ADR-004](004-live-preview-hybrid-rendering.md) (preview needs the API)
- [ADR-006](006-versioning-drafts-and-snapshots.md) (drafts saved by autosave)
- [ROADMAP — M4.2](../roadmap/ROADMAP.md)
