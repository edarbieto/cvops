/**
 * Edits CV YAML text through the `yaml` document model (ADR-006).
 *
 * Scalar changes replace only the value's own characters, so the rest of the file —
 * comments, quoting, odd indentation — stays byte for byte. Structural changes (adding or
 * removing entries) re-serialize the document: comments survive, but unusual formatting
 * elsewhere may be normalized.
 */
import { isMap, isScalar, isSeq, parseDocument, stringify, type Document } from 'yaml'

export type Path = (string | number)[]

/** Same notation as engine diagnostics: cv.sections.experience[0].start_date */
export function pathKey(path: Path): string {
  return path.reduce<string>((acc, p) => (typeof p === 'number' ? `${acc}[${p}]` : acc ? `${acc}.${p}` : p), '')
}

export function parseCv(text: string): Document | null {
  const doc = parseDocument(text)
  return doc.errors.length > 0 ? null : doc
}

/**
 * The canonical layout of CV YAML: what the form writes. Applied when content enters the
 * editor and before saving a version, so a draft edited back to its version's content
 * compares equal byte for byte. Text with syntax errors is returned unchanged.
 */
export function formatYaml(text: string): string {
  const doc = parseDocument(text)
  return doc.errors.length > 0 ? text : doc.toString({ lineWidth: 0 })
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

/** YAML for one scalar value on a single line. Dates like 2024 stay numbers. */
export function scalarSource(value: string, opts: { year?: boolean } = {}): string {
  if (value === '') return ''
  if (opts.year && /^\d{4}$/.test(value)) return value
  const single = stringify(value, { lineWidth: 0, defaultStringType: value.includes('\n') ? 'QUOTE_DOUBLE' : 'PLAIN' })
  return single.trimEnd()
}

/** Sets a scalar at path. Empty values become YAML null (`key:`), like rendercv's sample. */
export function setScalar(text: string, path: Path, value: string, opts: { year?: boolean } = {}): string {
  const doc = parseCv(text)
  if (!doc) return text
  const node = doc.getIn(path, true)
  if (isScalar(node) && node.range && !isMap(node) && !isSeq(node)) {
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
  // Missing key (or a non-scalar there): structural change.
  if (value === '') return text
  doc.setIn(path, opts.year && /^\d{4}$/.test(value) ? Number(value) : value)
  return doc.toString({ lineWidth: 0 })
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
  if (clean.length === 0) {
    if (node === undefined) return text
    doc.setIn(path, null)
  } else {
    doc.setIn(path, clean)
  }
  return doc.toString({ lineWidth: 0 })
}

/** Structural list edits on a sequence at path. */
export function addItem(text: string, path: Path, item: unknown): string {
  const doc = parseCv(text)
  if (!doc) return text
  const seq = doc.getIn(path, true)
  if (isSeq(seq)) seq.add(doc.createNode(item))
  else doc.setIn(path, [item])
  return doc.toString({ lineWidth: 0 })
}

export function removeItem(text: string, path: Path, index: number): string {
  const doc = parseCv(text)
  if (!doc) return text
  doc.deleteIn([...path, index])
  return doc.toString({ lineWidth: 0 })
}

export function moveItem(text: string, path: Path, index: number, delta: -1 | 1): string {
  const doc = parseCv(text)
  if (!doc) return text
  const seq = doc.getIn(path, true)
  const to = index + delta
  if (!isSeq(seq) || to < 0 || to >= seq.items.length) return text
  const [item] = seq.items.splice(index, 1)
  seq.items.splice(to, 0, item)
  return doc.toString({ lineWidth: 0 })
}
