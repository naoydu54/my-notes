// Tableaux Markdown dans l'éditeur : affichage en vrai tableau (widget de bloc),
// saisie au clavier (Tab, Maj+Tab, Entrée) et menu « Tableau ».
//
// - L'affichage passe uniquement par des DÉCORATIONS (StateField, comme le bloc
//   des propriétés) : le tableau est dessiné quand la sélection n'est pas
//   dedans ; un clic ou un appui fait réapparaître le texte à l'endroit visé.
// - Le texte n'est modifié que sur une action explicite (touche ou bouton),
//   en une seule transaction annulable, limitée aux lignes du tableau.
// - Le contenu des cellules est construit avec textContent : aucun HTML de la
//   note n'est interprété.

import { completionStatus } from '@codemirror/autocomplete'
import { t as trad, type Cle } from '../i18n'
import {
  EditorSelection,
  type EditorState,
  type Extension,
  Facet,
  Prec,
  type Range,
  StateEffect,
  StateField,
  type Text,
} from '@codemirror/state'
import {
  Decoration,
  type DecorationSet,
  EditorView,
  keymap,
  WidgetType,
} from '@codemirror/view'
import {
  ajouterColonne,
  ajouterLigne,
  alignerColonne,
  alignerColonnes,
  entree,
  type LigneTexte,
  type Morceau,
  morceauxCellule,
  type Resultat,
  type ResultatOuErreur,
  supprimerColonne,
  supprimerLigne,
  type Tableau,
  type TableauAffiche,
  tableauAffiche,
  tableauEn,
  tableauxDuTexte,
  tabulation,
} from './tableaux'
import { champCommentaires } from './commentaires'

export interface ServicesTableaux {
  /** Message à l'utilisateur (action impossible). */
  avis: (message: string) => void
  /** Ouvre la cible d'un lien `[[…]]` (intérieur brut) ; absent : le clic édite la cellule. */
  ouvrir?: (interieur: string) => void
}

const facetteServices = Facet.define<ServicesTableaux, ServicesTableaux | null>({ combine: (v) => v[0] ?? null })

/** Lignes du document au format de l'analyse (l'éditeur ne contient que des LF). */
function lignesDuDoc(doc: Text): LigneTexte[] {
  const res: LigneTexte[] = []
  let pos = 0
  for (const iter = doc.iterLines(); !iter.next().done; ) {
    res.push({ texte: iter.value, from: pos, sep: '\n' })
    pos += iter.value.length + 1
  }
  const derniere = res[res.length - 1]
  if (derniere) derniere.sep = ''
  return res
}

// --- Widget ----------------------------------------------------------------------------------

function rendreMorceaux(parent: HTMLElement, morceaux: readonly Morceau[]) {
  for (const m of morceaux) {
    if (m.genre === 'texte') {
      parent.append(document.createTextNode(m.texte))
    } else if (m.genre === 'code') {
      const c = document.createElement('code')
      c.className = 'cm-code-en-ligne'
      c.textContent = m.texte
      parent.append(c)
    } else if (m.genre === 'lienInterne') {
      const s = document.createElement('span')
      s.className = 'cm-lien-interne'
      s.dataset.ouvrir = m.interieur
      s.textContent = m.texte
      parent.append(s)
    } else {
      const s = document.createElement('span')
      s.className = m.genre === 'lien' ? 'cm-lien' : `cm-${m.genre}`
      if (m.genre === 'lien') s.title = m.url
      rendreMorceaux(s, m.enfants)
      parent.append(s)
    }
  }
}

