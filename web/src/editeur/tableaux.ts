// Tableaux Markdown (GFM) dans l'éditeur : analyse et opérations PURES.
//
// - L'analyse suit les règles de la vue lecture (markdown-it) : ligne d'en-tête
//   contenant au moins une barre « | », ligne de séparation (`---`, `:--`,
//   `:-:`, `--:`) avec le même nombre de cellules, puis les lignes jusqu'à une
//   ligne vide ou le début d'un autre bloc (titre, citation, liste, séparateur,
//   bloc de code). Barres de bord facultatives, `\|` échappé. Comme dans GFM,
//   une barre non échappée sépare les cellules même dans du code en ligne
//   (écrire `\|` pour la garder dans la cellule).
// - Les opérations ne modifient rien : elles renvoient des modifications de
//   texte (positions absolues) limitées aux lignes du tableau, et la sélection
//   à appliquer ensuite. Aucune n'est appelée sans action de l'utilisateur.

// --- Lignes du texte ------------------------------------------------------------------------

import { t as trad } from '../i18n'

export interface LigneTexte {
  /** Texte de la ligne, sans la fin de ligne. */
  texte: string
  /** Position absolue du début de la ligne. */
  from: number
  /** Fin de ligne qui suit ('\n', '\r\n' ou '' pour la dernière ligne). */
  sep: string
}

/** Découpe un texte en lignes en conservant les fins de ligne (LF ou CRLF). */
export function lignesDuTexte(texte: string): LigneTexte[] {
  const res: LigneTexte[] = []
  let pos = 0
  for (;;) {
    const i = texte.indexOf('\n', pos)
    if (i < 0) {
      res.push({ texte: texte.slice(pos), from: pos, sep: '' })
      return res
    }
    const crlf = i > pos && texte.charCodeAt(i - 1) === 13
    res.push({ texte: texte.slice(pos, crlf ? i - 1 : i), from: pos, sep: crlf ? '\r\n' : '\n' })
    pos = i + 1
  }
}

// --- Modèle ---------------------------------------------------------------------------------

export type Alignement = 'gauche' | 'centre' | 'droite' | null

export interface Cellule {
  /** Segment brut entre deux barres (positions absolues, espaces compris). */
  debut: number
  fin: number
  /** Contenu sans les espaces qui l'entourent ; cellule vide : from = to (point d'insertion). */
  from: number
  to: number
  /** Contenu brut (Markdown, `\|` compris), sans les espaces autour. */
  texte: string
}

export type GenreLigne = 'entete' | 'separateur' | 'corps'

export interface LigneTableau {
  genre: GenreLigne
  texte: string
  from: number
  to: number
  sep: string
  /** Début et fin (absolus) de la partie utile : sans l'indentation ni les espaces finaux. */
  debutCoeur: number
  finCoeur: number
  bordGauche: boolean
  bordDroit: boolean
  cellules: Cellule[]
}

export interface Tableau {
  /** Début de la ligne d'en-tête et fin (fin de ligne exclue) de la dernière ligne. */
  from: number
  to: number
  /** [0] en-tête, [1] séparation, puis les lignes du corps. */
  lignes: LigneTableau[]
  alignements: Alignement[]
  /** Nombre de colonnes (celui de l'en-tête). */
  colonnes: number
  /** Fin de ligne à utiliser pour les lignes ajoutées. */
  sep: string
}

// --- Analyse ----------------------------------------------------------------------------------

const estBlanc = (c: string | undefined) => c !== undefined && /\s/.test(c)

/** Largeur de l'indentation (une tabulation va au multiple de 4 suivant) et longueur en caractères. */
function indentation(texte: string): { colonnes: number; longueur: number } {
  let colonnes = 0
  let i = 0
  for (; i < texte.length; i++) {
    const c = texte[i]
    if (c === ' ') colonnes++
    else if (c === '\t') colonnes += 4 - (colonnes % 4)
    else break
  }
  return { colonnes, longueur: i }
}

