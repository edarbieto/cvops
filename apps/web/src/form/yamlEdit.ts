/**
 * Edits CV YAML text for the form (ADR-006), without formatting it.
 *
 * Every edit splices the text: only the value, entry or list item the form changed is
 * written (in the canonical layout), and every other character of the file stays as it
 * was. The `yaml` document model is used to read and to find where things are, never to
 * rewrite the whole text. Formatting is the server's job: it formats content when it is
 * saved (a version, a translation, an import) and on the editor's Format button.
 */
import { isMap, isScalar, isSeq, parseDocument, stringify, type Document, type Node, type Pair, type YAMLMap, type YAMLSeq } from 'yaml'

export type Path = (string | number)[]

/** Same notation as engine diagnostics: cv.sections.experience[0].start_date */
export function pathKey(path: Path): string {
  return path.reduce<string>((acc, p) => (typeof p === 'number' ? `${acc}[${p}]` : acc ? `${acc}.${p}` : p), '')
}

export function parseCv(text: string): Document | null {
  const doc = parseDocument(text)
  return doc.errors.length > 0 ? null : doc
}

const asText = (v: unknown): string => (v === null || v === undefined ? '' : String(v))

/** Plain-JS value at path (strings for scalars), or undefined. */
export function read(doc: Document, path: Path): unknown {
  const node = doc.getIn(path, true)
  if (node === undefined || node === null) return undefined
  if (isScalar(node)) return node.value
  return isMap(node) || isSeq(node) ? node.toJSON() : undefined
}

export const readText = (doc: Document, path: Path) => asText(read(doc, path))

/** Settings of the YAML the form writes: the canonical layout (see the engine's canonical.py). */
const WRITE = { lineWidth: 0, indent: 2, indentSeq: true, nullStr: '' } as const

/** YAML for one scalar value on a single line. Dates like 2024 stay numbers. */
export function scalarSource(value: string, opts: { year?: boolean } = {}): string {
  if (value === '') return ''
  if (opts.year && /^\d{4}$/.test(value)) return value
  const single = stringify(value, { lineWidth: 0, defaultStringType: value.includes('\n') ? 'QUOTE_DOUBLE' : 'PLAIN' })
  return single.trimEnd()
}

// --- Text positions ------------------------------------------------------------------

const lineStart = (text: string, pos: number) => text.lastIndexOf('\n', pos - 1) + 1
/** The position after the newline that ends the line holding pos (or the text's end). */
const lineEnd = (text: string, pos: number) => {
  const i = text.indexOf('\n', pos)
  return i === -1 ? text.length : i + 1
}
const column = (text: string, pos: number) => pos - lineStart(text, pos)
/** Spaces at the start of the line holding pos: a block sequence's dash column. */
const lineIndent = (text: string, pos: number) => text.slice(lineStart(text, pos)).search(/[^ ]|$/)
/** Whether only spaces precede pos on its line (else it follows a `- ` on the same line). */
const startsLine = (text: string, pos: number) => text.slice(lineStart(text, pos), pos).trim() === ''
const indentLines = (block: string, indent: number) =>
  block
    .split('\n')
    .map((line) => (line === '' ? line : ' '.repeat(indent) + line))
    .join('\n')
const withNewline = (s: string) => (s === '' || s.endsWith('\n') ? s : s + '\n')

type Located = { kind: 'map'; map: YAMLMap; pair: Pair | undefined; key: string } | { kind: 'seq'; seq: YAMLSeq; index: number }

/** The collection holding the last step of path, and that step; null when a parent is missing or is not a collection. */
function locate(doc: Document, path: Path): Located | null {
  const parent = path.length === 1 ? doc.contents : doc.getIn(path.slice(0, -1), true)
  const last = path[path.length - 1]
  if (isMap(parent) && typeof last === 'string') {
    const pair = parent.items.find((p) => isScalar(p.key) && String(p.key.value) === last) as Pair | undefined
    return { kind: 'map', map: parent, pair, key: last }
  }
  if (isSeq(parent) && typeof last === 'number') return { kind: 'seq', seq: parent, index: last }
  return null
}

const range = (node: unknown) => (node as Node | null | undefined)?.range ?? null

/** Where a block sequence item starts and ends in the text: whole lines, its dash's included. */
function itemBlock(text: string, seq: YAMLSeq, i: number): [number, number] {
  const start = lineStart(text, range(seq.items[i])![0])
  if (i + 1 < seq.items.length) return [start, lineStart(text, range(seq.items[i + 1])![0])]
  const end = range(seq.items[i])![1]
  return [start, lineEnd(text, Math.max(start, end - 1))]
}

/** The lines of a map entry, from its key to the end of its value. */
function pairBlock(text: string, pair: Pair): [number, number] {
  const key = range(pair.key)!
  const value = range(pair.value)
  const end = value && value[1] > key[1] ? value[1] : key[1]
  return [lineStart(text, key[0]), lineEnd(text, Math.max(key[0], end - 1))]
}

/** The text a whole block collection spans (last line included). */
const collectionEnd = (text: string, node: YAMLMap | YAMLSeq) => {
  const r = range(node)!
  return lineEnd(text, Math.max(r[0], r[1] - 1))
}

