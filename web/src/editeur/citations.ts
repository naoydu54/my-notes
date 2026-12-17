// Touche Entrée sur une ligne de citation vide (« > » seul) : on sort de la
// citation, comme sur un élément de liste vide. Seul le « > » de cette ligne
// (et ses espaces) est retiré ; aucun autre texte n'est touché. Une ligne vide
// est laissée après le texte de la citation pour que la suite n'en fasse plus
// partie.

import { syntaxTree } from '@codemirror/language'
import { EditorSelection, type EditorState, type TransactionSpec } from '@codemirror/state'
import type { Command } from '@codemirror/view'

/** Ligne de citation vide : indentation, marques « > » (une ou plusieurs), espaces. */
const CITATION_VIDE = /^([ \t]*(?:>[ \t]*)*?)>[ \t]*$/

/**
 * Transaction qui sort de la citation si le curseur (unique, sans sélection)
 * est au bout d'une ligne « > » vide ; null sinon. Citation imbriquée « > > » :
 * un seul niveau est retiré.
 */
export function sortirCitationVide(state: EditorState): TransactionSpec | null {
  const sel = state.selection
  if (sel.ranges.length !== 1 || !sel.main.empty) return null
  const pos = sel.main.head
  const ligne = state.doc.lineAt(pos)
  if (pos !== ligne.to) return null
  const m = CITATION_VIDE.exec(ligne.text)
  if (!m) return null
  // Pas dans un bloc de code (où « > » n'est que du texte).
  for (let n: ReturnType<ReturnType<typeof syntaxTree>['resolveInner']> | null = syntaxTree(state).resolveInner(pos, -1); n; n = n.parent) {
    if (n.name === 'FencedCode' || n.name === 'CodeBlock' || n.name === 'CodeText') return null
  }
  const avant = m[1] ?? ''
  // Niveau extérieur conservé (« > > » → « > ») ; sinon seule l'indentation reste.
  const nouveau = avant.includes('>') ? avant.trimEnd() + ' ' : avant
  // Si la ligne précédente porte du texte, une ligne vide (au niveau conservé)
  // les sépare : sans elle, le texte tapé ensuite serait rattaché à la
  // citation par « continuation paresseuse » de Markdown.
  const precedente = ligne.number > 1 ? state.doc.line(ligne.number - 1).text : ''
  const separation = /^[\s>]*$/.test(precedente) ? '' : avant.trimEnd() + '\n'
  const insert = separation + nouveau
  return {
    changes: { from: ligne.from, to: ligne.to, insert },
    selection: EditorSelection.cursor(ligne.from + insert.length),
    scrollIntoView: true,
    userEvent: 'input',
  }
}

/** Commande CodeMirror (touche Entrée). */
export const commandeSortirCitation: Command = (view) => {
  const spec = sortirCitationVide(view.state)
  if (!spec) return false
  view.dispatch(spec)
  return true
}
