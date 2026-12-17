// Blocs d'aperçu dans l'éditeur : images, dessins et PDF intégrés, et tableau
// des propriétés (frontmatter). Uniquement des DÉCORATIONS : le document n'est
// jamais modifié. Les décorations « bloc » et celles qui couvrent plusieurs
// lignes doivent venir d'un StateField (règle de CodeMirror), d'où ce module
// séparé de apercu.ts.
//
// Sécurité : tout est construit avec l'API DOM (textContent, attributs) ; les
// images (SVG compris) passent par <img>, qui n'exécute aucun script.

import { Facet, Prec, StateEffect, StateField, type EditorState, type Extension, type Range } from '@codemirror/state'
import {
  Decoration,
  type DecorationSet,
  EditorView,
  keymap,
  ViewPlugin,
  type ViewUpdate,
  WidgetType,
} from '@codemirror/view'
import { genreIntegration, nomAffiche } from '../liens'
import { t as trad } from '../i18n'
import { estDessinVide } from '../dessin/scene'
import {
  integrationsDuDocument,
  morceauxValeur,
  planDesBlocs,
  proprietesDuDocument,
  type Bloc,
  type ElementBloc,
  type LigneIntegrations,
  type ProprieteAffichee,
  type ProprietesDocument,
} from './detection'

// --- Services (fournis par l'éditeur ; remplaçables dans les tests) ---------------------

export interface ServicesBlocs {
  /** Note éditée (point de départ de la résolution des liens). */
  depuis: string
  resoudre: (cibles: string[], depuis: string) => Promise<ReadonlyMap<string, string | null>>
  urlBrut: (chemin: string) => string
  /** Aperçu PNG d'un dessin (adresse blob:) ; absent = encart « Dessin : … ». */
  apercuDessin?: (chemin: string) => Promise<{ url: string; largeur: number }>
  /** Ouvre la cible d'un lien `[[…]]` (intérieur brut). */
  ouvrir: (interieur: string) => void
}

export const facetteServices = Facet.define<ServicesBlocs, ServicesBlocs | null>({ combine: (v) => v[0] ?? null })

/** Tailles naturelles des images déjà chargées : hauteur réservée aux affichages suivants. */
const TAILLES = new Map<string, { l: number; h: number }>()
const LARGEUR_TEXTE = 736 // 48rem - marges : largeur maximale du texte

function hauteurEstimee(e: ElementBloc): number {
  if (e.chemin === null || e.genre === 'pdf') return 36
  const t = TAILLES.get(e.chemin)
  if (!t || t.l <= 0) return 200
  const l = Math.min(e.largeur ?? t.l, LARGEUR_TEXTE)
  return Math.round((t.h * l) / t.l) + 8
}

// --- Éléments graphiques ------------------------------------------------------------------

/** Place le curseur à la fin de la ligne du bloc (la syntaxe réapparaît). */
function editerLigne(view: EditorView, dom: HTMLElement) {
  const pos = view.posAtDOM(dom)
  const ligne = view.state.doc.lineAt(Math.min(pos, view.state.doc.length))
  view.dispatch({ selection: { anchor: ligne.to } })
  view.focus()
}

function encart(classe: string, texte: string): HTMLElement {
  const s = document.createElement('span')
  s.className = classe
  s.textContent = texte
  return s
}

