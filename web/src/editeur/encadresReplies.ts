// Encadrés repliés (« > [!note]- Titre ») dans l'éditeur : tant que le curseur
// n'est pas dans l'encadré, seule sa ligne de titre est affichée, suivie d'un
// bouton « ▸ » qui le déplie (le curseur y entre). Uniquement des
// DÉCORATIONS : le texte n'est jamais modifié. Le remplacement couvre
// plusieurs lignes : il vient donc d'un StateField (règle de CodeMirror).

import { StateField, type EditorState, type Extension, type Range, type Text } from '@codemirror/state'
import { Decoration, type DecorationSet, EditorView, WidgetType } from '@codemirror/view'
import { t as trad } from '../i18n'
import { lireEnteteCallout } from '../lecture/callouts'

export interface EncadreReplie {
  /** Début de la ligne de titre. */
  debut: number
  /** Fin de la ligne de titre (début de la partie masquée). */
  finTitre: number
  /** Fin de la dernière ligne de l'encadré. */
  fin: number
}

/** Profondeur de citation (« > > » = 2) et reste de la ligne. */
function citation(texte: string): { profondeur: number; reste: string } {
  const m = /^(?:[ \t]{0,3}>[ \t]?)+/.exec(texte)
  if (!m) return { profondeur: 0, reste: texte }
  return { profondeur: (m[0].match(/>/g) ?? []).length, reste: texte.slice(m[0].length) }
}

/** Encadrés repliés (« [!type]- ») ayant au moins une ligne de contenu, hors blocs de code. */
export function encadresReplies(doc: Text): EncadreReplie[] {
  const res: EncadreReplie[] = []
  let cloture: string | null = null
  let precedente = 0 // profondeur de citation de la ligne précédente
  for (let n = 1; n <= doc.lines; n++) {
    const l = doc.line(n)
    const barriere = /^[ \t]*(`{3,}|~{3,})/.exec(l.text)
    if (cloture !== null) {
      if (barriere && barriere[1]![0] === cloture[0] && barriere[1]!.length >= cloture.length && l.text.trim() === barriere[1]) cloture = null
      precedente = 0
      continue
    }
    if (barriere) {
      cloture = barriere[1]!
      precedente = 0
      continue
    }
    const { profondeur, reste } = citation(l.text)
    const debutCitation = profondeur > precedente
    precedente = profondeur
    if (profondeur === 0 || !debutCitation) continue
    const entete = lireEnteteCallout(reste)
    if (!entete || entete.repli !== '-') continue
    // Contenu : lignes suivantes de profondeur ≥ celle de l'encadré.
    let derniere = n
    while (derniere < doc.lines && citation(doc.line(derniere + 1).text).profondeur >= profondeur) derniere++
    if (derniere > n) res.push({ debut: l.from, finTitre: l.to, fin: doc.line(derniere).to })
  }
  return res
}

class BoutonDeplier extends WidgetType {
  constructor(readonly pos: number) {
    super()
  }
  eq(o: BoutonDeplier) {
    return o.pos === this.pos
  }
  toDOM(view: EditorView) {
    const b = document.createElement('span')
    b.className = 'cm-callout-replie'
    b.textContent = ' ▸'
    b.setAttribute('role', 'button')
    b.setAttribute('aria-label', trad('editeur.deplierEncadre'))
    b.title = trad('editeur.deplierEncadre')
    b.addEventListener('mousedown', (e) => {
      e.preventDefault()
      view.dispatch({ selection: { anchor: Math.min(this.pos, view.state.doc.length) }, scrollIntoView: true })
      view.focus()
    })
    return b
  }
  ignoreEvent() {
    return true
  }
}

/** Décorations : encadrés repliés hors de la sélection (fonction pure). */
export function decorationsReplies(state: EditorState, liste: readonly EncadreReplie[], focus = true): DecorationSet {
  const r: Range<Decoration>[] = []
  for (const e of liste) {
    const touche = focus && state.selection.ranges.some((s) => s.from <= e.fin && s.to >= e.debut)
    if (touche || e.fin > state.doc.length) continue
    r.push(Decoration.replace({ widget: new BoutonDeplier(e.finTitre + 1) }).range(e.finTitre, e.fin))
  }
  return Decoration.set(r, true)
}

const champReplies = StateField.define<{ liste: EncadreReplie[]; deco: DecorationSet }>({
  create(state) {
    const liste = encadresReplies(state.doc)
    return { liste, deco: decorationsReplies(state, liste) }
  },
  update(v, tr) {
    if (!tr.docChanged && !tr.selection) return v
    const liste = tr.docChanged ? encadresReplies(tr.state.doc) : v.liste
    if (liste.length === 0 && v.liste.length === 0) return v
    return { liste, deco: decorationsReplies(tr.state, liste) }
  },
  provide: (f) => EditorView.decorations.from(f, (v) => v.deco),
})

const themeReplies = EditorView.theme({
  '.cm-callout-replie': {
    cursor: 'pointer',
    color: 'rgb(var(--co, 120 120 120))',
    padding: '0 0.4em',
    touchAction: 'manipulation',
  },
})

/** Extension : encadrés repliés affichés repliés. */
export function encadresRepliesEditeur(): Extension {
  return [champReplies, themeReplies]
}
