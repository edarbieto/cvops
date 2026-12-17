// The form's YAML edits: each changes the data as asked and leaves every other character
// of the text as it was (the browser never formats; the server does, on save).
//   node --test tests/
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { parse } from 'yaml'
import { addItem, moveItem, removeItem, setScalar, setStringList } from '../src/form/yamlEdit.ts'

// Odd layout on purpose: extra spaces, a line folded by hand, a comment, a flow list.
const CV = `# my CV
cv:
  name:   Ada Lovelace
  headline: Analyst
  photo:
  sections:
    summary:
      - Wrote the first program,
        folded by hand.
    experience:
      - company: Analytical Engines
        position: Programmer
        highlights:
          - Notes on the engine
          - Bernoulli numbers
      - company: Royal Society   # kept
        position: Correspondent
design:
  bold_keywords: [ "Python", "SQL" ]
`
const UNTOUCHED = ['# my CV\n', '  name:   Ada Lovelace\n', '      - Wrote the first program,\n        folded by hand.\n', '# kept', '[ "Python", "SQL" ]']

function keepsTheRest(out: string, except: string[] = []) {
  for (const piece of UNTOUCHED) if (!except.includes(piece)) assert.ok(out.includes(piece), `lost ${JSON.stringify(piece)}:\n${out}`)
}
const data = (text: string) => parse(text) as { cv: Record<string, any>; design: Record<string, any> }

test('setScalar replaces only the value', () => {
  const out = setScalar(CV, ['cv', 'headline'], 'Mathematician')
  assert.equal(out, CV.replace('headline: Analyst', 'headline: Mathematician'))
})

test('setScalar fills an empty value and clears one back to `key:`', () => {
  const filled = setScalar(CV, ['cv', 'photo'], 'ada.jpg')
  assert.equal(filled, CV.replace('  photo:\n', '  photo: ada.jpg\n'))
  assert.equal(setScalar(filled, ['cv', 'photo'], ''), CV)
})

test('setScalar adds a missing key at the end of its map', () => {
  const out = setScalar(CV, ['cv', 'email'], 'ada@example.com')
  assert.equal(data(out).cv.email, 'ada@example.com')
  assert.ok(out.includes('        folded by hand.\n'))
  assert.ok(out.includes('        position: Correspondent\n  email: ada@example.com\ndesign:'), out)
  keepsTheRest(out)
})

test('setScalar adds a key to a list item and creates missing parents', () => {
  const dated = setScalar(CV, ['cv', 'sections', 'experience', 1, 'start_date'], '1843', { year: true })
  assert.equal(data(dated).cv.sections.experience[1].start_date, 1843)
  assert.ok(dated.includes('        position: Correspondent\n        start_date: 1843\n'), dated)
  keepsTheRest(dated)

  const nested = setScalar(CV, ['cv', 'sections', 'education', 0, 'institution'], 'Home')
  assert.deepEqual(data(nested).cv.sections.education, [{ institution: 'Home' }])
  keepsTheRest(nested)
})

test('setScalar on the first entry of a list item keeps its dash', () => {
  const out = setScalar(CV, ['cv', 'sections', 'experience', 0, 'company'], 'Babbage & Co')
  assert.equal(out, CV.replace('company: Analytical Engines', 'company: Babbage & Co'))
})

test('setStringList edits lines in place, or rewrites only that list', () => {
  const same = setStringList(CV, ['cv', 'sections', 'experience', 0, 'highlights'], ['Notes', 'Bernoulli numbers'])
  assert.equal(same, CV.replace('- Notes on the engine', '- Notes'))

  const longer = setStringList(CV, ['cv', 'sections', 'experience', 0, 'highlights'], ['A', 'B', '', 'C'])
  assert.deepEqual(data(longer).cv.sections.experience[0].highlights, ['A', 'B', 'C'])
  assert.ok(longer.includes('        highlights:\n          - A\n          - B\n          - C\n      - company: Royal'), longer)
  keepsTheRest(longer)

  const cleared = setStringList(CV, ['cv', 'sections', 'experience', 0, 'highlights'], [''])
  assert.equal(data(cleared).cv.sections.experience[0].highlights, null)
  keepsTheRest(cleared)
})

test('addItem appends after the last item, in the list layout', () => {
  const out = addItem(CV, ['cv', 'sections', 'experience'], { company: 'New', position: 'Lead' })
  assert.deepEqual(data(out).cv.sections.experience[2], { company: 'New', position: 'Lead' })
  assert.ok(out.endsWith('        position: Correspondent\n      - company: New\n        position: Lead\ndesign:\n  bold_keywords: [ "Python", "SQL" ]\n'), out)
  keepsTheRest(out)

  const created = addItem(CV, ['cv', 'sections', 'projects'], { name: 'Notes' })
  assert.deepEqual(data(created).cv.sections.projects, [{ name: 'Notes' }])
  keepsTheRest(created)
})

test('removeItem deletes only that item; the last one leaves []', () => {
  const out = removeItem(CV, ['cv', 'sections', 'experience'], 0)
  assert.equal(data(out).cv.sections.experience.length, 1)
  assert.ok(!out.includes('Analytical Engines'))
  keepsTheRest(out)
  const empty = removeItem(out, ['cv', 'sections', 'experience'], 0)
  assert.deepEqual(data(empty).cv.sections.experience, [])
  keepsTheRest(empty, ['# kept'])
})

test('moveItem swaps two items with their text as is', () => {
  const out = moveItem(CV, ['cv', 'sections', 'experience'], 1, -1)
  assert.deepEqual(
    data(out).cv.sections.experience.map((e: { company: string }) => e.company),
    ['Royal Society', 'Analytical Engines'],
  )
  assert.ok(out.includes('      - company: Royal Society   # kept\n        position: Correspondent\n      - company: Analytical Engines\n'), out)
  assert.equal(moveItem(out, ['cv', 'sections', 'experience'], 0, 1), CV)
  keepsTheRest(out)
})

test('moveItem at the end of a file without a final newline', () => {
  const text = 'items:\n  - a\n  - b'
  assert.equal(moveItem(text, ['items'], 1, -1), 'items:\n  - b\n  - a')
})

test('flow lists are rewritten only themselves', () => {
  const out = removeItem(CV, ['design', 'bold_keywords'], 0)
  assert.deepEqual(data(out).design.bold_keywords, ['SQL'])
  keepsTheRest(out, ['[ "Python", "SQL" ]'])
})

test('text with syntax errors is left as is', () => {
  const broken = 'cv:\n  name: [unclosed\n'
  assert.equal(setScalar(broken, ['cv', 'name'], 'x'), broken)
})