class WidgetTableau extends WidgetType {
  readonly cle: string
  constructor(
    readonly donnees: TableauAffiche,
    readonly services: ServicesTableaux | null,
  ) {
    super()
    this.cle = JSON.stringify(donnees)
  }
  eq(o: WidgetTableau) {
    return o.cle === this.cle
  }
  get estimatedHeight() {
    return 16 + (this.donnees.corps.length + 1) * 34
  }
  toDOM(view: EditorView) {
    const bloc = document.createElement('div')
    bloc.className = 'cm-tableau'
    bloc.setAttribute('role', 'group')
    bloc.setAttribute('aria-label', trad('tableau.cliquerModifier'))
    const table = document.createElement('table')
    const ligne = (cellules: TableauAffiche['entete'], balise: 'th' | 'td') => {
      const tr = document.createElement('tr')
      cellules.forEach((c, k) => {
        const cellule = document.createElement(balise)
        const al = this.donnees.alignements[k]
        if (al) cellule.className = `cm-tableau-${al}`
        cellule.dataset.pos = String(c.pos)
        // Commentaires « %% … %% » : texte brut atténué, comme dans le reste de l'éditeur.
        let i = 0
        for (const [a, b] of c.commentaires ?? []) {
          if (a > i) rendreMorceaux(cellule, morceauxCellule(c.texte.slice(i, a)))
          const s = document.createElement('span')
          s.className = 'cm-commentaire'
          s.textContent = c.texte.slice(a, b)
          cellule.append(s)
          i = b
        }
        if (i < c.texte.length) rendreMorceaux(cellule, morceauxCellule(c.texte.slice(i)))
        tr.append(cellule)
      })
      return tr
    }
    const tete = document.createElement('thead')
    tete.append(ligne(this.donnees.entete, 'th'))
    table.append(tete)
    if (this.donnees.corps.length > 0) {
      const corps = document.createElement('tbody')
      for (const l of this.donnees.corps) corps.append(ligne(l, 'td'))
      table.append(corps)
    }
    bloc.append(table)
    bloc.addEventListener('mousedown', (ev) => {
      // Clic sur la barre de défilement (le conteneur lui-même) : défilement normal.
      if (ev.button !== 0 || ev.target === bloc) return
      ev.preventDefault()
      const cible = ev.target instanceof Element ? ev.target : null
      const lien = cible?.closest<HTMLElement>('[data-ouvrir]')
      if (lien?.dataset.ouvrir && this.services?.ouvrir) {
        this.services.ouvrir(lien.dataset.ouvrir)
        return
      }
      const debut = view.posAtDOM(bloc)
      const cellule = cible?.closest<HTMLElement>('[data-pos]')
      const pos = debut + (cellule ? Number(cellule.dataset.pos) : 0)
      view.dispatch({ selection: { anchor: Math.min(Math.max(0, pos), view.state.doc.length) } })
      view.focus()
    })
    return bloc
  }
  ignoreEvent() {
    return true
  }
}

// --- État ------------------------------------------------------------------------------------

const effetFocus = StateEffect.define<boolean>()

interface EtatTableaux {
  tableaux: Tableau[]
  focus: boolean
  /** Tableaux affichés en widget (sélection ailleurs). */
  dessines: Tableau[]
  decorations: DecorationSet
}

const ligneSource = Decoration.line({ class: 'cm-tableau-source' })

function construire(state: EditorState, tableaux: Tableau[], focus: boolean): EtatTableaux {
  const services = state.facet(facetteServices)
  const sel = state.selection
  const touche = (t: Tableau) => focus && sel.ranges.some((r) => r.from <= t.to && r.to >= t.from)
  const deco: Range<Decoration>[] = []
  const dessines: Tableau[] = []
  const commentaires = state.field(champCommentaires, false)?.zones ?? []
  for (const t of tableaux) {
    if (touche(t)) {
      for (const l of t.lignes) deco.push(ligneSource.range(l.from))
    } else {
      dessines.push(t)
      deco.push(Decoration.replace({ widget: new WidgetTableau(tableauAffiche(t, commentaires), services), block: true }).range(t.from, t.to))
    }
  }
  const courant = focus ? tableauEn(tableaux, sel.main.head) : null
  if (courant) {
    // Bouton « Tableau » sur sa propre ligne, juste au-dessus du tableau : il ne
    // recouvre jamais de texte (ni la ligne de séparation), même au tactile.
    deco.push(
      Decoration.widget({ widget: new WidgetOutils(`${courant.from}:${sel.main.head}`), block: true, side: -1 }).range(
        courant.from,
      ),
    )
  }
  return { tableaux, focus, dessines, decorations: Decoration.set(deco, true) }
}

export const champTableaux = StateField.define<EtatTableaux>({
  create(state) {
    return construire(state, tableauxDuTexte(lignesDuDoc(state.doc)), false)
  },
  update(v, tr) {
    let { tableaux, focus } = v
    let change = tr.docChanged || tr.selection !== undefined
    if (tr.docChanged) tableaux = tableauxDuTexte(lignesDuDoc(tr.state.doc))
    for (const e of tr.effects) {
      if (e.is(effetFocus) && e.value !== focus) {
        focus = e.value
        change = true
      }
    }
    return change ? construire(tr.state, tableaux, focus) : v
  },
  provide: (f) => EditorView.decorations.from(f, (v) => v.decorations),
})

