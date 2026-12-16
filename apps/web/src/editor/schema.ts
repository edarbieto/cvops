import { autocompletion, type Completion, type CompletionContext, type CompletionResult } from '@codemirror/autocomplete'
import type { Extension } from '@codemirror/state'
import { hoverTooltip, type EditorView, type Tooltip } from '@codemirror/view'
import { ancestors, ITEM, parseLine, positionAt, siblings, type Level } from './yamlPath'

/**
 * Suggestions and descriptions in the YAML editor, from the JSON schema of the engine's
 * rendercv (served next to the preview's assets, so it always matches what renders).
 */

type Node = {
  $ref?: string
  type?: string | string[]
  title?: string
  description?: string | null
  properties?: Record<string, Node>
  additionalProperties?: boolean | Node
  items?: Node
  anyOf?: Node[]
  oneOf?: Node[]
  enum?: unknown[]
  const?: unknown
  examples?: unknown[]
  discriminator?: { propertyName: string; mapping: Record<string, string> }
}
type Root = Node & { $defs: Record<string, Node> }

let loading: Promise<Root | null> | null = null

/** The schema, fetched once per page; null when it cannot be had (offline, older engine). */
export function loadSchema(): Promise<Root | null> {
  loading ??= (async () => {
    const res = await fetch('/api/v1/assets/typst/manifest')
    if (!res.ok) throw new Error(`asset manifest: HTTP ${res.status}`)
    const manifest: { base_url: string; schema?: string } = await res.json()
    if (!manifest.schema) return null
    const schema = await fetch(manifest.base_url + manifest.schema)
    if (!schema.ok) throw new Error(`schema: HTTP ${schema.status}`)
    return (await schema.json()) as Root
  })().catch(() => {
    loading = null // try again on the next request
    return null
  })
  return loading
}

function deref(root: Root, node: Node): Node {
  for (let i = 0; node.$ref && i < 32; i++) {
    const name = node.$ref.replace('#/$defs/', '')
    node = root.$defs[name] ?? {}
  }
  return node
}

/**
 * The concrete shapes a node allows, nulls left out. A discriminated union narrows to
 * the branch its key names in `values` (e.g. design's theme), when there is one.
 */
function shapes(root: Root, node: Node, values: Map<string, string> = new Map()): Node[] {
  node = deref(root, node)
  const d = node.discriminator
  const chosen = d && values.get(d.propertyName)
  if (d && chosen && d.mapping[chosen]) return shapes(root, { $ref: d.mapping[chosen] }, values)
  const union = node.anyOf ?? node.oneOf
  if (union) return union.flatMap((n) => shapes(root, n, values))
  if (node.type === 'null') return []
  return [node]
}

/** The schema of `segment` inside each shape, before dereferencing (it carries the description). */
function child(shapesOf: Node[], segment: string): Node[] {
  return shapesOf.flatMap((s) => {
    if (segment === ITEM) return s.items ? [s.items] : []
    const p = s.properties?.[segment]
    if (p) return [p]
    return typeof s.additionalProperties === 'object' ? [s.additionalProperties] : []
  })
}

/** One node for a key that several shapes define (e.g. `theme` in every theme). */
function union(raws: Node[]): Node {
  if (raws.length === 1) return raws[0]
  return {
    anyOf: raws,
    description: raws.find((r) => r.description)?.description,
    examples: raws.find((r) => r.examples)?.examples,
  }
}

/** The shapes allowed for the mapping that holds a key at the end of `path`. */
function resolve(root: Root, lines: readonly string[], path: Level[], here: Map<string, string>) {
  // A level's own keys narrow its unions, so read each mapping's keys on the way down.
  const keysAt = (j: number) => (j < path.length ? siblings(lines, path[j].line, path[j].col) : here)
  const keysWith = (j: number) => {
    const map = keysAt(j)
    if (j < path.length && path[j].segment !== ITEM) map.set(path[j].segment, '')
    return map
  }
  let cur = shapes(root, root, keysWith(0))
  for (let j = 0; j < path.length; j++) {
    const next = j + 1 < path.length ? keysWith(j + 1) : here
    cur = child(cur, path[j].segment).flatMap((n) => shapes(root, n, next))
  }
  return cur
}

type Description = {
  detail?: string
  info?: string
  examples: string[]
  values: string[]
  kind: 'object' | 'list' | 'scalar'
}

function describe(root: Root, raw: Node): Description {
  const target = deref(root, raw)
  const all = shapes(root, raw)
  const fixedValues = (s: Node) => [...(s.enum ?? []), ...(s.const !== undefined ? [s.const] : []), ...(s.type === 'boolean' ? [true, false] : [])]
  const values = [...new Set(all.flatMap(fixedValues).map(String))]
  const isObject = (s: Node) => s.type === 'object' || !!s.properties || typeof s.additionalProperties === 'object'
  const kind = all.length > 0 && all.every(isObject) ? 'object' : all.length > 0 && all.every((s) => s.type === 'array') ? 'list' : 'scalar'
  const typeOf = (s: Node) => (s.type === 'array' ? 'list' : isObject(s) ? 'object' : s.type ? String(s.type) : undefined)
  const types = [...new Set(all.map(typeOf).filter((t) => t !== undefined))]
  // Fixed values name the field only when nothing else is allowed (e.g. not "present" for a date).
  const fixed = all.every((s) => s.enum || s.const !== undefined || s.type === 'boolean')
  const detail = fixed && values.length > 0 && values.length <= 4 ? values.join(' | ') : types.join(' | ') || undefined
  const info = raw.description ?? target.description ?? all.find((s) => s.description)?.description ?? undefined
  const examples = (raw.examples ?? target.examples ?? [])
    .filter((e) => typeof e === 'string' || typeof e === 'number')
    .slice(0, 3)
    .map(String)
  return { detail, info: info ?? undefined, examples, values, kind }
}

