import { markdown, markdownLanguage } from '@codemirror/lang-markdown'
import { ensureSyntaxTree } from '@codemirror/language'
import { EditorSelection, EditorState, type Transaction } from '@codemirror/state'
import { describe, expect, it } from 'vitest'
import { commandeSuiteListe } from './listes'

/** Applique Entrée (notre commande) ; « | » marque le curseur. */
function entree(doc: string): string | null {
  const pos = doc.indexOf('|')
  const s = EditorState.create({
    doc: doc.replace('|', ''),
    selection: EditorSelection.cursor(pos),
    extensions: [markdown({ base: markdownLanguage })],
  })
  ensureSyntaxTree(s, s.doc.length, 5000)
  let tr: Transaction | null = null
  const ok = commandeSuiteListe({ state: s, dispatch: (t) => (tr = t) })
  if (!ok || !tr) return null
  const fin = (tr as Transaction).state
  const p = fin.selection.main.head
  const t = fin.doc.toString()
  return t.slice(0, p) + '|' + t.slice(p)
}

describe('Entrée dans une liste', () => {
  it('continue la liste sur un élément non vide', () => {
    expect(entree('- a|')).toBe('- a\n- |')
    expect(entree('- [ ] a|')).toBe('- [ ] a\n- [ ] |')
  })
  it('élément imbriqué vide : remonte d’un niveau, sans ligne d’espaces', () => {
    expect(entree('- [ ] tache\n    - [ ] sous\n    - [ ] |')).toBe('- [ ] tache\n    - [ ] sous\n- [ ] |')
    expect(entree('- a\n    - b\n    - |')).toBe('- a\n    - b\n- |')
  })
  it('élément vide au premier niveau : sort de la liste', () => {
    expect(entree('- a\n- |')).toBe('- a\n|')
    expect(entree('- a\n- b\n- |')).toBe('- a\n- b\n|')
  })
})