// --- Actions ---------------------------------------------------------------------------------

function appliquer(view: EditorView, r: Resultat) {
  view.dispatch({
    changes: r.changes,
    selection: EditorSelection.single(r.selection.anchor, r.selection.head),
    userEvent: r.changes.length > 0 ? 'input' : 'select',
    scrollIntoView: true,
  })
}

/** Exécute une opération du menu sur le tableau du curseur. */
export function executer(view: EditorView, op: (t: Tableau, pos: number) => ResultatOuErreur): boolean {
  const pos = view.state.selection.main.head
  const t = tableauEn(view.state.field(champTableaux).tableaux, pos)
  if (!t) return false
  const r = op(t, pos)
  if ('erreur' in r) view.state.facet(facetteServices)?.avis(r.erreur)
  else appliquer(view, r)
  return true
}

/** Tableau du curseur, pour les touches (une seule sélection, pas de complétion ouverte). */
function tableauDuCurseur(view: EditorView): Tableau | null {
  const s = view.state
  if (s.selection.ranges.length !== 1 || completionStatus(s) === 'active') return null
  return tableauEn(s.field(champTableaux).tableaux, s.selection.main.head)
}

function touche(sens: 1 | -1) {
  return (view: EditorView) => {
    const t = tableauDuCurseur(view)
    if (!t) return false
    appliquer(view, tabulation(t, view.state.selection.main.head, sens))
    return true
  }
}

function toucheEntree(view: EditorView) {
  const t = tableauDuCurseur(view)
  if (!t || !view.state.selection.main.empty) return false
  const r = entree(t, view.state.selection.main.head)
  if (!r) return false
  appliquer(view, r)
  return true
}

/** Flèches haut/bas : entrer dans un tableau dessiné au lieu de le sauter. */
function entrerDansTableau(view: EditorView, versLeBas: boolean): boolean {
  const sel = view.state.selection
  if (sel.ranges.length !== 1 || !sel.main.empty) return false
  const head = sel.main.head
  const cible = view.moveVertically(sel.main, versLeBas).head
  for (const t of view.state.field(champTableaux).dessines) {
    if (versLeBas && head < t.from && cible >= t.from) {
      view.dispatch({ selection: { anchor: t.from }, scrollIntoView: true })
      return true
    }
    if (!versLeBas && head > t.to && cible <= t.to) {
      view.dispatch({ selection: { anchor: t.to }, scrollIntoView: true })
      return true
    }
  }
  return false
}

// --- Menu « Tableau » (bulle au-dessus de la ligne du curseur) -------------------------------

/** Actions du menu « Tableau » (groupe et libellé : clés des textes de l'interface). */
export const ACTIONS_TABLEAU: readonly { groupe: Cle; libelle: Cle; op: (t: Tableau, pos: number) => ResultatOuErreur }[] = [
  { groupe: 'tableau.lignes', libelle: 'tableau.ajouterDessus', op: (t, p) => ajouterLigne(t, p, 'dessus') },
  { groupe: 'tableau.lignes', libelle: 'tableau.ajouterDessous', op: (t, p) => ajouterLigne(t, p, 'dessous') },
  { groupe: 'tableau.lignes', libelle: 'tableau.supprimerLigne', op: supprimerLigne },
  { groupe: 'tableau.colonnes', libelle: 'tableau.ajouterGauche', op: (t, p) => ajouterColonne(t, p, 'gauche') },
  { groupe: 'tableau.colonnes', libelle: 'tableau.ajouterDroite', op: (t, p) => ajouterColonne(t, p, 'droite') },
  { groupe: 'tableau.colonnes', libelle: 'tableau.supprimerColonne', op: supprimerColonne },
  { groupe: 'tableau.alignement', libelle: 'tableau.alignerGauche', op: (t, p) => alignerColonne(t, p, 'gauche') },
  { groupe: 'tableau.alignement', libelle: 'tableau.centrer', op: (t, p) => alignerColonne(t, p, 'centre') },
  { groupe: 'tableau.alignement', libelle: 'tableau.alignerDroite', op: (t, p) => alignerColonne(t, p, 'droite') },
  { groupe: 'tableau.texte', libelle: 'tableau.alignerColonnes', op: alignerColonnes },
]