/** Découpe une ligne en cellules (positions absolues à partir de `from`). */
export function decouperLigne(
  texte: string,
  from: number,
  genre: GenreLigne,
): LigneTableau {
  let d = 0
  while (d < texte.length && estBlanc(texte[d])) d++
  let f = texte.length
  while (f > d && estBlanc(texte[f - 1])) f--
  const barres: number[] = []
  for (let i = d; i < f; i++) {
    if (texte[i] === '|' && !(i > d && texte[i - 1] === '\\')) barres.push(i)
  }
  const segments: [number, number][] = []
  let debut = d
  for (const b of barres) {
    segments.push([debut, b])
    debut = b + 1
  }
  segments.push([debut, f])
  let bordGauche = false
  let bordDroit = false
  const premier = segments[0]
  if (premier && premier[0] === premier[1]) {
    segments.shift()
    bordGauche = true
  }
  const dernier = segments[segments.length - 1]
  if (dernier && dernier[0] === dernier[1]) {
    segments.pop()
    bordDroit = true
  }
  const cellules = segments.map(([a, b]): Cellule => {
    let x = a
    while (x < b && estBlanc(texte[x])) x++
    let y = b
    while (y > x && estBlanc(texte[y - 1])) y--
    if (x === y) {
      const p = a + Math.min(1, b - a)
      return { debut: from + a, fin: from + b, from: from + p, to: from + p, texte: '' }
    }
    return { debut: from + a, fin: from + b, from: from + x, to: from + y, texte: texte.slice(x, y) }
  })
  return {
    genre,
    texte,
    from,
    to: from + texte.length,
    sep: '',
    debutCoeur: from + d,
    finCoeur: from + f,
    bordGauche,
    bordDroit,
    cellules,
  }
}

/** Alignements d'une ligne de séparation, ou null si ce n'en est pas une. */
export function alignementsSeparateur(texte: string): Alignement[] | null {
  const ind = indentation(texte)
  if (ind.colonnes >= 4) return null
  const s = texte.slice(ind.longueur)
  if (s.length < 2) return null
  const c0 = s[0]!
  const c1 = s[1]!
  if (!'|-:'.includes(c0)) return null
  if (!'|-:'.includes(c1) && c1 !== ' ' && c1 !== '\t') return null
  if (c0 === '-' && (c1 === ' ' || c1 === '\t')) return null
  if (!/^[|\-: \t]*$/.test(s)) return null
  const morceaux = s.split('|')
  const res: Alignement[] = []
  for (let i = 0; i < morceaux.length; i++) {
    const t = morceaux[i]!.trim()
    if (t === '') {
      if (i === 0 || i === morceaux.length - 1) continue
      return null
    }
    if (!/^:?-+:?$/.test(t)) return null
    const g = t.startsWith(':')
    const dr = t.endsWith(':')
    res.push(g && dr ? 'centre' : dr ? 'droite' : g ? 'gauche' : null)
  }
  return res
}

const BARRIERE = /^(`{3,}|~{3,})(.*)$/

/** Barrière de bloc de code (``` ou ~~~) en début de ligne, ou null. */
function barriere(texte: string): string | null {
  const ind = indentation(texte)
  if (ind.colonnes >= 4) return null
  const m = BARRIERE.exec(texte.slice(ind.longueur))
  if (!m) return null
  const marque = m[1]!
  if (marque[0] === '`' && m[2]!.includes('`')) return null
  return marque
}

/** La ligne commence-t-elle un autre bloc (fin du tableau) ? */
function termineTableau(texte: string): boolean {
  const ind = indentation(texte)
  if (ind.colonnes >= 4) return true
  const s = texte.slice(ind.longueur)
  if (s.trim() === '') return true
  if (barriere(texte) !== null) return true
  if (s.startsWith('>')) return true
  if (/^#{1,6}(?:[ \t]|$)/.test(s)) return true
  if (/^([-*_])(?:[ \t]*\1){2,}[ \t]*$/.test(s)) return true
  if (/^(?:[-*+]|\d{1,9}[.)])(?:[ \t]|$)/.test(s)) return true
  return false
}

