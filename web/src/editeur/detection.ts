// Repérages purs pour l'affichage des intégrations (images, dessins, PDF) et des
// propriétés (frontmatter) dans l'éditeur. Aucune dépendance au DOM : ces
// fonctions lisent le texte et calculent des PLAGES à décorer, sans jamais
// modifier le document.

import type { Text } from '@codemirror/state'
import { aUnSchema, decouperLien, genreIntegration, largeurDemandee } from '../liens'
import { separerFrontmatter } from '../lecture/rendu'
import { finFrontmatter, liensWikiDeLigne } from './apercu'
import { dansCommentaire, zonesCommentaires } from './commentaires'

/** Genres affichés sous forme de bloc dans l'éditeur. */
export type GenreBloc = 'image' | 'dessin' | 'pdf'

export interface IntegrationTrouvee {
  /** Positions absolues de la syntaxe complète (`![[…]]` ou `![…](…)`). */
  from: number
  to: number
  /** Cible à résoudre (nom ou chemin, sans « #… » ni « |… »). */
  cible: string
  /** Largeur demandée (`|300`), null sinon. */
  largeur: number | null
  /** Texte alternatif / légende ("" s'il n'y en a pas). */
  legende: string
}

/** Genre de bloc d'un nom de fichier (null : non affiché, ex. note intégrée). */
export function genreBloc(chemin: string): GenreBloc | null {
  const g = genreIntegration(chemin)
  if (g === 'image' || g === 'drawio') return 'image'
  if (g === 'dessin') return 'dessin'
  if (g === 'pdf') return 'pdf'
  return null
}