/** Barre « Tableau ▾ » (bloc au-dessus du tableau édité) ; recréée quand le curseur bouge (menu refermé). */
class WidgetOutils extends WidgetType {
  constructor(readonly cle: string) {
    super()
  }
  eq(o: WidgetOutils) {
    return o.cle === this.cle
  }
  toDOM(view: EditorView) {
    return creerOutil(view)
  }
  ignoreEvent() {
    return true
  }
}

/**
 * Menu ouvert qui dépasse en bas de la zone visible (`bas`) : « haut » s'il
 * tient au-dessus du bouton (entre `haut` et le bouton), sinon « bas ».
 */
export function placementMenu(
  menu: { bottom: number; height: number },
  bouton: { top: number },
  haut: number,
  bas: number,
): 'haut' | 'bas' {
  return menu.bottom > bas && bouton.top - haut >= menu.height ? 'haut' : 'bas'
}

/** Garde le menu ouvert visible : défilement de l'éditeur, sinon ouverture vers le haut. */
function rendreMenuVisible(view: EditorView, bouton: HTMLElement, menu: HTMLElement) {
  if (typeof requestAnimationFrame === 'undefined') return
  const limites = () => {
    const zone = view.scrollDOM.getBoundingClientRect()
    const vv = window.visualViewport
    // Clavier virtuel (iPhone, iPad) : seule la partie visible de l'écran compte.
    const ecran = vv ? vv.offsetTop + vv.height : window.innerHeight
    return { haut: Math.max(zone.top, 0), bas: Math.min(zone.bottom, ecran) }
  }
  requestAnimationFrame(() => {
    const r = menu.getBoundingClientRect()
    const { haut, bas } = limites()
    const depasse = r.bottom - bas + 8
    if (depasse <= 0 || r.height === 0) return
    // D'abord faire défiler l'éditeur (sans faire sortir le bouton par le haut).
    const marge = bouton.getBoundingClientRect().top - haut - 8
    if (marge > 0) view.scrollDOM.scrollTop += Math.min(depasse, marge)
    requestAnimationFrame(() => {
      const apres = menu.getBoundingClientRect()
      const l = limites()
      if (placementMenu(apres, bouton.getBoundingClientRect(), l.haut, l.bas) === 'haut') {
        menu.classList.add('cm-tableau-menu-haut')
      }
    })
  })
}

function creerOutil(view: EditorView): HTMLElement {
  const dom = document.createElement('div')
  dom.className = 'cm-tableau-outils'
  const bouton = document.createElement('button')
  bouton.type = 'button'
  bouton.className = 'cm-tableau-bouton'
  bouton.textContent = `${trad('commande.tableau')} ▾`
  bouton.title = trad('tableau.modifier')
  bouton.setAttribute('aria-haspopup', 'menu')
  bouton.setAttribute('aria-expanded', 'false')
  const menu = document.createElement('div')
  menu.className = 'cm-tableau-menu'
  menu.setAttribute('role', 'menu')
  menu.setAttribute('aria-label', trad('commande.tableau'))
  menu.hidden = true
  let ouvert = false
  const ouvrir = (oui: boolean) => {
    ouvert = oui
    menu.hidden = !oui
    menu.classList.remove('cm-tableau-menu-haut')
    if (oui) rendreMenuVisible(view, bouton, menu)
    bouton.setAttribute('aria-expanded', String(oui))
    bouton.textContent = `${trad('commande.tableau')} ${oui ? '▴' : '▾'}`
  }
  let groupe: Cle | '' = ''
  for (const a of ACTIONS_TABLEAU) {
    if (a.groupe !== groupe) {
      groupe = a.groupe
      const titre = document.createElement('div')
      titre.className = 'cm-tableau-groupe'
      titre.textContent = trad(groupe)
      menu.append(titre)
    }
    const b = document.createElement('button')
    b.type = 'button'
    b.setAttribute('role', 'menuitem')
    b.textContent = trad(a.libelle)
    b.addEventListener('click', () => {
      ouvrir(false)
      executer(view, a.op)
      view.focus()
    })
    menu.append(b)
  }
  bouton.addEventListener('click', () => ouvrir(!ouvert))
  // Garder le focus (et le clavier virtuel) dans l'éditeur.
  dom.addEventListener('mousedown', (e) => e.preventDefault())
  dom.append(bouton, menu)
  return dom
}

// --- Apparence (dans le shadow DOM de l'éditeur : feuilles construites) ------------------------

