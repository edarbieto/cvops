import { HighlightStyle, syntaxHighlighting } from '@codemirror/language'
import { tags as t } from '@lezer/highlight'

/** Monochrome YAML highlighting (Ink): keys and punctuation muted, values in the text colour. */
export const inkHighlighting = syntaxHighlighting(
  HighlightStyle.define([
    { tag: [t.propertyName, t.definition(t.propertyName)], color: 'var(--fg-muted)' },
    { tag: [t.comment, t.meta], color: 'var(--fg-muted)', fontStyle: 'italic' },
    { tag: [t.punctuation, t.separator, t.bracket, t.squareBracket, t.brace], color: 'var(--fg-muted)' },
    { tag: [t.string, t.content, t.special(t.string)], color: 'var(--fg)' },
    { tag: [t.number, t.bool, t.null, t.atom, t.keyword], color: 'var(--fg)', fontWeight: '500' },
    { tag: [t.labelName, t.typeName], color: 'var(--fg-muted)' },
    { tag: t.invalid, color: 'var(--danger)' },
  ]),
)
