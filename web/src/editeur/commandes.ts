// Menu « / » et complétions de l'éditeur (liens [[…]], langages des blocs de code).
// Les insertions sont des fonctions pures sur l'état (testées sans navigateur).

import {
  type Completion,
  type CompletionContext,
  type CompletionResult,
  startCompletion,
} from '@codemirror/autocomplete'
import type { EditorState, TransactionSpec } from '@codemirror/state'
import type { EditorView } from '@codemirror/view'
import { parentDe } from '../chemins'
import { nomAffiche, texteLien } from '../liens'
import { t as tr, type Cle } from '../i18n'
import { appareilTactile } from './photos'

export type IdCommande =
  | 'titre1'
  | 'titre2'
  | 'titre3'
  | 'puce'
  | 'numero'
  | 'case'
  | 'citation'
  | 'code'
  | 'tableau'
  | 'separateur'
  | 'lien'
  | 'dessin'
  | 'image'
  | 'photo'
  | 'drawio'
  | 'texteRiche'

export interface Commande {
  id: IdCommande
  /** Clé du libellé (traduit à l'affichage du menu). */
  libelle: Cle
  /** Syntaxe affichée à côté du libellé. */
  detail?: string
  /** Clé des mots-clés (traduits) qui retrouvent aussi la commande. */
  motsCles?: Cle
  /** Indisponible pour l'instant (affichée grisée). */
  bientot?: boolean
  /** Proposée seulement sur appareil tactile (téléphone, tablette : appareil photo probable). */
  tactile?: boolean
}

export const COMMANDES: readonly Commande[] = [
  { id: 'titre1', libelle: 'commande.titre1', detail: '#' },
  { id: 'titre2', libelle: 'commande.titre2', detail: '##' },
  { id: 'titre3', libelle: 'commande.titre3', detail: '###' },
  { id: 'puce', libelle: 'commande.puce', detail: '-' },
  { id: 'numero', libelle: 'commande.numero', detail: '1.' },
  { id: 'case', libelle: 'commande.case', detail: '- [ ]' },
  { id: 'citation', libelle: 'commande.citation', detail: '>' },
  { id: 'code', libelle: 'commande.code', detail: '```' },
  { id: 'tableau', libelle: 'commande.tableau' },
  { id: 'separateur', libelle: 'commande.separateur', detail: '---' },
  { id: 'lien', libelle: 'commande.lien', detail: '[[ ]]' },
  { id: 'dessin', libelle: 'commande.dessin', motsCles: 'commande.motsClesDessin' },
  { id: 'image', libelle: 'commande.image', motsCles: 'commande.motsClesImage' },
  { id: 'photo', libelle: 'commande.photo', tactile: true },
  { id: 'drawio', libelle: 'commande.drawio', motsCles: 'commande.motsClesDrawio' },
  { id: 'texteRiche', libelle: 'commande.texteRiche', motsCles: 'commande.motsClesTexteRiche' },
]

const PREFIXES: Partial<Record<IdCommande, string>> = {
  titre1: '# ',
  titre2: '## ',
  titre3: '### ',
  puce: '- ',
  numero: '1. ',
  case: '- [ ] ',
  citation: '> ',
}

