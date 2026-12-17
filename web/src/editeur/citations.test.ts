import { markdown, markdownLanguage } from '@codemirror/lang-markdown'
import { ensureSyntaxTree } from '@codemirror/language'
import { EditorSelection, EditorState } from '@codemirror/state'
import { describe, expect, it } from 'vitest'
import { sortirCitationVide } from './citations'

/** Applique Entrée (notre commande) ; « | » marque le curseur. Renvoie null si la commande ne s'applique pas. */
function entree(doc: string): string | null {
  const pos = doc.indexOf('|')
  const s = EditorState.create({
    doc: doc.replace('|', ''),
    selection: EditorSelection.cursor(pos),
    extensions: [markdown({ base: markdownLanguage })],
  })
  ensureSyntaxTree(s, s.doc.length, 5000)
  const spec = sortirCitationVide(s)
  if (!spec) return null
  const tr = s.update(spec)
  const t = tr.state.doc.toString()
  const p = tr.state.selection.main.head
  return t.slice(0, p) + '|' + t.slice(p)
}

describe('Entrée sur une ligne « > » vide : sortie de la citation', () => {
  it('retire seulement le « > » de la ligne, sans toucher au reste', () => {
    expect(entree('> texte\n> |\nsuite')).toBe('> texte\n\n|\nsuite')
    expect(entree('> texte\n>|')).toBe('> texte\n\n|')
    // Ligne précédente déjà vide : pas de deuxième ligne vide.
    expect(entree('> texte\n>\n> |')).toBe('> texte\n>\n|')
  })
  it('citation imbriquée : un niveau à la fois', () => {
    expect(entree('> > a\n> > |')).toBe('> > a\n>\n> |')
  })
  it('indentation conservée', () => {
    expect(entree('- liste\n  > a\n  > |')).toBe('- liste\n  > a\n\n  |')
  })
  it('ne s’applique pas ailleurs', () => {
    expect(entree('> texte|')).toBeNull()
    expect(entree('> |texte')).toBeNull()
    expect(entree('```\n> |\n```')).toBeNull()
    expect(entree('texte |')).toBeNull()
  })
})
