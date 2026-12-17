// Commentaires Obsidian « %% … %% » dans l'éditeur : affichés atténués (style
// commentaire), par une simple DÉCORATION (le texte n'est jamais modifié).
// Même repérage que la vue lecture et le serveur : définition commune dans
// ../commentaires.ts (code d'abord, comme le lit la vue lecture ; puis
// « %% … %% » hors code, même sur plusieurs lignes ; non refermé : jusqu'à la
// fin de la note ; frontmatter non concerné).

import { StateField, type EditorState, type Extension, type Range } from '@codemirror/state'
import { Decoration, type DecorationSet, EditorView } from '@codemirror/view'
import { zonesCommentaires, type Zone } from '../commentaires'

export { zonesCode, zonesCommentaires, type Zone } from '../commentaires'

/** Vrai si [from, to) touche un commentaire. */
export const dansCommentaire = (zones: readonly Zone[], from: number, to: number) =>
  zones.some(([a, b]) => from < b && to > a)

const marqueCommentaire = Decoration.mark({ class: 'cm-commentaire' })

function decorations(state: EditorState, zones: readonly Zone[]): DecorationSet {
  const max = state.doc.length
  const r: Range<Decoration>[] = []
  for (const [a, b] of zones) if (a < Math.min(b, max)) r.push(marqueCommentaire.range(a, Math.min(b, max)))
  return Decoration.set(r, true)
}

/** Zones des commentaires du document (recalculées à chaque modification). */
export const champCommentaires = StateField.define<{ zones: readonly Zone[]; deco: DecorationSet }>({
  create(state) {
    const zones = zonesCommentaires(state.doc.toString())
    return { zones, deco: decorations(state, zones) }
  },
  update(v, tr) {
    if (!tr.docChanged) return v
    const zones = zonesCommentaires(tr.state.doc.toString())
    return { zones, deco: decorations(tr.state, zones) }
  },
  provide: (f) => EditorView.decorations.from(f, (v) => v.deco),
})

const themeCommentaires = EditorView.theme({
  '.cm-commentaire, .cm-commentaire *': { color: 'var(--discret) !important', fontStyle: 'italic' },
  '.cm-commentaire': { opacity: '0.75' },
})

/** Extension : commentaires atténués. */
export function commentairesEditeur(): Extension {
  return [champCommentaires, themeCommentaires]
}