class WidgetIntegrations extends WidgetType {
  readonly cle: string
  constructor(
    readonly elements: readonly ElementBloc[],
    readonly services: ServicesBlocs,
  ) {
    super()
    this.cle = JSON.stringify(elements)
  }
  eq(o: WidgetIntegrations) {
    return o.cle === this.cle
  }
  get estimatedHeight() {
    return this.elements.reduce((s, e) => s + hauteurEstimee(e), 0)
  }
  toDOM(view: EditorView) {
    const bloc = document.createElement('div')
    bloc.className = 'cm-integrations'
    for (const e of this.elements) bloc.append(this.element(view, e))
    bloc.addEventListener('mousedown', (ev) => {
      if (ev.button !== 0) return
      ev.preventDefault()
      const lien = ev.target instanceof Element ? ev.target.closest<HTMLElement>('[data-ouvrir]') : null
      if (lien?.dataset.ouvrir) this.services.ouvrir(lien.dataset.ouvrir)
      else editerLigne(view, bloc)
    })
    return bloc
  }
  private element(view: EditorView, e: ElementBloc): HTMLElement {
    if (e.chemin === null) return encart('cm-integration-absente', trad('commun.introuvable', { cible: e.cible }))
    const chemin = e.chemin
    const nom = nomAffiche(chemin)
    if (e.genre === 'image') {
      const img = this.image(view, this.services.urlBrut(chemin), chemin, e, e.legende || nom)
      if (genreIntegration(chemin) === 'drawio') {
        // Diagramme draw.io : un clic ouvre l'éditeur de diagrammes.
        img.dataset.ouvrir = e.cible
        img.title = trad('lecture.modifierDiagramme', { nom })
        img.classList.add('cm-diagramme')
      }
      return img
    }
    if (e.genre === 'pdf') {
      const a = encart('cm-integration-fichier', trad('editeur.pdf', { nom }))
      a.dataset.ouvrir = e.cible
      a.title = trad('editeur.ouvrirNom', { nom })
      return a
    }
    // Dessin : encart cliquable, remplacé par l'aperçu PNG s'il peut être produit.
    const conteneur = document.createElement('div')
    conteneur.className = 'cm-integration-dessin'
    const lien = encart('cm-integration-fichier', trad('editeur.dessin', { nom }))
    lien.dataset.ouvrir = e.cible
    lien.title = trad('lecture.ouvrirDessin', { nom })
    conteneur.append(lien)
    this.services
      .apercuDessin?.(chemin)
      .then(({ url, largeur }) => {
        if (!conteneur.isConnected) return
        const img = this.image(view, url, chemin, { ...e, largeur: e.largeur ?? (largeur ? Math.round(largeur) : null) }, trad('lecture.dessinAlt', { nom }))
        img.classList.add('cm-apercu-dessin')
        img.dataset.ouvrir = e.cible
        conteneur.replaceChildren(img)
        view.requestMeasure()
      })
      .catch((err: unknown) => {
        // Dessin vide : même encadré neutre qu'en lecture ; autre échec : l'encart « Dessin : … » reste.
        if (!estDessinVide(err) || !conteneur.isConnected) return
        lien.textContent = trad('lecture.dessinVideOuvrir', { nom })
        lien.classList.add('cm-integration-dessin-vide')
        view.requestMeasure()
      })
    return conteneur
  }
  private image(view: EditorView, src: string, chemin: string, e: ElementBloc, alt: string): HTMLImageElement {
    const img = document.createElement('img')
    img.className = 'cm-image'
    img.alt = alt
    img.decoding = 'async'
    const t = TAILLES.get(chemin)
    if (t && t.l > 0) {
      // Dimensions connues : le navigateur réserve la hauteur avant le chargement.
      const l = e.largeur ?? t.l
      img.width = l
      img.height = Math.max(1, Math.round((t.h * l) / t.l))
    } else if (e.largeur) {
      img.width = e.largeur
    }
    img.addEventListener('load', () => {
      if (img.naturalWidth > 0) {
        if (TAILLES.size > 1000) TAILLES.clear()
        TAILLES.set(chemin, { l: img.naturalWidth, h: img.naturalHeight })
      }
      view.requestMeasure()
    })
    img.addEventListener('error', () => {
      img.replaceWith(encart('cm-integration-absente', trad('editeur.imageIllisible', { nom: nomAffiche(chemin) })))
      view.requestMeasure()
    })
    img.src = src
    return img
  }
  ignoreEvent() {
    return true
  }
}