/** Fin (index de ligne exclu) du frontmatter, ou 0. */
function lignesFrontmatter(lignes: readonly LigneTexte[]): number {
  if (lignes.length < 2 || !/^---\s*$/.test(lignes[0]!.texte)) return 0
  const max = Math.min(lignes.length, 500)
  for (let n = 1; n < max; n++) if (/^(---|\.\.\.)\s*$/.test(lignes[n]!.texte)) return n + 1
  return 0
}

/** Tableau commençant à la ligne `i` (en-tête), ou null. */
function tableauA(lignes: readonly LigneTexte[], i: number): Tableau | null {
  const tete = lignes[i]
  const sous = lignes[i + 1]
  if (!tete || !sous) return null
  const alignements = alignementsSeparateur(sous.texte)
  if (!alignements || alignements.length === 0) return null
  if (indentation(tete.texte).colonnes >= 4 || !tete.texte.includes('|')) return null
  const entete = decouperLigne(tete.texte, tete.from, 'entete')
  if (entete.cellules.length !== alignements.length) return null
  const res: LigneTableau[] = [
    { ...entete, sep: tete.sep },
    { ...decouperLigne(sous.texte, sous.from, 'separateur'), sep: sous.sep },
  ]
  for (let j = i + 2; j < lignes.length; j++) {
    const l = lignes[j]!
    if (termineTableau(l.texte)) break
    res.push({ ...decouperLigne(l.texte, l.from, 'corps'), sep: l.sep })
  }
  const derniere = res[res.length - 1]!
  return {
    from: tete.from,
    to: derniere.to,
    lignes: res,
    alignements,
    colonnes: alignements.length,
    sep: res.find((l) => l.sep !== '')?.sep ?? '\n',
  }
}

/** Tableaux du document, hors frontmatter et hors blocs de code délimités. */
export function tableauxDuTexte(lignes: readonly LigneTexte[]): Tableau[] {
  const res: Tableau[] = []
  let cloture: string | null = null
  for (let i = lignesFrontmatter(lignes); i < lignes.length; i++) {
    const texte = lignes[i]!.texte
    const b = barriere(texte)
    if (cloture !== null) {
      if (b && b[0] === cloture[0] && b.length >= cloture.length && texte.trim() === b) cloture = null
      continue
    }
    if (b) {
      cloture = b
      continue
    }
    if (!texte.includes('|')) continue
    const t = tableauA(lignes, i)
    if (t) {
      res.push(t)
      i += t.lignes.length - 1
    }
  }
  return res
}

/** Tableau contenant la position `pos` (bornes comprises). */
export function tableauEn(tableaux: readonly Tableau[], pos: number): Tableau | null {
  return tableaux.find((t) => t.from <= pos && pos <= t.to) ?? null
}

/** Index de la ligne du tableau contenant `pos`. */
export function ligneEn(t: Tableau, pos: number): number {
  const i = t.lignes.findIndex((l) => l.from <= pos && pos <= l.to)
  return i < 0 ? (pos < t.from ? 0 : t.lignes.length - 1) : i
}

/** Index de la cellule contenant `pos` (-1 : avant la première cellule). */
export function colonneEn(l: LigneTableau, pos: number): number {
  const c = l.cellules
  if (c.length === 0) return -1
  if (pos < c[0]!.debut) return -1
  for (let k = 0; k < c.length; k++) if (pos <= c[k]!.fin) return k
  return c.length - 1
}

// --- Affichage --------------------------------------------------------------------------------

export interface CelluleAffichee {
  /** Contenu brut (Markdown). */
  texte: string
  /** Position du curseur au clic, relative au début du tableau. */
  pos: number
  /** Parties de `texte` [début, fin) qui sont des commentaires « %% … %% » (absent : aucune). */
  commentaires?: [number, number][]
}