/** Plages de code en ligne (`…`) d'une ligne, en positions relatives. */
function plagesCodeEnLigne(texte: string): { from: number; to: number }[] {
  const res: { from: number; to: number }[] = []
  if (!texte.includes('`')) return res
  for (const m of texte.matchAll(/(`+).*?\1/g)) {
    const from = m.index ?? 0
    res.push({ from, to: from + m[0].length })
  }
  return res
}

/** Cible relative d'une image Markdown (`![](Dossier/a%20b.png)`), ou null. */
export function cibleImageMarkdown(src: string): string | null {
  let s = src.trim()
  if (s.startsWith('<') && s.endsWith('>')) s = s.slice(1, -1).trim()
  if (s === '' || aUnSchema(s) || s.startsWith('#')) return null
  let cible = s.split('#')[0] ?? ''
  try {
    cible = decodeURIComponent(cible)
  } catch {
    // Pas encodé : gardé tel quel.
  }
  cible = cible.replace(/^\.\//, '').trim()
  return cible === '' ? null : cible
}

const REGEX_IMAGE_MD = /!\[([^\]\n]*)\]\(\s*(<[^>\n]+>|[^)\s]+)(?:\s+"[^"\n]*")?\s*\)/g

/**
 * Intégrations affichables d'une ligne (positions absolues à partir de `debut`).
 * Les intégrations de notes (`![[Note]]`), les images externes et tout ce qui
 * est dans du code en ligne sont ignorés.
 */
export function integrationsDeLigne(texte: string, debut: number): IntegrationTrouvee[] {
  if (!texte.includes('![')) return []
  const code = plagesCodeEnLigne(texte)
  const dansCode = (from: number, to: number) => code.some((z) => from < z.to && to > z.from)
  const res: IntegrationTrouvee[] = []
  for (const l of liensWikiDeLigne(texte, 0)) {
    if (!l.integration || dansCode(l.from, l.to)) continue
    const { cible, alias } = decouperLien(l.interieur)
    if (cible === '' || genreBloc(cible) === null) continue
    const largeur = largeurDemandee(alias)
    res.push({
      from: debut + l.from,
      to: debut + l.to,
      cible,
      largeur,
      legende: alias !== null && largeur === null ? alias : '',
    })
  }
  for (const m of texte.matchAll(REGEX_IMAGE_MD)) {
    const from = m.index ?? 0
    const to = from + m[0].length
    if (dansCode(from, to)) continue
    const cible = cibleImageMarkdown(m[2] ?? '')
    if (cible === null || genreBloc(cible) === null) continue
    const alt = m[1] ?? ''
    const barre = alt.lastIndexOf('|')
    const largeur = barre >= 0 ? largeurDemandee(alt.slice(barre + 1)) : null
    res.push({
      from: debut + from,
      to: debut + to,
      cible,
      largeur,
      legende: largeur !== null ? alt.slice(0, barre) : alt,
    })
  }
  return res.sort((a, b) => a.from - b.from)
}

/** Les intégrations recouvrent-elles toute la ligne (hors espaces) ? */
export function ligneSeulementIntegrations(texte: string, debut: number, liste: readonly IntegrationTrouvee[]): boolean {
  if (liste.length === 0) return false
  let reste = ''
  let pos = 0
  for (const i of liste) {
    reste += texte.slice(pos, i.from - debut)
    pos = i.to - debut
  }
  reste += texte.slice(pos)
  return reste.trim() === ''
}

export interface LigneIntegrations {
  /** Début et fin de la ligne (sans le saut de ligne). */
  from: number
  to: number
  integrations: IntegrationTrouvee[]
  /** Vrai si la ligne ne contient que des intégrations (et des espaces). */
  seule: boolean
}

/**
 * Lignes du document portant des intégrations affichables, hors frontmatter
 * et hors blocs de code délimités (``` ou ~~~).
 */
export function integrationsDuDocument(doc: Text): LigneIntegrations[] {
  const fm = finFrontmatter(doc)
  const res: LigneIntegrations[] = []
  const commentaires = zonesCommentaires(doc.toString())
  let pos = 0
  let cloture: string | null = null
  for (const iter = doc.iterLines(); !iter.next().done; ) {
    const texte = iter.value
    const debut = pos
    pos += texte.length + 1
    if (fm > 0 && debut <= fm) continue
    const barriere = /^ {0,3}(`{3,}|~{3,})/.exec(texte)
    if (cloture !== null) {
      if (barriere && barriere[1]![0] === cloture[0] && barriere[1]!.length >= cloture.length && texte.trim() === barriere[1])
        cloture = null
      continue
    }
    if (barriere) {
      cloture = barriere[1]!
      continue
    }
    const toutes = integrationsDeLigne(texte, debut)
    // Une intégration placée dans un commentaire « %% … %% » n'est pas affichée.
    const liste = commentaires.length === 0 ? toutes : toutes.filter((i) => !dansCommentaire(commentaires, i.from, i.to))
    if (liste.length === 0) continue
    res.push({
      from: debut,
      to: debut + texte.length,
      integrations: liste,
      seule: liste.length === toutes.length && ligneSeulementIntegrations(texte, debut, liste),
    })
  }
  return res
}

// --- Propriétés (frontmatter) ------------------------------------------------------------

export interface ProprieteAffichee {
  cle: string
  valeurs: string[]
  /** Fin de la ligne de la clé (où placer le curseur au clic). */
  pos: number
}

export interface ProprietesDocument {
  /** Fin (exclue) du bloc, comme finFrontmatter. */
  fin: number
  /** null : YAML non analysable simplement (affichage brut conservé). */
  proprietes: ProprieteAffichee[] | null
}

/** Propriétés du frontmatter, lues par l'analyseur de la vue lecture. */
export function proprietesDuDocument(doc: Text): ProprietesDocument | null {
  const fin = finFrontmatter(doc)
  if (fin === 0) return null
  const { frontmatter } = separerFrontmatter(doc.sliceString(0, fin) + '\n')
  const props = frontmatter?.proprietes ?? null
  if (props === null) return { fin, proprietes: null }
  // Positions des lignes « clé: » (même règle que l'analyseur, même ordre).
  const positions: number[] = []
  const derniere = doc.lineAt(fin).number
  for (let n = 2; n < derniere; n++) {
    const l = doc.line(n)
    if (/^([^\s:#][^:]*):(?:\s+(.*)|\s*)$/.test(l.text)) positions.push(l.to)
  }
  if (positions.length !== props.length) return { fin, proprietes: null }
  return {
    fin,
    proprietes: props.map(([cle, valeurs], i) => ({ cle, valeurs: [...valeurs], pos: positions[i]! })),
  }
}

/** Découpe une valeur en texte et liens `[[…]]` (pour les rendre cliquables). */
export function morceauxValeur(valeur: string): ({ texte: string } | { lien: string; texte: string })[] {
  const res: ({ texte: string } | { lien: string; texte: string })[] = []
  let pos = 0
  for (const l of liensWikiDeLigne(valeur, 0)) {
    if (l.integration) continue
    if (l.from > pos) res.push({ texte: valeur.slice(pos, l.from) })
    const { cible, sousPartie, alias } = decouperLien(l.interieur)
    res.push({ lien: l.interieur, texte: alias ?? (sousPartie ? `${cible} › ${sousPartie}` : cible) })
    pos = l.to
  }
  if (pos < valeur.length) res.push({ texte: valeur.slice(pos) })
  return res
}

// --- Plan des blocs à afficher -------------------------------------------------------------

export type Resolutions = ReadonlyMap<string, string | null>

export interface ElementBloc {
  cible: string
  /** Chemin résolu, ou null si la cible est introuvable. */
  chemin: string | null
  genre: GenreBloc
  largeur: number | null
  legende: string
}

export type Bloc =
  | { type: 'remplace'; from: number; to: number; elements: ElementBloc[] }
  | { type: 'apres'; pos: number; elements: ElementBloc[] }
  | { type: 'proprietes'; from: number; to: number; proprietes: ProprieteAffichee[] }

export interface Plages {
  from: number
  to: number
}

/**
 * Plan des blocs à afficher (fonction pure). Une ligne « active » (touchée par
 * la sélection d'un éditeur qui a le focus) garde sa syntaxe visible, l'image
 * s'affiche dessous ; sinon une ligne faite uniquement d'intégrations est
 * remplacée visuellement par les images. Les cibles pas encore résolues ne
 * donnent aucun bloc (pas de « Introuvable » fugace).
 */
export function planDesBlocs(
  lignes: readonly LigneIntegrations[],
  proprietes: ProprietesDocument | null,
  resolutions: Resolutions,
  selection: readonly Plages[],
  focus: boolean,
): Bloc[] {
  const touche = (from: number, to: number) => focus && selection.some((r) => r.from <= to && r.to >= from)
  const blocs: Bloc[] = []
  if (proprietes && proprietes.proprietes !== null && !touche(0, proprietes.fin)) {
    blocs.push({ type: 'proprietes', from: 0, to: proprietes.fin, proprietes: proprietes.proprietes })
  }
  for (const l of lignes) {
    const elements: ElementBloc[] = []
    let complet = true
    for (const i of l.integrations) {
      if (!resolutions.has(i.cible)) {
        complet = false
        continue
      }
      const chemin = resolutions.get(i.cible) ?? null
      const genre = (chemin !== null ? genreBloc(chemin) : null) ?? genreBloc(i.cible)
      if (genre === null) continue
      elements.push({ cible: i.cible, chemin, genre, largeur: i.largeur, legende: i.legende })
    }
    if (elements.length === 0) continue
    if (l.seule && complet && !touche(l.from, l.to)) blocs.push({ type: 'remplace', from: l.from, to: l.to, elements })
    else blocs.push({ type: 'apres', pos: l.to, elements })
  }
  return blocs
}
