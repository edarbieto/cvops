/**
 * Where a position sits in a block-style YAML document, read from indentation alone so
 * it works while the text is half typed and does not parse. Used by the schema-driven
 * suggestions; flow collections ({…}, […]) and block scalar text are not understood.
 */

/** A path segment: a mapping key, or ITEM for "any item of a list". */
export const ITEM = '[]'

type Line = {
  /** Columns of the "- " markers, left to right. */
  dashes: number[]
  key?: string
  keyCol?: number
  keyEnd?: number
  /** Text after "key:", trimmed, without a trailing comment. */
  value?: string
}

const QUOTED_KEY = /^(["'])(.*?)\1\s*:(?=\s|$)/
const PLAIN_KEY = /^([^\s#'"[\]{},&*!|>%@`-][^#]*?|-[^\s#][^#]*?)\s*:(?=\s|$)/

/** Parses one line; null for blank and comment lines. */
export function parseLine(text: string): Line | null {
  let col = text.length - text.trimStart().length
  let rest = text.slice(col)
  if (rest === '' || rest.startsWith('#')) return null
  const dashes: number[] = []
  while (rest === '-' || rest.startsWith('- ')) {
    dashes.push(col)
    const skip = rest.length - rest.slice(1).trimStart().length
    col += skip
    rest = rest.slice(skip)
  }
  const m = QUOTED_KEY.exec(rest) ?? PLAIN_KEY.exec(rest)
  if (!m) return { dashes }
  const key = m.length === 3 ? m[2] : m[1]
  const value = rest
    .slice(m[0].length)
    .replace(/\s+#.*$/, '')
    .trim()
  return { dashes, key, keyCol: col, keyEnd: col + m[0].length - 1, value }
}

/** The leftmost column a line claims: its first dash, or its key. */
function startCol(line: Line): number | undefined {
  return line.dashes[0] ?? line.keyCol
}

export type Level = {
  /** The key (or ITEM) that holds this level; '' for the document root. */
  segment: string
  /** Line and column of that key; for ITEM, of its dash. */
  line: number
  col: number
}

/**
 * The keys that lead to a key at `col` on line `lineIdx` (whose "- " markers are
 * `ownDashes`), outermost first.
 */
export function ancestors(lines: readonly string[], lineIdx: number, col: number, ownDashes: number[]): Level[] {
  const out: Level[] = []
  let k = col
  // Right after a list item, a key in the same column is the list's own key
  // (an unindented sequence: "key:\n- item").
  let afterDash = false
  for (let j = ownDashes.length - 1; j >= 0; j--) {
    if (ownDashes[j] < k) {
      out.push({ segment: ITEM, line: lineIdx, col: ownDashes[j] })
      k = ownDashes[j]
      afterDash = true
    }
  }
  for (let i = lineIdx - 1; i >= 0 && (k > 0 || afterDash); i--) {
    const line = parseLine(lines[i])
    if (!line) continue
    const start = startCol(line)
    if (start === undefined || start > k) continue
    if (line.key !== undefined && line.keyCol !== undefined && (line.keyCol < k || (line.keyCol === k && afterDash))) {
      out.push({ segment: line.key, line: i, col: line.keyCol })
      k = line.keyCol
      afterDash = false
    }
    for (let j = line.dashes.length - 1; j >= 0; j--) {
      if (line.dashes[j] < k) {
        out.push({ segment: ITEM, line: i, col: line.dashes[j] })
        k = line.dashes[j]
        afterDash = true
      }
    }
  }
  return out.reverse()
}

/**
 * The other keys of the mapping that holds a key at `col` on line `lineIdx`, with
 * their inline values.
 */
export function siblings(lines: readonly string[], lineIdx: number, col: number): Map<string, string> {
  const out = new Map<string, string>()
  const add = (line: Line) => {
    if (line.key !== undefined && line.keyCol === col) out.set(line.key, line.value ?? '')
  }
  // Up to the line that opens this mapping: a parent key, or the "- " of its item.
  for (let i = lineIdx - 1; i >= 0; i--) {
    const line = parseLine(lines[i])
    if (!line) continue
    const start = startCol(line)
    if (start === undefined || start > col) continue
    if (line.keyCol !== undefined && line.keyCol < col) break
    add(line)
    if (line.dashes.some((d) => d < col)) break
  }
  // Down to the end of the mapping: a line that starts left of it.
  for (let i = lineIdx + 1; i < lines.length; i++) {
    const line = parseLine(lines[i])
    if (!line) continue
    const start = startCol(line)
    if (start === undefined || start > col) continue
    if (start < col) break
    add(line)
  }
  return out
}

export type Position =
  | {
      kind: 'key'
      /** The keys around the cursor, outermost first. */
      path: Level[]
      col: number
      /** The key typed so far, and where it starts. */
      word: string
      from: number
      siblings: Map<string, string>
    }
  | {
      kind: 'value'
      path: Level[]
      col: number
      key: string
      word: string
      from: number
      siblings: Map<string, string>
    }

/**
 * What the cursor at column `ch` of line `lineIdx` is typing: a key, or the inline value
 * of a key. `lineStart` is the document offset of the line.
 */
export function positionAt(lines: readonly string[], lineIdx: number, ch: number, lineStart: number): Position | null {
  const text = lines[lineIdx]
  const before = text.slice(0, ch)
  let col = before.length - before.trimStart().length
  let rest = before.slice(col)
  const dashes: number[] = []
  while (rest.startsWith('- ')) {
    dashes.push(col)
    const skip = rest.length - rest.slice(1).trimStart().length
    col += skip
    rest = rest.slice(skip)
  }
  if (/^[\w-]*$/.test(rest)) {
    // Editing the middle of an existing "key: value" is not asking for a new key.
    if (text.slice(ch).trim() !== '') return null
    return {
      kind: 'key',
      path: ancestors(lines, lineIdx, col, dashes),
      col,
      word: rest,
      from: lineStart + col,
      siblings: siblings(lines, lineIdx, col),
    }
  }
  const line = parseLine(before)
  const value = /:\s+([\w.-]*)$/.exec(before)
  if (line?.key === undefined || line.keyCol === undefined || !value) return null
  // The cursor must be in the key's own value, not in a later "#" comment.
  if (before.slice(line.keyEnd! + 1).trim() !== value[1]) return null
  return {
    kind: 'value',
    path: ancestors(lines, lineIdx, line.keyCol, line.dashes),
    col: line.keyCol,
    key: line.key,
    word: value[1],
    from: lineStart + ch - value[1].length,
    siblings: siblings(lines, lineIdx, line.keyCol),
  }
}