/** Writes value at path, creating missing parents; only that entry's lines change. */
function setIn(text: string, doc: Document, path: Path, value: unknown): string {
  if (path.length === 0) return stringify(value, WRITE)
  const at = locate(doc, path)
  if (at === null) {
    // A parent is missing (or empty): write it with this value inside.
    const last = path[path.length - 1]
    const wrapped = typeof last === 'number' ? [value] : { [last]: value }
    return setIn(text, doc, path.slice(0, -1), wrapped)
  }
  if (at.kind === 'map') {
    const pairText = stringify({ [at.key]: value }, WRITE)
    if (at.pair) {
      const key = range(at.pair.key)![0]
      const [from, to] = pairBlock(text, at.pair)
      const written = indentLines(pairText, column(text, key))
      // The first entry of a list item shares the dash's line: keep the `- `.
      if (startsLine(text, key)) return text.slice(0, from) + written + text.slice(to)
      return text.slice(0, key) + written.slice(column(text, key)) + text.slice(to)
    }
    if (at.map.flow || at.map.items.length === 0) return setIn(text, doc, path.slice(0, -1), { ...at.map.toJSON(), [at.key]: value })
    const end = collectionEnd(text, at.map)
    const indent = column(text, range(at.map.items[0].key)![0])
    return withNewline(text.slice(0, end)) + indentLines(pairText, indent) + text.slice(end)
  }
  const { seq, index } = at
  if (seq.flow || seq.items.length === 0) {
    const items = seq.toJSON() as unknown[]
    items[index] = value
    return setIn(text, doc, path.slice(0, -1), items)
  }
  const indent = lineIndent(text, range(seq.items[0])![0])
  const itemText = indentLines(stringify([value], WRITE), indent)
  if (index < seq.items.length) {
    const [from, to] = itemBlock(text, seq, index)
    return text.slice(0, from) + itemText + text.slice(to)
  }
  const end = itemBlock(text, seq, seq.items.length - 1)[1]
  return withNewline(text.slice(0, end)) + itemText + text.slice(end)
}

// --- Form operations -----------------------------------------------------------------

/** Sets a scalar at path. Empty values become YAML null (`key:`), like rendercv's sample. */
export function setScalar(text: string, path: Path, value: string, opts: { year?: boolean } = {}): string {
  const doc = parseCv(text)
  if (!doc) return text
  const node = doc.getIn(path, true)
  if (isScalar(node) && node.range) {
    const [start, end] = node.range
    const src = scalarSource(value, opts)
    if (start === end) {
      // Empty null scalar (`key:`): insert after the colon.
      return src === '' ? text : text.slice(0, start) + ' ' + src + text.slice(end)
    }
    // Clearing a value also drops the space before it, leaving `key:`.
    const from = src === '' && text[start - 1] === ' ' ? start - 1 : start
    return text.slice(0, from) + src + text.slice(end)
  }
  // Missing key (or a collection there): write the entry.
  if (value === '' && node === undefined) return text
  if (value === '') return setIn(text, doc, path, null)
  return setIn(text, doc, path, opts.year && /^\d{4}$/.test(value) ? Number(value) : value)
}

/** Replaces a list of strings (e.g. highlights). Lines edited in place when the count is unchanged. */
export function setStringList(text: string, path: Path, values: string[]): string {
  const doc = parseCv(text)
  if (!doc) return text
  const node = doc.getIn(path, true)
  if (isSeq(node) && node.items.length === values.length && node.items.every(isScalar)) {
    // Apply from the end so earlier ranges stay valid.
    let out = text
    for (let i = values.length - 1; i >= 0; i--) out = setScalar(out, [...path, i], values[i])
    return out
  }
  const clean = values.filter((v) => v.trim() !== '')
  if (clean.length === 0) return node === undefined ? text : setIn(text, doc, path, null)
  return setIn(text, doc, path, clean)
}

/** Appends item to the sequence at path (created when missing). */
export function addItem(text: string, path: Path, item: unknown): string {
  const doc = parseCv(text)
  if (!doc) return text
  const seq = doc.getIn(path, true)
  return setIn(text, doc, [...path, isSeq(seq) ? seq.items.length : 0], item)
}

/** Removes item index of the sequence at path; the last one leaves an empty list (`[]`). */
export function removeItem(text: string, path: Path, index: number): string {
  const doc = parseCv(text)
  if (!doc) return text
  const seq = doc.getIn(path, true)
  if (!isSeq(seq) || index < 0 || index >= seq.items.length) return text
  if (seq.flow || seq.items.length === 1) {
    const items = seq.toJSON() as unknown[]
    items.splice(index, 1)
    return setIn(text, doc, path, items)
  }
  const [from, to] = itemBlock(text, seq, index)
  return text.slice(0, from) + text.slice(to)
}

/** Moves item index of the sequence at path one place up or down; both items keep their text. */
export function moveItem(text: string, path: Path, index: number, delta: -1 | 1): string {
  const doc = parseCv(text)
  if (!doc) return text
  const seq = doc.getIn(path, true)
  const to = index + delta
  if (!isSeq(seq) || to < 0 || to >= seq.items.length) return text
  if (seq.flow) {
    const items = seq.toJSON() as unknown[]
    const [moved] = items.splice(index, 1)
    items.splice(to, 0, moved)
    return setIn(text, doc, path, items)
  }
  const [first, second] = delta === 1 ? [index, to] : [to, index]
  const [aFrom, aTo] = itemBlock(text, seq, first)
  const [bFrom, bTo] = itemBlock(text, seq, second)
  const a = text.slice(aFrom, aTo)
  const b = text.slice(bFrom, bTo)
  // The last item may lack a final newline: the swapped text keeps the file's ending.
  const swapped = b.endsWith('\n') ? b + a : b + '\n' + a.replace(/\n$/, '')
  return text.slice(0, aFrom) + swapped + text.slice(bTo)
}
