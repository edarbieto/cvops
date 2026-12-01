const FAMILY_LINE = /^\s*typography-font-family-[a-z-]+:(.*)$/gm
const QUOTED = /"([^"]+)"/g

/**
 * Font families a rendercv Typst document asks for, limited to the ones the engine ships.
 * The icon family is always included because every theme uses it.
 */
export function familiesIn(typst: string, available: Record<string, string[]>, iconFamily: string): string[] {
  const found = new Set<string>([iconFamily])
  for (const [, value] of typst.matchAll(FAMILY_LINE)) {
    for (const [, name] of value.matchAll(QUOTED)) {
      if (name in available) found.add(name)
    }
  }
  return [...found].sort()
}