const themeTableaux = EditorView.theme({
  '.cm-tableau': {
    overflowX: 'auto',
    maxWidth: '100%',
    margin: '0.25em 0',
    cursor: 'text',
    WebkitOverflowScrolling: 'touch',
  },
  '.cm-tableau table': { borderCollapse: 'collapse', width: 'max-content', maxWidth: 'none' },
  '.cm-tableau th, .cm-tableau td': {
    border: '1px solid var(--bordure)',
    padding: '0.3em 0.6em',
    textAlign: 'left',
    verticalAlign: 'top',
    minWidth: '2.5em',
    maxWidth: '24em',
    overflowWrap: 'break-word',
    whiteSpace: 'normal',
  },
  '.cm-tableau th': { fontWeight: '700', backgroundColor: 'var(--fond-lateral)' },
  '.cm-tableau .cm-tableau-gauche': { textAlign: 'left' },
  '.cm-tableau .cm-tableau-centre': { textAlign: 'center' },
  '.cm-tableau .cm-tableau-droite': { textAlign: 'right' },
  '.cm-tableau-source': { fontFamily: 'var(--mono)', fontSize: '0.9em' },
  '.cm-tableau-outils': {
    display: 'flex',
    flexDirection: 'column',
    alignItems: 'flex-start',
    gap: '0.25rem',
    padding: '0.2rem 0',
    cursor: 'default',
    border: 'none',
    background: 'transparent',
    boxShadow: 'none',
    overflow: 'visible',
    fontFamily: 'system-ui, -apple-system, "Segoe UI", Roboto, sans-serif',
    position: 'relative',
  },
  // Pas assez de place en bas de l'écran : le menu s'ouvre au-dessus du bouton.
  '.cm-tableau-menu.cm-tableau-menu-haut': {
    position: 'absolute',
    bottom: '100%',
    left: '0',
    zIndex: '5',
  },
  '.cm-tableau-bouton': {
    minHeight: '32px',
    padding: '0.15rem 0.6rem',
    border: '1px solid var(--bordure)',
    borderRadius: '8px',
    backgroundColor: 'var(--fond)',
    color: 'var(--texte)',
    fontSize: '0.8rem',
    boxShadow: 'var(--ombre)',
    cursor: 'pointer',
    touchAction: 'manipulation',
  },
  '.cm-tableau-menu': {
    display: 'grid',
    gridTemplateColumns: 'repeat(3, minmax(0, auto))',
    gap: '0.25rem',
    maxWidth: 'min(92vw, 30rem)',
    padding: '0.4rem',
    border: '1px solid var(--bordure)',
    borderRadius: '10px',
    backgroundColor: 'var(--fond)',
    boxShadow: 'var(--ombre)',
  },
  '.cm-tableau-menu[hidden]': { display: 'none' },
  '.cm-tableau-groupe': {
    gridColumn: '1 / -1',
    color: 'var(--discret)',
    fontSize: '0.75rem',
    fontWeight: '600',
    paddingTop: '0.2rem',
  },
  '.cm-tableau-menu button': {
    minHeight: '40px',
    padding: '0.25rem 0.5rem',
    border: '1px solid var(--bordure)',
    borderRadius: '8px',
    backgroundColor: 'var(--fond-lateral)',
    color: 'var(--texte)',
    fontSize: '0.85rem',
    cursor: 'pointer',
    touchAction: 'manipulation',
  },
  '.cm-tableau-menu button:hover': { backgroundColor: 'var(--fond-survol)' },
})

/** Extension complète : à ajouter aux extensions de l'éditeur. */
export function tableauxEditeur(services: ServicesTableaux | null): Extension {
  return [
    services ? facetteServices.of(services) : [],
    champTableaux,
    EditorView.focusChangeEffect.of((_s, focus) => effetFocus.of(focus)),
    // Avant les touches des listes (Entrée) et l'indentation (Tab), seulement dans un tableau.
    Prec.highest(
      keymap.of([
        { key: 'Tab', run: touche(1), shift: touche(-1) },
        { key: 'Enter', run: toucheEntree },
      ]),
    ),
    Prec.high(
      keymap.of([
        { key: 'ArrowDown', run: (v) => entrerDansTableau(v, true) },
        { key: 'ArrowUp', run: (v) => entrerDansTableau(v, false) },
      ]),
    ),
    themeTableaux,
  ]
}
