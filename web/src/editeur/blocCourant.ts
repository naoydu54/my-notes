// Bloc Markdown sous le curseur (texte enrichi ouvert sans sélection) : le
// paragraphe, la liste entière, la citation ou le titre où se trouve le curseur.
// Lecture seule de l'arbre syntaxique : aucun changement du texte.

import { ensureSyntaxTree, syntaxTree } from '@codemirror/language'
import type { EditorState } from '@codemirror/state'

/** Blocs repris par le texte enrichi (ceux qu'il sait rendre et reconvertir). */
const BLOCS = new Set([
  'Paragraph',
  'BulletList',
  'OrderedList',
  'Blockquote',
  'ATXHeading1',
  'ATXHeading2',
  'ATXHeading3',
  'ATXHeading4',
  'ATXHeading5',
  'ATXHeading6',
  'SetextHeading1',
  'SetextHeading2',
])

/**
 * Plage du bloc de premier niveau qui contient `pos`, ou null (ligne vide, bloc
 * de code, tableau, frontmatter… : le texte enrichi insère alors au curseur).
 */
export function blocAuCurseur(state: EditorState, pos: number): { from: number; to: number } | null {
  // Frontmatter YAML (lu par le parseur comme un titre souligné) : jamais repris.
  if (/^---\r?\n/.test(state.sliceDoc(0, 5))) {
    for (let i = 2; i <= state.doc.lines; i++) {
      const l = state.doc.line(i)
      if (l.text === '---' || l.text === '...') {
        if (pos <= l.to) return null
        break
      }
    }
  }
  const arbre = ensureSyntaxTree(state, state.doc.length, 200) ?? syntaxTree(state)
  for (let n = arbre.topNode.firstChild; n; n = n.nextSibling) {
    if (n.from > pos) break
    if (pos > n.to) continue
    if (!BLOCS.has(n.name)) return null
    // Encadré façon Obsidian (« > [!note] ») : sa syntaxe ne survivrait pas au texte enrichi.
    if (n.name === 'Blockquote' && /^\s*>\s*\[!/.test(state.doc.lineAt(n.from).text)) return null
    // Fin du bloc sans le saut de ligne final éventuel.
    let to = n.to
    while (to > n.from && state.sliceDoc(to - 1, to) === '\n') to--
    if (to <= n.from) return null
    return { from: n.from, to }
  }
  return null
}