class WidgetProprietes extends WidgetType {
  readonly cle: string
  constructor(
    readonly proprietes: readonly ProprieteAffichee[],
    readonly services: ServicesBlocs | null,
  ) {
    super()
    this.cle = JSON.stringify(proprietes)
  }
  eq(o: WidgetProprietes) {
    return o.cle === this.cle
  }
  get estimatedHeight() {
    return 32 + this.proprietes.length * 30
  }
  toDOM(view: EditorView) {
    const bloc = document.createElement('div')
    bloc.className = 'cm-proprietes'
    bloc.setAttribute('role', 'group')
    bloc.setAttribute('aria-label', trad('editeur.proprietesModifier'))
    const titre = encart('cm-proprietes-titre', trad(this.proprietes.length > 0 ? 'editeur.proprietes' : 'editeur.proprietesAucune'))
    bloc.append(titre)
    for (const p of this.proprietes) {
      const ligne = document.createElement('div')
      ligne.className = 'cm-propriete'
      ligne.dataset.pos = String(p.pos)
      const cle = encart('cm-propriete-cle', p.cle)
      cle.title = p.cle
      const valeur = document.createElement('span')
      valeur.className = 'cm-propriete-valeur'
      const pastilles = p.valeurs.length > 1
      for (const v of p.valeurs) {
        const conteneur = pastilles ? encart('cm-pastille', '') : valeur
        for (const m of morceauxValeur(v)) {
          if ('lien' in m) {
            const a = encart('cm-lien-interne', m.texte)
            a.dataset.ouvrir = m.lien
            conteneur.append(a)
          } else {
            conteneur.append(document.createTextNode(m.texte))
          }
        }
        if (pastilles) valeur.append(conteneur)
      }
      ligne.append(cle, valeur)
      bloc.append(ligne)
    }
    bloc.addEventListener('mousedown', (ev) => {
      if (ev.button !== 0) return
      ev.preventDefault()
      const cible = ev.target instanceof Element ? ev.target : null
      const lien = cible?.closest<HTMLElement>('[data-ouvrir]')
      if (lien?.dataset.ouvrir && this.services) {
        this.services.ouvrir(lien.dataset.ouvrir)
        return
      }
      const ligne = cible?.closest<HTMLElement>('[data-pos]')
      const doc = view.state.doc
      const pos = ligne ? Number(ligne.dataset.pos) : doc.line(Math.min(2, doc.lines)).to
      view.dispatch({ selection: { anchor: Math.min(Math.max(0, pos), doc.length) } })
      view.focus()
    })
    return bloc
  }
  ignoreEvent() {
    return true
  }
}

// --- Décorations ---------------------------------------------------------------------------

/** Convertit le plan (pur) en décorations CodeMirror. */
export function decorationsDuPlan(blocs: readonly Bloc[], services: ServicesBlocs | null): DecorationSet {
  const deco: Range<Decoration>[] = []
  for (const b of blocs) {
    if (b.type === 'proprietes') {
      deco.push(Decoration.replace({ widget: new WidgetProprietes(b.proprietes, services), block: true }).range(b.from, b.to))
    } else if (services) {
      const widget = new WidgetIntegrations(b.elements, services)
      if (b.type === 'remplace') deco.push(Decoration.replace({ widget, block: true }).range(b.from, b.to))
      else deco.push(Decoration.widget({ widget, block: true, side: 1 }).range(b.pos))
    }
  }
  return Decoration.set(deco, true)
}

export const effetResolutions = StateEffect.define<ReadonlyMap<string, string | null>>()
const effetFocus = StateEffect.define<boolean>()

interface EtatBlocs {
  lignes: LigneIntegrations[]
  proprietes: ProprietesDocument | null
  resolutions: Map<string, string | null>
  focus: boolean
  blocs: Bloc[]
  decorations: DecorationSet
}

function construire(state: EditorState, e: Omit<EtatBlocs, 'blocs' | 'decorations'>): EtatBlocs {
  const blocs = planDesBlocs(e.lignes, e.proprietes, e.resolutions, state.selection.ranges, e.focus)
  return { ...e, blocs, decorations: decorationsDuPlan(blocs, state.facet(facetteServices)) }
}