export interface TableauAffiche {
  alignements: Alignement[]
  entete: CelluleAffichee[]
  corps: CelluleAffichee[][]
}

/** Contenu à afficher (autant de cellules par ligne que de colonnes, comme la vue lecture). */
export function tableauAffiche(t: Tableau, commentaires: readonly (readonly [number, number])[] = []): TableauAffiche {
  const cellules = (l: LigneTableau): CelluleAffichee[] =>
    Array.from({ length: t.colonnes }, (_v, k) => {
      const c = l.cellules[k]
      if (!c) return { texte: '', pos: l.to - t.from }
      const res: CelluleAffichee = { texte: c.texte, pos: c.to - t.from }
      const dans: [number, number][] = []
      for (const [a, b] of commentaires) {
        if (b > c.from && a < c.to) dans.push([Math.max(a, c.from) - c.from, Math.min(b, c.to) - c.from])
      }
      if (dans.length > 0) res.commentaires = dans
      return res
    })
  return {
    alignements: t.alignements,
    entete: cellules(t.lignes[0]!),
    corps: t.lignes.slice(2).map(cellules),
  }
}

export type Morceau =
  | { genre: 'texte'; texte: string }
  | { genre: 'code'; texte: string }
  | { genre: 'gras' | 'italique' | 'barre' | 'surligne'; enfants: Morceau[] }
  | { genre: 'lien'; url: string; enfants: Morceau[] }
  | { genre: 'lienInterne'; interieur: string; texte: string }

const PONCTUATION = /[!-/:-@[-`{-~]/

const DELIMITEURS: { marque: string; genre: 'gras' | 'italique' | 'barre' | 'surligne' }[] = [
  { marque: '**', genre: 'gras' },
  { marque: '__', genre: 'gras' },
  { marque: '~~', genre: 'barre' },
  { marque: '==', genre: 'surligne' },
  { marque: '*', genre: 'italique' },
  { marque: '_', genre: 'italique' },
]

const alphanum = (c: string | undefined) => c !== undefined && /[\p{L}\p{N}]/u.test(c)

/** Fermeture d'un délimiteur ouvert en `i` (index de la marque fermante), ou -1. */
function fermeture(s: string, i: number, marque: string): number {
  const debut = i + marque.length
  if (debut >= s.length || estBlanc(s[debut])) return -1
  if (marque === '_' && alphanum(s[i - 1])) return -1
  for (let j = debut + 1; j <= s.length - marque.length; j++) {
    if (s[j - 1] === '\\') continue
    if (s.startsWith(marque, j) && !estBlanc(s[j - 1])) {
      // « * » simple : ne pas fermer sur un « ** ».
      if (marque.length === 1 && (s[j + 1] === marque || s[j - 1] === marque)) continue
      if (marque === '_' && alphanum(s[j + 1])) continue
      return j
    }
  }
  return -1
}

/**
 * Découpe le contenu d'une cellule en morceaux de mise en forme simple (gras,
 * italique, barré, surligné, code, liens). Le résultat est affiché en texte
 * (textContent) : aucun HTML de la note n'est jamais interprété.
 */
export function morceauxCellule(s: string): Morceau[] {
  const res: Morceau[] = []
  let texte = ''
  const pousser = (m: Morceau) => {
    if (texte) res.push({ genre: 'texte', texte })
    texte = ''
    res.push(m)
  }
  let i = 0
  while (i < s.length) {
    const c = s[i]!
    if (c === '\\' && i + 1 < s.length && PONCTUATION.test(s[i + 1]!)) {
      texte += s[i + 1]
      i += 2
      continue
    }
    if (c === '`') {
      let n = 1
      while (s[i + n] === '`') n++
      const marque = '`'.repeat(n)
      let j = s.indexOf(marque, i + n)
      while (j >= 0 && s[j + n] === '`') {
        let k = j
        while (s[k] === '`') k++
        j = s.indexOf(marque, k)
      }
      if (j >= 0) {
        let code = s.slice(i + n, j).replaceAll('\\|', '|')
        if (code.length > 2 && code.startsWith(' ') && code.endsWith(' ') && code.trim() !== '') code = code.slice(1, -1)
        pousser({ genre: 'code', texte: code })
        i = j + n
        continue
      }
      texte += marque
      i += n
      continue
    }
    if (s.startsWith('[[', i) || s.startsWith('![[', i)) {
      const ouvre = s.startsWith('!', i) ? 3 : 2
      const ferme = s.indexOf(']]', i + ouvre)
      const interieur = ferme >= 0 ? s.slice(i + ouvre, ferme).replaceAll('\\|', '|') : ''
      if (ferme >= 0 && interieur.trim() !== '' && !/[[\]]/.test(interieur)) {
        const barre = interieur.indexOf('|')
        const cible = (barre >= 0 ? interieur.slice(0, barre) : interieur).trim()
        const alias = barre >= 0 ? interieur.slice(barre + 1).trim() : ''
        pousser({ genre: 'lienInterne', interieur, texte: alias || cible.replace(/#/, ' › ') })
        i = ferme + 2
        continue
      }
    }
    if (c === '[' || (c === '!' && s[i + 1] === '[')) {
      const ouvre = c === '!' ? i + 2 : i + 1
      const m = /^([^\]]*)\]\(\s*(<[^>]*>|[^\s)]*)(?:\s+"[^"]*")?\s*\)/.exec(s.slice(ouvre))
      if (m) {
        const libelle = m[1] ?? ''
        const url = (m[2] ?? '').replace(/^<|>$/g, '')
        if (c === '!') pousser({ genre: 'texte', texte: libelle })
        else pousser({ genre: 'lien', url, enfants: morceauxCellule(libelle || url) })
        i = ouvre + m[0].length
        continue
      }
    }
    const d = DELIMITEURS.find((x) => s.startsWith(x.marque, i))
    if (d) {
      const j = fermeture(s, i, d.marque)
      if (j >= 0) {
        pousser({ genre: d.genre, enfants: morceauxCellule(s.slice(i + d.marque.length, j)) })
        i = j + d.marque.length
        continue
      }
      texte += d.marque
      i += d.marque.length
      continue
    }
    texte += c
    i++
  }
  if (texte) res.push({ genre: 'texte', texte })
  return res
}

