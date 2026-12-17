// Aperçu en direct façon Obsidian, uniquement par DÉCORATIONS : le document
// (le texte enregistré) n'est jamais modifié par ce module. Les marques de
// syntaxe (`**`, `#`, `[[`…) sont masquées hors des lignes où se trouve le
// curseur et réapparaissent dès qu'on y entre.

import { syntaxTree } from '@codemirror/language'
import type { EditorState, Range, Text } from '@codemirror/state'
import {
  Decoration,
  type DecorationSet,
  EditorView,
  ViewPlugin,
  type ViewUpdate,
  WidgetType,
} from '@codemirror/view'
import type { SyntaxNodeRef } from '@lezer/common'
import { t as trad } from '../i18n'
import { lireEnteteCallout, titreCallout, type EnteteCallout } from '../lecture/callouts'

// --- Repérages purs ---------------------------------------------------------------------

/** Fin (exclue) du frontmatter YAML en tête de document, ou 0 s'il n'y en a pas. */
export function finFrontmatter(doc: Text): number {
  if (doc.lines < 2 || !/^---\s*$/.test(doc.line(1).text)) return 0
  const max = Math.min(doc.lines, 500)
  for (let n = 2; n <= max; n++) {
    if (/^(---|\.\.\.)\s*$/.test(doc.line(n).text)) return doc.line(n).to
  }
  return 0
}

export interface LienTrouve {
  from: number
  to: number
  integration: boolean
  /** Intérieur brut entre `[[` et `]]`. */
  interieur: string
}

const REGEX_WIKI = /(!?)\[\[([^[\]\n]+?)\]\]/g

/** Liens `[[…]]` d'une ligne (positions absolues). */
export function liensWikiDeLigne(texte: string, debut: number): LienTrouve[] {
  const res: LienTrouve[] = []
  for (const m of texte.matchAll(REGEX_WIKI)) {
    const from = debut + (m.index ?? 0)
    res.push({ from, to: from + m[0].length, integration: m[1] === '!', interieur: m[2] ?? '' })
  }
  return res
}

/**
 * Bascule la case à cocher dont le marqueur `[ ]`/`[x]` commence en `pos` :
 * un seul caractère change. Renvoie null si `pos` ne désigne pas un marqueur.
 */
export function basculerCase(state: EditorState, pos: number): { from: number; to: number; insert: string } | null {
  const marque = state.doc.sliceString(pos, pos + 3)
  if (!/^\[[ xX]\]$/.test(marque)) return null
  return { from: pos + 1, to: pos + 2, insert: marque[1] === ' ' ? 'x' : ' ' }
}

// --- Éléments graphiques ------------------------------------------------------------------

class Puce extends WidgetType {
  eq() {
    return true
  }
  toDOM() {
    const s = document.createElement('span')
    s.className = 'cm-puce'
    s.textContent = '•'
    return s
  }
}

class Separateur extends WidgetType {
  eq() {
    return true
  }
  toDOM() {
    const s = document.createElement('span')
    s.className = 'cm-separateur'
    s.setAttribute('aria-label', trad('commande.separateur'))
    return s
  }
}

class CaseACocher extends WidgetType {
  constructor(readonly cochee: boolean) {
    super()
  }
  eq(o: CaseACocher) {
    return o.cochee === this.cochee
  }
  toDOM() {
    const c = document.createElement('input')
    c.type = 'checkbox'
    c.className = 'cm-case'
    c.checked = this.cochee
    c.setAttribute('aria-label', trad(this.cochee ? 'lecture.tacheFaite' : 'lecture.tacheAFaire'))
    return c
  }
  // Les clics sont traités par le gestionnaire « mousedown » de l'éditeur.
  ignoreEvent() {
    return false
  }
}

/** En-tête d'encadré « [!type] » hors de la ligne active : icône (et titre par défaut si aucun n'est écrit). */
class EnteteEncadre extends WidgetType {
  constructor(
    readonly type: string,
    readonly titre: string,
  ) {
    super()
  }
  eq(o: EnteteEncadre) {
    return o.type === this.type && o.titre === this.titre
  }
  toDOM() {
    const s = document.createElement('span')
    s.className = 'cm-callout-entete'
    const icone = document.createElement('span')
    icone.className = 'cm-callout-icone'
    icone.setAttribute('aria-hidden', 'true')
    s.append(icone)
    if (this.titre) s.append(document.createTextNode(this.titre))
    return s
  }
  ignoreEvent() {
    return false
  }
}