export const champBlocs = StateField.define<EtatBlocs>({
  create(state) {
    return construire(state, {
      lignes: integrationsDuDocument(state.doc),
      proprietes: proprietesDuDocument(state.doc),
      resolutions: new Map(),
      focus: false,
    })
  },
  update(v, tr) {
    let { lignes, proprietes, resolutions, focus } = v
    let change = tr.docChanged || tr.selection !== undefined
    if (tr.docChanged) {
      lignes = integrationsDuDocument(tr.state.doc)
      proprietes = proprietesDuDocument(tr.state.doc)
    }
    for (const ef of tr.effects) {
      if (ef.is(effetResolutions)) {
        resolutions = new Map([...resolutions, ...ef.value])
        change = true
      } else if (ef.is(effetFocus) && ef.value !== focus) {
        focus = ef.value
        change = true
      }
    }
    return change ? construire(tr.state, { lignes, proprietes, resolutions, focus }) : v
  },
  provide: (f) => EditorView.decorations.from(f, (v) => v.decorations),
})

/** Cibles détectées pas encore résolues. */
export function ciblesAResoudre(e: EtatBlocs): string[] {
  const res = new Set<string>()
  for (const l of e.lignes) for (const i of l.integrations) if (!e.resolutions.has(i.cible)) res.add(i.cible)
  return [...res]
}

/** Résolution par lot, différée pendant la frappe, avec cache (dans le champ). */
const resolveur = ViewPlugin.fromClass(
  class {
    minuteur: ReturnType<typeof setTimeout> | null = null
    enCours = new Set<string>()
    detruit = false
    constructor(view: EditorView) {
      this.planifier(view, 0)
    }
    update(u: ViewUpdate) {
      if (u.docChanged) this.planifier(u.view, 400)
    }
    planifier(view: EditorView, delai: number) {
      if (this.minuteur) clearTimeout(this.minuteur)
      this.minuteur = setTimeout(() => this.lancer(view), delai)
    }
    lancer(view: EditorView) {
      this.minuteur = null
      const services = view.state.facet(facetteServices)
      if (!services || this.detruit) return
      const cibles = ciblesAResoudre(view.state.field(champBlocs)).filter((c) => !this.enCours.has(c))
      if (cibles.length === 0) return
      for (const c of cibles) this.enCours.add(c)
      services
        .resoudre(cibles, services.depuis)
        .then((r) => {
          if (this.detruit) return
          // Toute cible demandée reçoit une réponse (absente = introuvable).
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

/**
 * Flèches haut/bas : entrer dans un bloc remplacé (propriétés, ligne d'images)
 * au lieu de le sauter ; la syntaxe réapparaît alors pour être modifiée.
 */
function entrerDansBloc(view: EditorView, avant: boolean): boolean {
  const sel = view.state.selection
  if (sel.ranges.length !== 1 || !sel.main.empty) return false
  const head = sel.main.head
  const cible = view.moveVertically(sel.main, avant).head
  for (const b of view.state.field(champBlocs).blocs) {
    if (b.type === 'apres') continue
    if (avant && head < b.from && cible >= b.from) {
      view.dispatch({ selection: { anchor: b.from }, scrollIntoView: true })
      return true
    }
    if (!avant && head > b.to && cible <= b.to) {
      view.dispatch({ selection: { anchor: b.to }, scrollIntoView: true })
      return true
    }
  }
  return false
}

/** Extension complète : à ajouter aux extensions de l'éditeur. */
export function blocsApercu(services: ServicesBlocs | null): Extension {
  return [
    services ? facetteServices.of(services) : [],
    champBlocs,
    services ? resolveur : [],
    EditorView.focusChangeEffect.of((_s, focus) => effetFocus.of(focus)),
    Prec.high(
      keymap.of([
        { key: 'ArrowDown', run: (v) => entrerDansBloc(v, true) },
        { key: 'ArrowUp', run: (v) => entrerDansBloc(v, false) },
      ]),
    ),
  ]
}