// --- Modifications ----------------------------------------------------------------------------

export interface Modification {
  from: number
  to: number
  insert: string
}

export interface Resultat {
  /** Modifications triées, sans chevauchement, en positions du texte d'origine. */
  changes: Modification[]
  /** Sélection dans le texte modifié. */
  selection: { anchor: number; head: number }
}

export type ResultatOuErreur = Resultat | { erreur: string }

/** Applique des modifications (triées, sans chevauchement) à un texte. */
export function appliquerModifications(texte: string, changes: readonly Modification[]): string {
  let res = ''
  let pos = 0
  for (const c of changes) {
    res += texte.slice(pos, c.from) + c.insert
    pos = c.to
  }
  return res + texte.slice(pos)
}

/** Texte des lignes du tableau tel qu'il est dans le document. */
function texteDuTableau(t: Tableau): string {
  return t.lignes.map((l, i) => l.texte + (i < t.lignes.length - 1 ? l.sep : '')).join('')
}

/** Sélection d'une cellule : son contenu, ou le point d'insertion si elle est vide. */
function selectionCellule(c: Cellule): { anchor: number; head: number } {
  return { anchor: c.from, head: c.to }
}

/** Position de la cellule (ligne, colonne) dans le texte du tableau `texte` commençant en `from`. */
function selectionDans(texte: string, from: number, ligne: number, colonne: number): { anchor: number; head: number } {
  const lignes = lignesDuTexte(texte)
  const l = lignes[Math.min(Math.max(0, ligne), lignes.length - 1)]!
  const d = decouperLigne(l.texte, from + l.from, 'corps')
  const c = d.cellules[Math.min(Math.max(0, colonne), d.cellules.length - 1)]
  return c ? selectionCellule(c) : { anchor: from + l.from + l.texte.length, head: from + l.from + l.texte.length }
}

