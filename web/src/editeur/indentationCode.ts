// Blocs de code de l'éditeur : un « } », « ] » ou « ) » tapé seul en début de
// ligne (après l'indentation) est ramené à l'indentation de la ligne qui
// porte le symbole ouvrant correspondant, comme dans un éditeur de code. Seule
// l'indentation de la ligne tapée change, au moment de la frappe.

import { indentUnit } from '@codemirror/language'
import { EditorSelection, type EditorState, type Extension, type TransactionSpec } from '@codemirror/state'
import { EditorView } from '@codemirror/view'

const OUVRANTS: Readonly<Record<string, string>> = { '}': '{', ']': '[', ')': '(' }

/** Ligne (numéro) d'ouverture du bloc de code délimité qui contient la ligne n, ou null. */
function debutBlocCode(state: EditorState, n: number): number | null {
  let ouvert: { ligne: number; cloture: string } | null = null
  for (let i = 1; i < n; i++) {
    const texte = state.doc.line(i).text
    const b = /^[ \t]*(`{3,}|~{3,})(.*)$/.exec(texte)
    if (!b) continue
    const marque = b[1]!
    if (ouvert === null) {
      if (!(marque[0] === '`' && (b[2] ?? '').includes('`'))) ouvert = { ligne: i, cloture: marque }
    } else if (marque[0] === ouvert.cloture[0] && marque.length >= ouvert.cloture.length && (b[2] ?? '').trim() === '') {
      ouvert = null
    }
  }
  return ouvert?.ligne ?? null
}

/**
 * Transaction qui insère `car` (« } », « ] » ou « ) ») en `pos` en ajustant
 * l'indentation de la ligne, ou null si rien de particulier n'est à faire
 * (hors bloc de code, texte avant le curseur, indentation déjà juste).
 */
export function inserterFermante(state: EditorState, pos: number, car: string): TransactionSpec | null {
  const ouvrant = OUVRANTS[car]
  if (!ouvrant) return null
  const ligne = state.doc.lineAt(pos)
  const avant = state.doc.sliceString(ligne.from, pos)
  if (avant === '' || !/^[ \t]+$/.test(avant)) return null
  // Le symbole fermant déjà présent (fermeture automatique) : on le laisse « sauter ».
  if (state.doc.sliceString(pos, pos + 1) === car) return null
  const debut = debutBlocCode(state, ligne.number)
  if (debut === null) return null
  // Symbole ouvrant correspondant, en remontant jusqu'au début du bloc.
  let profondeur = 1
  let cible: string | null = null
  for (let n = ligne.number - 1; n > debut && cible === null; n--) {
    const texte = state.doc.line(n).text
    for (let i = texte.length - 1; i >= 0; i--) {
      const c = texte[i]
      if (c === car) profondeur++
      else if (c === ouvrant && --profondeur === 0) {
        cible = /^[ \t]*/.exec(texte)![0]
        break
      }
    }
  }
  if (cible === null) {
    // Pas d'ouvrant trouvé : un niveau d'indentation de moins.
    const unite = state.facet(indentUnit)
    cible = avant.endsWith('\t') ? avant.slice(0, -1) : avant.slice(0, Math.max(0, avant.length - Math.min(unite.length, avant.length)))
  }
  if (cible === avant) return null
  const insert = cible + car
  return {
    changes: { from: ligne.from, to: pos, insert },
    selection: EditorSelection.cursor(ligne.from + insert.length),
    userEvent: 'input.type',
  }
}

/** Extension : désindentation automatique des symboles fermants dans les blocs de code. */
export function indentationCode(): Extension {
  return EditorView.inputHandler.of((view, from, to, texte) => {
    if (from !== to || texte.length !== 1 || !(texte in OUVRANTS) || view.state.selection.ranges.length !== 1) return false
    const spec = inserterFermante(view.state, from, texte)
    if (!spec) return false
    view.dispatch(spec)
    return true
  })
}
