// Liens [[…]] vers une note inexistante : distingués pendant l'édition
// (atténués, soulignés en tirets), comme dans la vue lecture. Simple
// DÉCORATION : le texte n'est jamais modifié. Les cibles sont résolues par
// lot par le serveur (même résolution que la lecture), avec un cache.

import { syntaxTree } from '@codemirror/language'
import { StateEffect, StateField, type EditorState, type Extension, type Range, type Text } from '@codemirror/state'
import { Decoration, type DecorationSet, EditorView, ViewPlugin, type ViewUpdate } from '@codemirror/view'
import { t as trad } from '../i18n'
import { decouperLien } from '../liens'
import { liensWikiDeLigne } from './apercu'
import { facetteServices } from './blocs'

/** Nombre maximal de cibles distinctes résolues par note (notes géantes). */
const MAX_CIBLES = 1000

/** Cibles des liens wiki (hors intégrations `![[…]]` et hors blocs de code délimités). */
export function ciblesLiensWiki(doc: Text, max = MAX_CIBLES): string[] {
  const res = new Set<string>()
  let cloture: string | null = null
  for (const iter = doc.iterLines(); !iter.next().done; ) {
    const texte = iter.value
    const barriere = /^[ \t]*(`{3,}|~{3,})/.exec(texte)
    if (cloture !== null) {
      if (barriere && barriere[1]![0] === cloture[0] && barriere[1]!.length >= cloture.length && texte.trim() === barriere[1]) cloture = null
      continue
    }
    if (barriere) {
      cloture = barriere[1]!
      continue
    }
    if (!texte.includes('[[')) continue
    for (const l of liensWikiDeLigne(texte, 0)) {
      if (l.integration) continue
      const cible = decouperLien(l.interieur).cible
      if (cible !== '') res.add(cible)
      if (res.size >= max) return [...res]
    }
  }
  return [...res]
}

const effetResolutions = StateEffect.define<ReadonlyMap<string, string | null>>()

/** Résolutions connues : cible → chemin, ou null (note inexistante). */
export const champResolutionsLiens = StateField.define<ReadonlyMap<string, string | null>>({
  create: () => new Map(),
  update(v, tr) {
    let res = v
    for (const ef of tr.effects) if (ef.is(effetResolutions)) res = new Map([...res, ...ef.value])
    return res
  },
})

/** Vrai si la position est dans du code (où « [[ » n'est que du texte). */
function dansCode(state: EditorState, pos: number): boolean {
  for (let n: ReturnType<ReturnType<typeof syntaxTree>['resolveInner']> | null = syntaxTree(state).resolveInner(pos, 1); n; n = n.parent) {
    if (n.name === 'InlineCode' || n.name === 'FencedCode' || n.name === 'CodeBlock' || n.name === 'CodeText') return true
  }
  return false
}


/** Décorations des liens absents dans les zones données (fonction pure). */
export function decorationsLiensAbsents(
  state: EditorState,
  zones: readonly { from: number; to: number }[] = [{ from: 0, to: state.doc.length }],
): DecorationSet {
  const resolutions = state.field(champResolutionsLiens, false)
  if (!resolutions || resolutions.size === 0) return Decoration.none
  const marqueAbsent = Decoration.mark({ class: 'cm-lien-absent', attributes: { title: trad('lecture.noteIntrouvableCreer') } })
  const r: Range<Decoration>[] = []
  const vues = new Set<number>()
  for (const zone of zones) {
    for (let pos = zone.from; pos <= zone.to; ) {
      const l = state.doc.lineAt(pos)
      pos = l.to + 1
      if (vues.has(l.number) || !l.text.includes('[[')) continue
      vues.add(l.number)
      for (const lien of liensWikiDeLigne(l.text, l.from)) {
        if (lien.integration) continue
        const cible = decouperLien(lien.interieur).cible
        if (cible === '' || resolutions.get(cible) !== null) continue
        if (dansCode(state, lien.from)) continue
        r.push(marqueAbsent.range(lien.from, lien.to))
      }
    }
  }
  return Decoration.set(r, true)
}

const affichage = ViewPlugin.fromClass(
  class {
    decorations: DecorationSet
    constructor(view: EditorView) {
      this.decorations = decorationsLiensAbsents(view.state, view.visibleRanges)
    }
    update(u: ViewUpdate) {
      if (
        u.docChanged ||
        u.viewportChanged ||
        u.startState.field(champResolutionsLiens) !== u.state.field(champResolutionsLiens) ||
        syntaxTree(u.startState) !== syntaxTree(u.state)
      ) {
        this.decorations = decorationsLiensAbsents(u.state, u.view.visibleRanges)
      }
    }
  },
  { decorations: (v) => v.decorations },
)

/**
 * Résolution par lot, différée pendant la frappe. Au retour dans l'éditeur
 * (focus), les cibles introuvables sont vérifiées de nouveau : la note a pu
 * être créée entre-temps.
 */
const resolveur = ViewPlugin.fromClass(
  class {
    minuteur: ReturnType<typeof setTimeout> | null = null
    enCours = new Set<string>()
    detruit = false
    constructor(view: EditorView) {
      this.planifier(view, 0, false)
    }
    update(u: ViewUpdate) {
      if (u.docChanged) this.planifier(u.view, 400, false)
      else if (u.focusChanged && u.view.hasFocus) this.planifier(u.view, 0, true)
    }
    planifier(view: EditorView, delai: number, absentes: boolean) {
      if (this.minuteur) clearTimeout(this.minuteur)
      this.minuteur = setTimeout(() => this.lancer(view, absentes), delai)
    }
    lancer(view: EditorView, absentes: boolean) {
      this.minuteur = null
      const services = view.state.facet(facetteServices)
      if (!services || this.detruit) return
      const connues = view.state.field(champResolutionsLiens)
      const cibles = ciblesLiensWiki(view.state.doc).filter(
        (c) => !this.enCours.has(c) && (!connues.has(c) || (absentes && connues.get(c) === null)),
      )
      if (cibles.length === 0) return
      for (const c of cibles) this.enCours.add(c)
      services
        .resoudre(cibles, services.depuis)
        .then((r) => {
          if (this.detruit) return
          const res = new Map<string, string | null>()
          for (const c of cibles) res.set(c, r.get(c) ?? null)
          view.dispatch({ effects: effetResolutions.of(res) })
        })
        .catch(() => {
          // Serveur injoignable : nouvel essai à la prochaine modification.
        })
        .finally(() => {
          for (const c of cibles) this.enCours.delete(c)
        })
    }
    destroy() {
      this.detruit = true
      if (this.minuteur) clearTimeout(this.minuteur)
    }
  },
)

const themeLiensAbsents = EditorView.theme({
  // Les liens internes portent leur propre couleur et leur propre
  // soulignement (.cm-lien, .cm-lien-interne) : il faut viser chaque niveau,
  // sinon le lien absent reste identique aux autres.
  '.cm-lien-absent, .cm-lien-absent .cm-lien-interne, .cm-lien-absent .cm-lien, .cm-lien-interne:has(> .cm-lien-absent), .cm-lien-interne:has(> .cm-lien-absent) .cm-lien':
    {
      color: 'var(--discret)',
      textDecorationStyle: 'dashed',
    },
})

/** Extension : à ajouter APRÈS blocsApercu (qui fournit les services). */
export function liensAbsents(): Extension {
  return [champResolutionsLiens, affichage, resolveur, themeLiensAbsents]
}

export { effetResolutions as effetResolutionsLiens }