/**
 * Modifications qui transforment les lignes du tableau en `nouvelles`, puis
 * sélection de la cellule (ligne, colonne) du résultat. Seules les lignes qui
 * changent sont touchées ; les lignes ajoutées utilisent la fin de ligne du tableau.
 */
export function versResultat(t: Tableau, nouvelles: readonly string[], ligne: number, colonne: number): Resultat {
  const anciennes = t.lignes
  const changes: Modification[] = []
  if (nouvelles.length === anciennes.length) {
    anciennes.forEach((l, i) => {
      if (l.texte !== nouvelles[i]) changes.push({ from: l.from, to: l.to, insert: nouvelles[i]! })
    })
  } else {
    const A = anciennes.length
    const N = nouvelles.length
    let p = 0
    while (p < A && p < N && anciennes[p]!.texte === nouvelles[p]) p++
    let s = 0
    while (s < A - p && s < N - p && anciennes[A - 1 - s]!.texte === nouvelles[N - 1 - s]) s++
    const milieu = nouvelles.slice(p, N - s)
    if (p < A - s) {
      let from = anciennes[p]!.from
      let to = anciennes[A - s - 1]!.to
      if (milieu.length === 0) {
        if (A - s < A) to = anciennes[A - s]!.from
        else from = anciennes[p - 1]!.to
      }
      changes.push({ from, to, insert: milieu.join(t.sep) })
    } else if (p < A) {
      changes.push({ from: anciennes[p]!.from, to: anciennes[p]!.from, insert: milieu.map((m) => m + t.sep).join('') })
    } else {
      const fin = anciennes[A - 1]!.to
      changes.push({ from: fin, to: fin, insert: milieu.map((m) => t.sep + m).join('') })
    }
  }
  const avant = texteDuTableau(t)
  const decales = changes.map((c) => ({ ...c, from: c.from - t.from, to: c.to - t.from }))
  return { changes, selection: selectionDans(appliquerModifications(avant, decales), t.from, ligne, colonne) }
}

/** Segments bruts (espaces compris) des cellules d'une ligne. */
function segments(l: LigneTableau): string[] {
  return l.cellules.map((c) => l.texte.slice(c.debut - l.from, c.fin - l.from))
}

/** Recompose une ligne à partir de nouveaux segments, en gardant indentation, bords et espaces finaux. */
function recomposer(l: LigneTableau, segs: readonly string[], forcerGauche = false): string {
  let g = l.bordGauche || forcerGauche
  let d = l.bordDroit
  if (segs.length > 0 && !g && segs[0]!.trim() === '') g = true
  if (segs.length > 0 && !d && segs[segs.length - 1]!.trim() === '') d = true
  if (segs.length <= 1 && !(g && d)) g = d = true
  const prefixe = l.texte.slice(0, l.debutCoeur - l.from)
  const suffixe = l.texte.slice(l.finCoeur - l.from)
  return prefixe + (g ? '|' : '') + segs.join('|') + (d ? '|' : '') + suffixe
}

/** Ligne vide du tableau (bords des deux côtés : une cellule vide en bord reste ainsi sans ambiguïté). */
export function ligneVide(t: Tableau): string {
  const tete = t.lignes[0]!
  return tete.texte.slice(0, tete.debutCoeur - tete.from) + '|' + '  |'.repeat(Math.max(1, t.colonnes))
}

/** Colonne visée par la position, ramenée aux colonnes du tableau. */
function colonneVisee(t: Tableau, pos: number): number {
  const l = t.lignes[ligneEn(t, pos)]!
  return Math.min(Math.max(0, colonneEn(l, pos)), t.colonnes - 1)
}

const textes = (t: Tableau) => t.lignes.map((l) => l.texte)

// --- Saisie : Tab, Maj+Tab, Entrée ------------------------------------------------------------