/**
 * En-tête d'encadré sur la première ligne d'une citation de profondeur `profondeur` :
 * position et longueur de « [!type]± », et en-tête lu. null si ce n'est pas un encadré.
 */
export function enteteEncadreDeLigne(
  texte: string,
  profondeur: number,
): { debut: number; fin: number; entete: EnteteCallout } | null {
  const m = new RegExp(`^(?:[ \\t]*>[ \\t]?){${profondeur}}[ \\t]*`).exec(texte)
  if (!m) return null
  const reste = texte.slice(m[0].length)
  const entete = lireEnteteCallout(reste)
  if (!entete) return null
  const marque = /^\[![^\]\n]*\][+-]?/.exec(reste)
  if (!marque) return null
  return { debut: m[0].length, fin: m[0].length + marque[0].length, entete }
}

const masque = Decoration.replace({})
const puce = Decoration.replace({ widget: new Puce() })
const separateur = Decoration.replace({ widget: new Separateur() })
const caseCochee = Decoration.replace({ widget: new CaseACocher(true) })
const caseVide = Decoration.replace({ widget: new CaseACocher(false) })
const marque = (classe: string, attributes?: Record<string, string>) =>
  Decoration.mark({ class: classe, attributes })
const ligne = (classe: string) => Decoration.line({ class: classe })

// --- Calcul des décorations ------------------------------------------------------------------

const NOEUDS_CODE = new Set(['InlineCode', 'FencedCode', 'CodeBlock', 'URL', 'Autolink', 'HTMLBlock', 'Comment'])

/** Lignes (numéros) touchées par la sélection : leurs marques restent visibles. */
function lignesActives(state: EditorState): Set<number> {
  const res = new Set<number>()
  for (const r of state.selection.ranges) {
    const a = state.doc.lineAt(r.from).number
    const b = state.doc.lineAt(r.to).number
    for (let n = a; n <= b && n - a < 2000; n++) res.add(n)
  }
  return res
}

/**
 * Calcule les décorations de l'aperçu pour les zones données (par défaut, tout
 * le document). Fonction pure : ne modifie ni l'état ni le document.
 */