/** Préfixe de bloc déjà présent en début de ligne (titre, liste, case, citation). */
const PREFIXE_EXISTANT = /^(\s*)(?:#{1,6}\s+|[-*+]\s+\[[ xX]\]\s+|[-*+]\s+|\d+[.)]\s+|>\s?)?/

/**
 * Transaction appliquant une commande synchrone du menu « / ».
 * `[from, to)` couvre « /texte-tapé » (supprimé). Renvoie null pour les
 * commandes qui demandent une action (dessin, image, draw.io).
 */
export function appliquerCommande(state: EditorState, id: IdCommande, from: number, to: number): TransactionSpec | null {
  const ligne = state.doc.lineAt(from)
  const avant = ligne.text.slice(0, from - ligne.from)
  const apres = ligne.text.slice(to - ligne.from)
  const prefixe = PREFIXES[id]
  if (prefixe !== undefined) {
    // Préfixe de bloc : placé en début de ligne (après l'indentation), en
    // remplaçant un préfixe de bloc existant ; le « /texte » disparaît.
    const texteSans = avant + apres
    const m = PREFIXE_EXISTANT.exec(texteSans)
    const indentation = m?.[1] ?? ''
    const reste = texteSans.slice(m?.[0].length ?? 0)
    const nouveau = indentation + prefixe + reste
    const curseur = ligne.from + indentation.length + prefixe.length + Math.max(0, avant.length - (m?.[0].length ?? 0))
    return {
      changes: { from: ligne.from, to: ligne.to, insert: nouveau },
      selection: { anchor: Math.min(curseur, ligne.from + nouveau.length) },
    }
  }
  // Blocs sur leurs propres lignes : saut de ligne ajouté si la ligne n'est pas vide.
  const debutBloc = avant.trim() === '' ? '' : '\n'
  const finBloc = apres.trim() === '' ? '' : '\n'
  switch (id) {
    case 'code': {
      const insert = `${debutBloc}\`\`\`\n\n\`\`\`${finBloc}`
      return { changes: { from, to, insert }, selection: { anchor: from + debutBloc.length + 3 } }
    }
    case 'tableau': {
      const c1 = tr('commande.colonne', { n: '1' })
      const c2 = tr('commande.colonne', { n: '2' })
      const tete = `| ${c1} | ${c2} |\n| ${'-'.repeat(c1.length)} | ${'-'.repeat(c2.length)} |\n| `
      const insert = `${debutBloc}${tete} |  |${finBloc || '\n'}`
      return { changes: { from, to, insert }, selection: { anchor: from + debutBloc.length + tete.length } }
    }
    case 'separateur': {
      const insert = `${debutBloc}---\n`
      return { changes: { from, to, insert }, selection: { anchor: from + insert.length } }
    }
    case 'lien':
      return { changes: { from, to, insert: '[[]]' }, selection: { anchor: from + 2 } }
    default:
      return null
  }
}

/** Actions de l'éditeur qui demandent le serveur ou l'utilisateur. */
export interface ActionsEditeur {
  /** Crée un dessin à côté de la note ; renvoie le texte du lien, ou null si annulé. */
  nouveauDessin: () => Promise<string | null>
  /** Crée un diagramme draw.io à côté de la note ; renvoie le texte du lien, ou null si annulé. */
  nouveauDiagramme: () => Promise<string | null>
  /** Ouvre le sélecteur de fichier puis téléverse ; renvoie les textes de liens. */
  choisirImages: () => Promise<string[]>
  /** Ouvre l'appareil photo puis téléverse la photo ; renvoie les textes de liens. */
  prendrePhoto: () => Promise<string[]>
  /** Message d'information ou d'erreur. */
  avis: (message: string) => void
  /**
   * Éditeur qui affiche actuellement la note (il remplace celui d'où l'action est
   * partie si ce dernier a été fermé entre-temps, ex. rechargement complet).
   */
  vueCourante?: () => EditorView | null
  /**
   * Ouvre l'éditeur de texte enrichi : son contenu remplacera `[from, to)`
   * (texte sélectionné, pré-rempli) ou s'insérera à `from` si `from === to`.
   */
  texteRiche?: (view: EditorView, from: number, to: number) => void
}

/** Insère `![[x]]` (un par ligne) à la position courante. */
export function insererIntegrations(view: EditorView, liens: string[], pos?: number) {
  if (liens.length === 0) return
  const p = pos ?? view.state.selection.main.head
  const texte = liens.map((l) => `![[${l}]]`).join('\n')
  view.dispatch({ changes: { from: p, insert: texte }, selection: { anchor: p + texte.length }, userEvent: 'input' })
}

/** Entrées du menu « / » proposées sur cet appareil (« Prendre une photo » : tactile seulement). */
export function commandesVisibles(tactile: boolean): readonly Commande[] {
  return tactile ? COMMANDES : COMMANDES.filter((c) => !c.tactile)
}

/** Minuscules sans accents. */
const normaliser = (s: string) => s.normalize('NFD').replace(/\p{M}/gu, '').toLowerCase()
const mots = (s: string) => normaliser(s).split(/[^\p{L}\p{N}]+/u).filter((m) => m !== '')

/**
 * Pertinence d'une commande pour le texte tapé après « / » (0 = écartée) :
 * mot du libellé identique (5) ou qui commence par le texte (4), mot-clé
 * identique (3) ou qui commence par le texte (2), texte contenu ailleurs (1),
 * lettres dans l'ordre (0,5). « draw » met ainsi « draw.io » avant
 * « Excalidraw » (où « draw » n'est qu'à l'intérieur d'un mot).
 */
export function pertinenceCommande(libelle: string, motsCles: string, requete: string): number {
  const q = normaliser(requete.trim())
  if (q === '') return 1
  const ml = mots(libelle)
  const mc = mots(motsCles)
  if (ml.includes(q)) return 5
  if (ml.some((m) => m.startsWith(q))) return 4
  if (mc.includes(q)) return 3
  if (mc.some((m) => m.startsWith(q))) return 2
  const tout = `${normaliser(libelle)} ${normaliser(motsCles)}`
  if (tout.includes(q)) return 1
  let i = 0
  for (const c of normaliser(libelle)) if (c === q[i]) i++
  return i === q.length ? 0.5 : 0
}

/** Commandes retenues pour le texte tapé, des plus pertinentes aux moins (ordre du menu à égalité). */
export function classerCommandes(commandes: readonly Commande[], requete: string): Commande[] {
  return commandes
    .map((c, i) => ({ c, i, p: pertinenceCommande(tr(c.libelle), c.motsCles ? tr(c.motsCles) : '', requete) }))
    .filter((x) => x.p > 0)
    .sort((a, b) => b.p - a.p || a.i - b.i)
    .map((x) => x.c)
}

/** Source de complétion du menu « / » (en début de ligne ou après un espace). */
export function sourceCommandes(actions: () => ActionsEditeur, tactile: () => boolean = appareilTactile) {
  return (ctx: CompletionContext): CompletionResult | null => {
    const ligne = ctx.state.doc.lineAt(ctx.pos)
    const avant = ligne.text.slice(0, ctx.pos - ligne.from)
    const m = /(^|\s)\/([\p{L}\p{N}]*)$/u.exec(avant)
    if (!m) return null
    // Pas dans un bloc de code.
    const slash = ctx.pos - (m[2] ?? '').length - 1
    const classees = classerCommandes(commandesVisibles(tactile()), m[2] ?? '')
    const options: Completion[] = classees.map((c) => ({
      label: tr(c.libelle),
      detail: c.detail,
      type: c.bientot ? 'bientot' : 'commande',
      apply: (view: EditorView, _c: Completion, from: number, to: number) => {
        const debut = from - 1 // le « / »
        if (c.bientot) {
          actions().avis(tr('commande.bientot'))
          return
        }
        const spec = appliquerCommande(view.state, c.id, debut, to)
        if (spec) {
          view.dispatch({ ...spec, userEvent: 'input.complete' })
          if (c.id === 'lien' || c.id === 'code') startCompletion(view)
          return
        }
        view.dispatch({ changes: { from: debut, to }, selection: { anchor: debut }, userEvent: 'input.complete' })
        const a = actions()
        if (c.id === 'texteRiche') {
          a.texteRiche?.(view, debut, debut)
          return
        }
        const tache =
          c.id === 'dessin'
            ? a.nouveauDessin().then((l) => (l ? [l] : []))
            : c.id === 'drawio'
              ? a.nouveauDiagramme().then((l) => (l ? [l] : []))
              : c.id === 'photo'
                ? a.prendrePhoto()
                : a.choisirImages()
        tache
          .then((liens) => {
            if (liens.length === 0) return
            // Éditeur fermé pendant l'opération : dispatch sur une vue détruite = texte perdu sans bruit.
            if (view.dom.isConnected) return insererIntegrations(view, liens)
            const autre = actions().vueCourante?.()
            if (autre && autre.dom.isConnected) insererIntegrations(autre, liens)
            else a.avis(tr('editeur.lienNonInsere', { liens: liens.map((l) => `![[${l}]]`).join(' ') }))
          })
          .catch((e: unknown) => a.avis(e instanceof Error ? e.message : String(e)))
      },
    }))
    // Filtrage et ordre faits ici (classerCommandes) : la source est réinterrogée à chaque frappe.
    return { from: slash + 1, options, filter: false }
  }
}

/** Source de complétion des liens `[[…` : notes et fichiers du dossier des notes. */
export function sourceLiens(fichiers: () => readonly string[]) {
  return (ctx: CompletionContext): CompletionResult | null => {
    const m = ctx.matchBefore(/\[\[[^[\]|#\n]*$/)
    if (!m) return null
    const from = m.from + 2
    const liste = fichiers()
    const apres = ctx.state.doc.sliceString(ctx.pos, ctx.pos + 2)
    const options: Completion[] = liste.map((chemin) => ({
      label: nomAffiche(chemin),
      detail: parentDe(chemin) || tr('commande.racine'),
      type: chemin.toLowerCase().endsWith('.md') ? 'note' : 'fichier',
      apply: (view: EditorView, _c: Completion, f: number, t: number) => {
        const texte = texteLien(chemin, liste)
        const fin = apres === ']]' ? '' : ']]'
        view.dispatch({
          changes: { from: f, to: t, insert: texte + fin },
          selection: { anchor: f + texte.length + 2 },
          userEvent: 'input.complete',
        })
      },
    }))
    return { from, options, validFor: /^[^[\]|#\n]*$/ }
  }
}

/**
 * Choix d'un langage après « ``` » : le nom est écrit à la place de ce qui a
 * été tapé, puis le curseur passe sur la ligne suivante si elle est vide
 * (l'intérieur du bloc créé par le menu « / »). Rien d'autre n'est modifié.
 */
export function insererLangage(state: EditorState, langage: string, from: number, to: number): TransactionSpec {
  const ligne = state.doc.lineAt(from)
  const finLigne = ligne.to + (langage.length - (to - from))
  let curseur = from + langage.length
  if (state.doc.sliceString(to, ligne.to).trim() === '' && ligne.number < state.doc.lines) {
    const suivante = state.doc.line(ligne.number + 1)
    if (suivante.text.trim() === '') curseur = finLigne + 1 + (suivante.to - suivante.from)
  }
  return { changes: { from, to, insert: langage }, selection: { anchor: curseur } }
}

const appliquerLangage = (view: EditorView, c: Completion, from: number, to: number) => {
  view.dispatch({ ...insererLangage(view.state, c.label, from, to), userEvent: 'input.complete' })
}

/** Source de complétion des langages après « ``` ». */
export function sourceLangages(noms: () => readonly string[]) {
  return (ctx: CompletionContext): CompletionResult | null => {
    const ligne = ctx.state.doc.lineAt(ctx.pos)
    const avant = ligne.text.slice(0, ctx.pos - ligne.from)
    const m = /^\s*(```|~~~)([\w+#-]*)$/.exec(avant)
    if (!m) return null
    if (!ctx.explicit && (m[2] ?? '') === '' && ctx.state.doc.sliceString(ctx.pos, ligne.to).trim() !== '') return null
    return {
      from: ctx.pos - (m[2] ?? '').length,
      options: noms().map((n) => ({ label: n, type: 'langage', apply: appliquerLangage })),
      validFor: /^[\w+#-]*$/,
    }
  }
}