/**
 * Tab (sens 1) ou Maj+Tab (sens -1) : sélectionne le contenu de la cellule
 * suivante ou précédente (la ligne de séparation est sautée). Tab dans la
 * dernière cellule ajoute une ligne vide et va dans sa première cellule.
 */
export function tabulation(t: Tableau, pos: number, sens: 1 | -1): Resultat {
  const i = ligneEn(t, pos)
  const l = t.lignes[i]!
  let k = i === 1 ? (sens === 1 ? Infinity : -1) : colonneEn(l, pos)
  let r = i === 1 ? (sens === 1 ? 0 : 2) : i
  const rien = (c: Cellule): Resultat => ({ changes: [], selection: selectionCellule(c) })
  if (sens === 1) {
    for (;;) {
      const c = t.lignes[r]!.cellules[k + 1]
      if (r !== 1 && c) return rien(c)
      r++
      k = -1
      if (r >= t.lignes.length) return versResultat(t, [...textes(t), ligneVide(t)], r, 0)
    }
  }
  for (;;) {
    if (r !== 1 && k > 0) {
      const c = t.lignes[r]!.cellules[Math.min(k, t.lignes[r]!.cellules.length) - 1]
      if (c) return rien(c)
    }
    r--
    if (r < 0) {
      const c = t.lignes[0]!.cellules[0]
      return c ? rien(c) : { changes: [], selection: { anchor: pos, head: pos } }
    }
    k = t.lignes[r]!.cellules.length
  }
}

/**
 * Entrée avec le curseur en fin de ligne du tableau (null sinon) :
 * - sur une dernière ligne entièrement vide : sortie du tableau (la ligne est vidée) ;
 * - sinon : nouvelle ligne vide en dessous (sous la séparation pour l'en-tête).
 */
export function entree(t: Tableau, pos: number): Resultat | null {
  const i = ligneEn(t, pos)
  const l = t.lignes[i]!
  if (pos < l.finCoeur || pos > l.to) return null
  const derniere = i === t.lignes.length - 1
  if (l.genre === 'corps' && derniere && l.cellules.every((c) => c.texte === '')) {
    return { changes: [{ from: l.from, to: l.to, insert: '' }], selection: { anchor: l.from, head: l.from } }
  }
  const apres = Math.max(i, 1)
  const nouvelles = textes(t)
  nouvelles.splice(apres + 1, 0, ligneVide(t))
  return versResultat(t, nouvelles, apres + 1, 0)
}

// --- Menu du tableau ----------------------------------------------------------------------------

export function ajouterLigne(t: Tableau, pos: number, ou: 'dessus' | 'dessous'): ResultatOuErreur {
  const i = ligneEn(t, pos)
  if (ou === 'dessus' && i < 2) return { erreur: trad('tableau.ajoutAuDessus') }
  const k = colonneVisee(t, pos)
  const index = ou === 'dessus' ? i : Math.max(i, 1) + 1
  const nouvelles = textes(t)
  nouvelles.splice(index, 0, ligneVide(t))
  return versResultat(t, nouvelles, index, k)
}

export function supprimerLigne(t: Tableau, pos: number): ResultatOuErreur {
  const i = ligneEn(t, pos)
  if (i < 2) return { erreur: trad('tableau.suppressionEntete') }
  const k = colonneVisee(t, pos)
  const nouvelles = textes(t)
  nouvelles.splice(i, 1)
  const cible = i < nouvelles.length ? i : i - 1
  return versResultat(t, nouvelles, cible === 1 ? 0 : cible, k)
}

export function ajouterColonne(t: Tableau, pos: number, ou: 'gauche' | 'droite'): ResultatOuErreur {
  const i = ligneEn(t, pos)
  const k = colonneVisee(t, pos)
  const j = ou === 'gauche' ? k : k + 1
  const nouvelles = t.lignes.map((l) => {
    const segs = segments(l)
    const vide = l.genre === 'separateur' ? ' --- ' : '  '
    while (segs.length < j) segs.push(vide)
    segs.splice(j, 0, vide)
    return recomposer(l, segs, j === 0)
  })
  return versResultat(t, nouvelles, i, j)
}