export function calculerDecorations(
  state: EditorState,
  zones: readonly { from: number; to: number }[] = [{ from: 0, to: state.doc.length }],
  actif = true,
): DecorationSet {
  const doc = state.doc
  const actives = actif ? lignesActives(state) : new Set<number>()
  const estActive = (from: number, to = from) => {
    const a = doc.lineAt(from).number
    const b = doc.lineAt(to).number
    for (let n = a; n <= b; n++) if (actives.has(n)) return true
    return false
  }
  const toucheSelection = (from: number, to: number) =>
    state.selection.ranges.some((r) => r.from <= to && r.to >= from) && actif
  const deco: Range<Decoration>[] = []
  const fm = finFrontmatter(doc)
  const exclus: { from: number; to: number }[] = []
  if (fm > 0) exclus.push({ from: 0, to: fm })

  const arbre = syntaxTree(state)
  for (const zone of zones) {
    // Lignes du frontmatter : bloc discret.
    if (fm > 0 && zone.from <= fm) {
      for (let pos = zone.from; pos <= Math.min(zone.to, fm); ) {
        const l = doc.lineAt(pos)
        deco.push(ligne('cm-frontmatter').range(l.from))
        pos = l.to + 1
      }
    }
    arbre.iterate({
      from: zone.from,
      to: zone.to,
      enter: (n: SyntaxNodeRef) => {
        if (n.to <= fm && fm > 0) return false
        const nom = n.name
        if (NOEUDS_CODE.has(nom)) exclus.push({ from: n.from, to: n.to })
        if (/^ATXHeading[1-6]$/.test(nom)) {
          deco.push(ligne(`cm-titre cm-titre-${nom.slice(-1)}`).range(doc.lineAt(n.from).from))
        } else if (nom === 'SetextHeading1' || nom === 'SetextHeading2') {
          deco.push(ligne(`cm-titre cm-titre-${nom.slice(-1)}`).range(doc.lineAt(n.from).from))
        } else if (nom === 'HeaderMark') {
          const parent = n.node.parent?.name ?? ''
          if (parent.startsWith('ATXHeading') && !estActive(n.from)) {
            const suite = doc.sliceString(n.to, n.to + 1) === ' ' ? n.to + 1 : n.to
            // Marque fermante éventuelle (« ## Titre ## ») : masquée aussi.
            if (n.from < suite) deco.push(masque.range(n.from, suite))
          }
        } else if (nom === 'Emphasis') {
          deco.push(marque('cm-italique').range(n.from, n.to))
        } else if (nom === 'StrongEmphasis') {
          deco.push(marque('cm-gras').range(n.from, n.to))
        } else if (nom === 'Strikethrough') {
          deco.push(marque('cm-barre').range(n.from, n.to))
        } else if (nom === 'InlineCode') {
          deco.push(marque('cm-code-en-ligne').range(n.from, n.to))
        } else if (nom === 'EmphasisMark' || nom === 'StrikethroughMark') {
          if (!estActive(n.from) && n.from < n.to) deco.push(masque.range(n.from, n.to))
        } else if (nom === 'CodeMark') {
          if (n.node.parent?.name === 'InlineCode' && !estActive(n.from) && n.from < n.to) {
            deco.push(masque.range(n.from, n.to))
          }
        } else if (nom === 'FencedCode' || nom === 'CodeBlock') {
          for (let pos = n.from; pos <= n.to; ) {
            const l = doc.lineAt(pos)
            deco.push(ligne('cm-bloc-code').range(l.from))
            pos = l.to + 1
          }
        } else if (nom === 'Blockquote') {
          // Encadré façon Obsidian (« > [!type] Titre ») : barre colorée et en-tête stylé.
          let profondeur = 1
          for (let p = n.node.parent; p; p = p.parent) if (p.name === 'Blockquote') profondeur++
          const premiere = doc.lineAt(n.from)
          const encadre = enteteEncadreDeLigne(premiere.text, profondeur)
          // Citation ou encadré imbriqué (« > > [!note] ») : décalé vers la droite.
          const niveau = profondeur > 1 ? ` cm-niveau-${Math.min(profondeur, 6)}` : ''
          const classe = (encadre ? `cm-callout cm-callout-${encadre.entete.type}` : 'cm-citation') + niveau
          for (let pos = n.from; pos <= n.to; ) {
            const l = doc.lineAt(pos)
            deco.push(ligne(l.from === premiere.from && encadre ? `${classe} cm-callout-premiere` : classe).range(l.from))
            pos = l.to + 1
          }
          if (encadre) {
            const from = premiere.from + encadre.debut
            const to = premiere.from + encadre.fin
            if (estActive(premiere.from)) {
              deco.push(marque('cm-callout-marque').range(from, to))
            } else {
              const titre = encadre.entete.titre === '' ? titreCallout(encadre.entete.type) : ''
              // L'espace qui suit « [!type] » est masqué avec la marque.
              const suite = doc.sliceString(to, to + 1) === ' ' ? to + 1 : to
              deco.push(Decoration.replace({ widget: new EnteteEncadre(encadre.entete.type, titre) }).range(from, suite))
            }
            exclus.push({ from, to })
          }
        } else if (nom === 'QuoteMark') {
          if (!estActive(n.from)) {
            const suite = doc.sliceString(n.to, n.to + 1) === ' ' ? n.to + 1 : n.to
            deco.push(masque.range(n.from, suite))
          }
        } else if (nom === 'HorizontalRule') {
          if (!estActive(n.from)) deco.push(separateur.range(n.from, n.to))
        } else if (nom === 'ListMark') {
          const item = n.node.parent
          const tache = item?.getChild('Task')
          if (!estActive(n.from)) {
            if (tache) {
              // Liste de tâches : seule la case reste visible.
              const suite = doc.sliceString(n.to, n.to + 1) === ' ' ? n.to + 1 : n.to
              deco.push(masque.range(n.from, suite))
            } else if (item?.parent?.name === 'BulletList') {
              deco.push(puce.range(n.from, n.to))
            }
          }
        } else if (nom === 'TaskMarker') {
          if (!toucheSelection(n.from, n.to)) {
            const coche = doc.sliceString(n.from + 1, n.from + 2) !== ' '
            deco.push((coche ? caseCochee : caseVide).range(n.from, n.to))
          }
        } else if (nom === 'Task') {
          const coche = /^\[[xX]\]/.test(doc.sliceString(n.from, n.from + 3))
          if (coche) deco.push(marque('cm-tache-faite').range(Math.min(n.from + 3, n.to), n.to))
        } else if (nom === 'Link') {
          // « [!type] » d'un encadré : pas un lien (décoré avec la citation).
          if (!n.node.getChild('URL') && /^\[![^\]\n]*\]$/.test(doc.sliceString(n.from, n.to))) return false
          const marques = n.node.getChildren('LinkMark')
          const url = n.node.getChild('URL')
          const premier = marques[0]
          const second = marques[1]
          if (premier && second && doc.sliceString(premier.from, premier.to) === '[') {
            const attrs: Record<string, string> = {}
            if (url) attrs['data-url'] = doc.sliceString(url.from, url.to)
            if (premier.to < second.from) deco.push(marque('cm-lien', attrs).range(premier.to, second.from))
            if (!estActive(n.from, n.to) && url) {
              deco.push(masque.range(premier.from, premier.to))
              deco.push(masque.range(second.from, n.to))
            }
          }
          return false
        }
        return undefined
      },
    })
  }

  // Syntaxes Obsidian absentes de la grammaire : [[liens]], ==surlignage==, #étiquettes.
  const dansExclu = (from: number, to: number) => exclus.some((z) => from < z.to && to > z.from)
  const vues = new Set<number>()
  for (const zone of zones) {
    for (let pos = zone.from; pos <= zone.to; ) {
      const l = doc.lineAt(pos)
      pos = l.to + 1
      if (vues.has(l.number)) continue
      vues.add(l.number)
      if (l.to <= fm && fm > 0) continue
      const active = estActive(l.from)
      for (const lien of liensWikiDeLigne(l.text, l.from)) {
        if (dansExclu(lien.from, lien.to)) continue
        const ouvre = lien.from + (lien.integration ? 3 : 2)
        const ferme = lien.to - 2
        const cible = lien.interieur.split('|')[0] ?? ''
        deco.push(
          marque(lien.integration ? 'cm-integration' : 'cm-lien-interne', { 'data-cible': cible }).range(
            lien.from,
            lien.to,
          ),
        )
        if (!active && !lien.integration) {
          const barre = lien.interieur.indexOf('|')
          deco.push(masque.range(lien.from, barre >= 0 ? ouvre + barre + 1 : ouvre))
          deco.push(masque.range(ferme, lien.to))
        }
      }
      for (const m of l.text.matchAll(/==([^=\n](?:[^\n]*?[^=\s])?)==/g)) {
        const from = l.from + (m.index ?? 0)
        const to = from + m[0].length
        if (dansExclu(from, to)) continue
        deco.push(marque('cm-surligne').range(from, to))
        if (!active) {
          deco.push(masque.range(from, from + 2))
          deco.push(masque.range(to - 2, to))
        }
      }
      for (const m of l.text.matchAll(/(^|\s)#([\p{L}\p{N}_\-/]+)/gu)) {
        if (/^[\d/_-]+$/.test(m[2] ?? '')) continue
        const from = l.from + (m.index ?? 0) + (m[1] ?? '').length
        const to = from + 1 + (m[2] ?? '').length
        if (dansExclu(from, to)) continue
        deco.push(marque('cm-etiquette').range(from, to))
      }
    }
  }
  return Decoration.set(deco, true)
}

/** Extension CodeMirror : aperçu en direct sur la partie visible du document. */
export const apercuEnDirect = ViewPlugin.fromClass(
  class {
    decorations: DecorationSet
    constructor(view: EditorView) {
      this.decorations = calculerDecorations(view.state, view.visibleRanges, true)
    }
    update(u: ViewUpdate) {
      if (
        u.docChanged ||
        u.selectionSet ||
        u.viewportChanged ||
        u.focusChanged ||
        syntaxTree(u.startState) !== syntaxTree(u.state)
      ) {
        this.decorations = calculerDecorations(u.state, u.view.visibleRanges, true)
      }
    }
  },
  {
    decorations: (v) => v.decorations,
  },
)