function quote(value: string) {
  return /^[\w.-]+$/.test(value) ? value : JSON.stringify(value)
}

type Labels = { examples: string }

/** The description and examples of a key, for the completion list. */
function infoText(d: Description, labels: Labels) {
  const parts = [d.info, d.examples.length > 0 ? `${labels.examples}: ${d.examples.join(', ')}` : undefined]
  return parts.filter(Boolean).join('\n\n') || undefined
}

/** Completion source: keys allowed where the cursor is, and the values a key allows. */
async function completions(context: CompletionContext, labels: Labels): Promise<CompletionResult | null> {
  const doc = context.state.doc
  const line = doc.lineAt(context.pos)
  const lines = doc.toString().split('\n')
  const pos = positionAt(lines, line.number - 1, context.pos - line.from, line.from)
  if (!pos) return null
  if (!context.explicit && pos.word === '' && pos.kind === 'key') return null
  const root = await loadSchema()
  if (!root || context.aborted) return null
  const holder = resolve(root, lines, pos.path, pos.siblings)

  if (pos.kind === 'value') {
    const raws = child(holder, pos.key)
    const values = raws.length > 0 ? describe(root, union(raws)).values : []
    if (values.length === 0) return null
    return { from: pos.from, options: values.map((v) => ({ label: v, apply: quote(v), type: 'enum' })), validFor: /^[\w.-]*$/ }
  }

  const keys = new Map<string, Node[]>()
  for (const shape of holder) {
    for (const [key, raw] of Object.entries(shape.properties ?? {})) {
      if (!pos.siblings.has(key)) keys.set(key, [...(keys.get(key) ?? []), raw])
    }
  }
  if (keys.size === 0) return null
  const indent = ' '.repeat(pos.col + 2)
  const options: Completion[] = [...keys].map(([key, raws]) => {
    const d = describe(root, union(raws))
    const apply = d.kind === 'object' ? `${key}:\n${indent}` : d.kind === 'list' ? `${key}:\n${indent}- ` : `${key}: `
    return { label: key, apply, detail: d.detail, info: infoText(d, labels), type: 'property' }
  })
  return { from: pos.from, options, validFor: /^[\w-]*$/ }
}

/** The key under the pointer: where it is and the schema of its value. */
function keyAt(root: Root, lines: readonly string[], lineIdx: number, ch: number) {
  const line = parseLine(lines[lineIdx])
  if (line?.key === undefined || line.keyCol === undefined || ch < line.keyCol || ch > line.keyEnd!) return null
  const path = ancestors(lines, lineIdx, line.keyCol, line.dashes)
  const holder = resolve(root, lines, path, siblings(lines, lineIdx, line.keyCol))
  const raws = child(holder, line.key)
  return raws.length > 0 ? { line, raw: union(raws) } : null
}

/** Hover source: a key's type, description and examples. */
async function hover(view: EditorView, pos: number, labels: Labels): Promise<Tooltip | null> {
  const root = await loadSchema()
  if (!root) return null
  const doc = view.state.doc
  const line = doc.lineAt(pos)
  const found = keyAt(root, doc.toString().split('\n'), line.number - 1, pos - line.from)
  if (!found) return null
  const d = describe(root, found.raw)
  if (!d.info && !d.detail && d.examples.length === 0) return null
  return {
    pos: line.from + found.line.keyCol!,
    end: line.from + found.line.keyEnd!,
    create() {
      const dom = document.createElement('div')
      dom.className = 'cm-schema-hover'
      const head = document.createElement('div')
      head.className = 'cm-schema-hover-head'
      head.append(code(found.line.key!), ' ', Object.assign(document.createElement('span'), { textContent: d.detail ?? '' }))
      dom.append(head)
      if (d.info) dom.append(paragraph(d.info))
      if (d.examples.length > 0) {
        const p = document.createElement('p')
        p.className = 'cm-schema-hover-examples'
        p.append(`${labels.examples}: `)
        d.examples.forEach((e, i) => p.append(...(i ? [', '] : []), code(e)))
        dom.append(p)
      }
      return { dom }
    },
  }
}

/** Suggestions (typing, or Ctrl+Space) and descriptions on hover, for the YAML editor. */
export function schemaSupport(labels: Labels): Extension[] {
  return [
    autocompletion({ override: [(context) => completions(context, labels)], icons: false }),
    hoverTooltip((view, pos) => hover(view, pos, labels), { hideOnChange: true }),
  ]
}

/**
 * Enter after a key with no value ("cv:") opens its block one level in; anything else
 * is left to the default Enter.
 */
export function indentAfterKey(view: EditorView): boolean {
  const { state } = view
  const range = state.selection.main
  if (state.selection.ranges.length > 1 || !range.empty) return false
  const line = state.doc.lineAt(range.head)
  const before = line.text.slice(0, range.head - line.from)
  const parsed = parseLine(before)
  if (parsed?.keyCol === undefined || parsed.value !== '' || line.text.slice(range.head - line.from).trim() !== '') return false
  view.dispatch(state.update(state.replaceSelection('\n' + ' '.repeat(parsed.keyCol + 2)), { scrollIntoView: true, userEvent: 'input' }))
  return true
}

function code(text: string) {
  const el = document.createElement('code')
  el.textContent = text
  return el
}

/** Descriptions use `backticks` for names and values. */
function paragraph(text: string) {
  const p = document.createElement('p')
  text.split('`').forEach((part, i) => p.append(i % 2 ? code(part) : part))
  return p
}