export function supprimerColonne(t: Tableau, pos: number): ResultatOuErreur {
  if (t.colonnes <= 1) return { erreur: trad('tableau.uneColonne') }
  const i = ligneEn(t, pos)
  const k = colonneVisee(t, pos)
  const nouvelles = t.lignes.map((l) => {
    const segs = segments(l)
    if (segs.length <= k) return l.texte
    segs.splice(k, 1)
    return recomposer(l, segs.length > 0 ? segs : ['  '])
  })
  return versResultat(t, nouvelles, i, Math.min(k, t.colonnes - 2))
}

/** Marque de séparation d'une colonne, de largeur `n` (au moins celle de la marque). */
function marqueSeparation(al: Alignement, n: number): string {
  if (al === 'centre') return ':' + '-'.repeat(Math.max(1, n - 2)) + ':'
  if (al === 'gauche') return ':' + '-'.repeat(Math.max(1, n - 1))
  if (al === 'droite') return '-'.repeat(Math.max(1, n - 1)) + ':'
  return '-'.repeat(Math.max(1, n))
}

export function alignerColonne(t: Tableau, pos: number, al: Exclude<Alignement, null>): ResultatOuErreur {
  const i = ligneEn(t, pos)
  const k = colonneVisee(t, pos)
  const sep = t.lignes[1]!
  const segs = segments(sep)
  const seg = segs[k]!
  const debut = /^\s*/.exec(seg)![0]
  const fin = /\s*$/.exec(seg.slice(debut.length))![0]
  segs[k] = debut + marqueSeparation(al, seg.trim().length) + fin
  const nouvelles = textes(t)
  nouvelles[1] = recomposer(sep, segs)
  return versResultat(t, nouvelles, i, k)
}

/** Longueur en points de code (un caractère accentué composé ou un idéogramme compte pour 1). */
export const longueur = (s: string) => [...s].length

function remplir(s: string, n: number, al: Alignement): string {
  const manque = Math.max(0, n - longueur(s))
  if (al === 'droite') return ' '.repeat(manque) + s
  if (al === 'centre') {
    const g = Math.floor(manque / 2)
    return ' '.repeat(g) + s + ' '.repeat(manque - g)
  }
  return s + ' '.repeat(manque)
}

/**
 * « Aligner les colonnes » : réécrit les lignes du tableau avec des colonnes de
 * largeur égale (longueur en points de code), bords des deux côtés, contenu des
 * cellules inchangé. Les lignes courtes sont complétées par des cellules vides ;
 * les cellules en trop (invisibles à l'affichage) sont conservées.
 */
export function alignerColonnes(t: Tableau, pos: number): Resultat {
  const i = ligneEn(t, pos)
  const k = Math.max(0, colonneEn(t.lignes[i]!, pos))
  const contenus = t.lignes.map((l) => {
    const c = l.cellules.map((x) => x.texte)
    while (c.length < t.colonnes) c.push('')
    return c
  })
  const n = Math.max(...contenus.map((c) => c.length))
  const largeurs = Array.from({ length: n }, (_v, c) => {
    let m = c < t.colonnes ? 3 : 1
    contenus.forEach((ligne, r) => {
      if (r !== 1 && ligne[c] !== undefined) m = Math.max(m, longueur(ligne[c]!))
    })
    return m
  })
  const nouvelles = t.lignes.map((l, r) => {
    const prefixe = l.texte.slice(0, l.debutCoeur - l.from)
    const cellules = contenus[r]!.map((c, col) => {
      const al = t.alignements[col] ?? null
      return r === 1 ? marqueSeparation(al, largeurs[col]!) : remplir(c, largeurs[col]!, al)
    })
    return `${prefixe}| ${cellules.join(' | ')} |`
  })
  return versResultat(t, nouvelles, i, k)
}
