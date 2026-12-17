// Commentaires Obsidian « %% … %% » : UNE SEULE définition, partagée par la vue
// lecture (lecture/rendu.ts), le sommaire, l'éditeur (editeur/commentaires.ts)
// et, à l'identique, par le serveur (server/internal/liens/commentaires.go,
// fonction zonesCodeLecture et masquer), qui y ajoute des lectures plus
// prudentes pour la page de partage.
//
// Définition :
// 1. On repère d'abord le code, comme le lit le moteur Markdown de la vue
//    lecture : blocs délimités (``` / ~~~), blocs indentés, code en ligne
//    apparié dans un même « bloc de texte » (paragraphe, titre, élément de
//    liste, cellule de tableau, note de bas de page ; un lien [[…]] est
//    insécable). Les citations « > », listes et tableaux sont pris en compte.
// 2. Hors code et hors frontmatter, un « %% » ouvre un commentaire que ferme
//    le « %% » suivant hors code, même plusieurs lignes (et lignes vides) plus
//    bas, comme dans Obsidian. Non refermé : jusqu'à la fin de la note.
//    Ainsi « %% a `%%` b %% X %% » masque « %% a `%%` b %% » et le dernier
//    « %% » (non refermé) ; « X » reste visible, comme dans l'éditeur.
// 3. Pour l'affichage, chaque commentaire est remplacé AVANT l'analyse
//    Markdown (voir masquerCommentaires) par une marque invisible sur chacune
//    de ses lignes, en gardant les « > » des citations : la structure (encadré,
//    citation, liste) est préservée et le texte du commentaire n'est jamais vu
//    par le moteur Markdown.
//
// Tout est linéaire (ou presque) en la taille du texte. Seuls des caractères
// ASCII guident l'analyse, pour que le portage en Go donne le même résultat.

export type Zone = readonly [number, number]

/** Marque invisible qui remplace le texte d'un commentaire (caractère non attribué, retiré du rendu). */
export const MARQUE_COMMENTAIRE = '﷐'

/** Fin (exclue) du frontmatter en tête du texte, ou 0. */
export function finFrontmatter(texte: string): number {
  const m = /^﻿?---[ \t]*\r?\n(?:[\s\S]*?\r?\n)?(?:---|\.\.\.)[ \t]*(?:\r?\n|$)/.exec(texte)
  return m ? m[0].length : 0
}

const ESPACE = 0x20
const TAB = 0x09
const ACCENT = 0x60

const estEspace = (c: number) => c === ESPACE || c === TAB
/** Ponctuation ASCII (échappable par « \ » en Markdown). */
const estPonctuation = (c: number) =>
  (c >= 0x21 && c <= 0x2f) || (c >= 0x3a && c <= 0x40) || (c >= 0x5b && c <= 0x60) || (c >= 0x7b && c <= 0x7e)

/** Une ligne découpée : préfixe de citation, retrait, contenu. */
interface Ligne {
  /** Début de la ligne. */
  debut: number
  /** Fin du contenu (sans « \r\n » / « \n »). */
  finContenu: number
  /** Début de la ligne suivante (ou longueur du texte). */
  suivante: number
  /** Nombre de marques de citation « > ». */
  q: number
  /** Premier caractère après les « > » (avant le retrait). */
  apresCitation: number
  /** Premier caractère non blanc après les « > ». */
  contenu: number
  /** Retrait (en colonnes, tabulation = 4) entre apresCitation et contenu. */
  retrait: number
  /** Ligne vide (après les « > »). */
  vide: boolean
}

function lireLigne(texte: string, pos: number): Ligne {
  let fin = texte.indexOf('\n', pos)
  const suivante = fin < 0 ? texte.length : fin + 1
  if (fin < 0) fin = texte.length
  let finContenu = fin
  if (finContenu > pos && texte.charCodeAt(finContenu - 1) === 0x0d) finContenu--
  // Colonnes comptées depuis le début de la ligne (tabulation : jusqu'au multiple de 4 suivant).
  let k = pos
  let q = 0
  let colK = 0 // colonne de k
  let reste = 0 // colonnes d'une tabulation déjà entamée par l'espace facultatif après « > »
  for (;;) {
    let j = k
    let sp = 0
    while (j < finContenu && texte.charCodeAt(j) === ESPACE && sp < 3) {
      j++
      sp++
    }
    if (j < finContenu && texte.charCodeAt(j) === 0x3e /* > */) {
      q++
      colK += sp + 1
      k = j + 1
      reste = 0
      const c = texte.charCodeAt(k)
      if (k < finContenu && c === ESPACE) {
        k++
        colK++
      } else if (k < finContenu && c === TAB) {
        // L'espace facultatif est pris sur la tabulation ; le reste compte comme retrait.
        const largeur = 4 - (colK % 4)
        k++
        colK += largeur
        reste = largeur - 1
      }
    } else break
  }
  let j = k
  let col = colK
  while (j < finContenu && estEspace(texte.charCodeAt(j))) {
    col += texte.charCodeAt(j) === TAB ? 4 - (col % 4) : 1
    j++
  }
  col = col - colK + reste
  return { debut: pos, finContenu, suivante, q, apresCitation: k, contenu: j, retrait: col, vide: j >= finContenu }
}

/** Ouverture de bloc délimité en p : [caractère, longueur] ou null. */
function ouvertureBarriere(texte: string, p: number, fin: number): [number, number] | null {
  const c = texte.charCodeAt(p)
  if (c !== ACCENT && c !== 0x7e /* ~ */) return null
  let lg = 0
  while (p + lg < fin && texte.charCodeAt(p + lg) === c) lg++
  if (lg < 3) return null
  if (c === ACCENT) for (let i = p + lg; i < fin; i++) if (texte.charCodeAt(i) === ACCENT) return null
  return [c, lg]
}

function estFermeture(texte: string, p: number, fin: number, car: number, lgMin: number): boolean {
  let lg = 0
  while (p + lg < fin && texte.charCodeAt(p + lg) === car) lg++
  if (lg < lgMin) return false
  for (let i = p + lg; i < fin; i++) if (!estEspace(texte.charCodeAt(i))) return false
  return true
}

/** Titre ATX : « # » à « ###### » suivis d'un blanc ou de la fin. Renvoie la fin des « # » ou -1. */
function titreAtx(texte: string, p: number, fin: number): number {
  let n = 0
  while (p + n < fin && texte.charCodeAt(p + n) === 0x23 && n < 7) n++
  if (n < 1 || n > 6) return -1
  if (p + n < fin && !estEspace(texte.charCodeAt(p + n))) return -1
  return p + n
}

/** Séparateur « *** », « --- », « ___ » (espaces permis). */
function estSeparateur(texte: string, p: number, fin: number): boolean {
  const c = texte.charCodeAt(p)
  if (c !== 0x2a && c !== 0x2d && c !== 0x5f) return false
  let n = 0
  for (let i = p; i < fin; i++) {
    const d = texte.charCodeAt(i)
    if (d === c) n++
    else if (!estEspace(d)) return false
  }
  return n >= 3
}

/** Soulignement de titre « === » ou « --- » (espaces finaux permis). */
function estSoulignement(texte: string, p: number, fin: number): boolean {
  const c = texte.charCodeAt(p)
  if (c !== 0x3d && c !== 0x2d) return false
  let i = p
  while (i < fin && texte.charCodeAt(i) === c) i++
  while (i < fin && estEspace(texte.charCodeAt(i))) i++
  return i >= fin
}

/**
 * Marque de liste en p : renvoie [fin de la marque, ordonnée, numéro] ou null.
 * La marque doit être suivie d'un blanc ou de la fin de ligne.
 */
function marqueListe(texte: string, p: number, fin: number): [number, boolean, number] | null {
  const c = texte.charCodeAt(p)
  let m = -1
  let ordonnee = false
  let numero = 0
  if (c === 0x2d || c === 0x2a || c === 0x2b) m = p + 1
  else {
    let i = p
    while (i < fin && i - p < 9 && texte.charCodeAt(i) >= 0x30 && texte.charCodeAt(i) <= 0x39) i++
    if (i === p || i >= fin) return null
    const d = texte.charCodeAt(i)
    if (d !== 0x2e && d !== 0x29) return null
    ordonnee = true
    numero = Number(texte.slice(p, i))
    m = i + 1
  }
  if (m < fin && !estEspace(texte.charCodeAt(m))) return null
  return [m, ordonnee, numero]
}

/** Définition de note de bas de page « [^id]: » en p : fin des « : » ou -1. */
function definitionNote(texte: string, p: number, fin: number): number {
  if (texte.charCodeAt(p) !== 0x5b || texte.charCodeAt(p + 1) !== 0x5e) return -1
  let i = p + 2
  while (i < fin) {
    const c = texte.charCodeAt(i)
    if (c === 0x5d) break
    if (c === ESPACE || c === TAB) return -1
    i++
  }
  if (i === p + 2 || i >= fin || texte.charCodeAt(i + 1) !== 0x3a) return -1
  return i + 2
}

/** Cellules d'une ligne de tableau (découpe aux « | » non échappés), comme le moteur Markdown. */
function cellules(texte: string, debut: number, fin: number): [number, number][] {
  const res: [number, number][] = []
  let a = debut
  let echappe = false
  for (let i = debut; i < fin; i++) {
    const c = texte.charCodeAt(i)
    if (c === 0x7c && !echappe) {
      res.push([a, i])
      a = i + 1
    }
    echappe = c === 0x5c
  }
  res.push([a, fin])
  const vide = (z: [number, number]) => {
    for (let i = z[0]; i < z[1]; i++) if (!estEspace(texte.charCodeAt(i))) return false
    return true
  }
  if (res.length > 0 && vide(res[0]!)) res.shift()
  if (res.length > 0 && vide(res[res.length - 1]!)) res.pop()
  return res
}

/** Ligne de délimitation d'un tableau (« |---|:-:| ») : nombre de colonnes, ou -1. */
function delimitationTableau(texte: string, l: Ligne): number {
  if (l.vide) return -1
  const p = l.contenu
  const c0 = texte.charCodeAt(p)
  if (c0 !== 0x7c && c0 !== 0x2d && c0 !== 0x3a) return -1
  if (p + 1 >= l.finContenu) return -1
  const c1 = texte.charCodeAt(p + 1)
  if (c1 !== 0x7c && c1 !== 0x2d && c1 !== 0x3a && !estEspace(c1)) return -1
  if (c0 === 0x2d && estEspace(c1)) return -1
  const cs = cellules(texte, p, l.finContenu)
  if (cs.length === 0) return -1
  for (const [a, b] of cs) {
    let i = a
    let j = b
    while (i < j && estEspace(texte.charCodeAt(i))) i++
    while (j > i && estEspace(texte.charCodeAt(j - 1))) j--
    if (i < j && texte.charCodeAt(i) === 0x3a) i++
    if (j > i && texte.charCodeAt(j - 1) === 0x3a) j--
    if (i >= j) return -1
    for (let k = i; k < j; k++) if (texte.charCodeAt(k) !== 0x2d) return -1
  }
  return cs.length
}

function contientBarre(texte: string, a: number, b: number): boolean {
  for (let i = a; i < b; i++) if (texte.charCodeAt(i) === 0x7c) return true
  return false
}

/** Fin d'un lien [[…]] commençant en p (« ]] » sur le même bloc de ligne, sans « [[ » intermédiaire), ou -1. */
function finLienWiki(texte: string, p: number, fin: number): number {
  const limite = Math.min(fin - 1, p + 2 + 1024)
  let nonBlanc = false
  for (let i = p + 2; i < limite; i++) {
    const c = texte.charCodeAt(i)
    if (c === 0x5b && texte.charCodeAt(i + 1) === 0x5b) return -1
    if (c === 0x5d && texte.charCodeAt(i + 1) === 0x5d) return nonBlanc ? i + 2 : -1
    if (c > 0x20) nonBlanc = true
  }
  return -1
}

/**
 * Code en ligne d'un bloc de texte fait des segments donnés (une ligne
 * chacun, dans l'ordre), comme le moteur Markdown : « \ » échappe une
 * ponctuation, une suite de N accents graves se ferme par la suivante
 * d'exactement N accents graves, un lien [[…]] est insécable.
 */
function codeEnLigne(
  texte: string,
  segments: readonly (readonly [number, number])[],
  zones: [number, number][],
  enLigne?: [number, number][],
) {
  // Suites d'accents graves (maximales, par segment).
  const suites: { p: number; lg: number; s: number }[] = []
  for (let s = 0; s < segments.length; s++) {
    const [a, b] = segments[s]!
    for (let i = a; i < b; ) {
      if (texte.charCodeAt(i) !== ACCENT) {
        i++
        continue
      }
      let lg = 0
      while (i + lg < b && texte.charCodeAt(i + lg) === ACCENT) lg++
      suites.push({ p: i, lg, s })
      i += lg
    }
  }
  if (suites.length === 0) return
  const parLongueur = new Map<number, number[]>()
  suites.forEach((x, k) => {
    const l = parLongueur.get(x.lg)
    if (l) l.push(k)
    else parLongueur.set(x.lg, [k])
  })
  /** Première suite de longueur lg d'indice > k, ou -1. */
  const suivanteDeLongueur = (lg: number, k: number): number => {
    const l = parLongueur.get(lg)
    if (!l) return -1
    let bas = 0
    let haut = l.length
    while (bas < haut) {
      const m = (bas + haut) >> 1
      if (l[m]! <= k) bas = m + 1
      else haut = m
    }
    return bas < l.length ? l[bas]! : -1
  }
  let k = 0 // indice de la première suite non encore dépassée
  let s = 0
  let i = segments[0]![0]
  while (s < segments.length) {
    const b = segments[s]![1]
    if (i >= b) {
      s++
      if (s < segments.length) i = segments[s]![0]
      continue
    }
    const c = texte.charCodeAt(i)
    if (c === 0x5c) {
      i += i + 1 < b && estPonctuation(texte.charCodeAt(i + 1)) ? 2 : 1
      continue
    }
    if (c === 0x5b && texte.charCodeAt(i + 1) === 0x5b) {
      const f = finLienWiki(texte, i, b)
      if (f >= 0) {
        i = f
        continue
      }
      i++
      continue
    }
    if (c !== ACCENT) {
      i++
      continue
    }
    while (k < suites.length && suites[k]!.p + suites[k]!.lg <= i) k++
    // i est dans la suite k (éventuellement après un accent échappé).
    const x = suites[k]!
    const lg = x.p + x.lg - i
    const f = suivanteDeLongueur(lg, k)
    if (f < 0) {
      i += lg
      continue
    }
    const y = suites[f]!
    zones.push([i, y.p + y.lg])
    enLigne?.push([i, y.p + y.lg])
    s = y.s
    i = y.p + y.lg
    k = f + 1
  }
}

/**
 * Zones [début, fin) de code (blocs délimités, blocs indentés, code en ligne),
 * triées et disjointes, à partir de `depuis` (fin du frontmatter). Les zones
 * de code en ligne sont aussi ajoutées à `enLigne` si fourni (tests).
 */
export function zonesCode(texte: string, depuis = 0, enLigne?: [number, number][]): Zone[] {
  const zones: [number, number][] = []
  let unite: [number, number][] = [] // segments du paragraphe en cours
  const finirUnite = () => {
    if (unite.length > 0) codeEnLigne(texte, unite, zones, enLigne)
    unite = []
  }
  const seul = (a: number, b: number) => {
    if (a < b) codeEnLigne(texte, [[a, b]], zones, enLigne)
  }
  let paragraphe = false // paragraphe ouvert (continuation paresseuse possible)
  let qCourant = 0 // profondeur de citation du bloc en cours
  let barriere: { car: number; lg: number; q: number; base: number; debut: number } | null = null
  let tableau: { q: number; base: number; colonnes: number } | null = null
  let pile: number[] = [] // colonnes de contenu des éléments de liste ouverts
  let itemVide = false // le dernier élément de liste ouvert est vide (une ligne vide le ferme)

  for (let pos = depuis; pos < texte.length; ) {
    const l = lireLigne(texte, pos)
    pos = l.suivante

    if (barriere) {
      if (l.q < barriere.q || (!l.vide && l.retrait < barriere.base)) {
        // Citation ou élément de liste terminé : le bloc se ferme avec lui.
        zones.push([barriere.debut, l.debut])
        barriere = null
        pile = pile.filter((c) => c <= l.retrait)
      } else {
        if (!l.vide && l.retrait - barriere.base <= 3 && estFermeture(texte, l.contenu, l.finContenu, barriere.car, barriere.lg)) {
          zones.push([barriere.debut, l.suivante])
          barriere = null
        }
        continue
      }
    }

    if (l.vide) {
      finirUnite()
      paragraphe = false
      tableau = null
      if (itemVide) pile.pop()
      itemVide = false
      if (l.q < qCourant) {
        qCourant = l.q
        pile = []
      }
      continue
    }

    itemVide = false
    // Changement de citation.
    let paresseuse = false
    if (l.q > qCourant) {
      finirUnite()
      paragraphe = false
      tableau = null
      pile = []
      qCourant = l.q
    } else if (l.q < qCourant) {
      if (paragraphe) paresseuse = true
      else {
        tableau = null
        pile = []
        qCourant = l.q
      }
    }

    // Listes : les éléments dont la ligne sort (retrait insuffisant) se ferment,
    // sauf continuation paresseuse d'un paragraphe.
    let nPile = pile.length
    while (nPile > 0 && l.retrait < pile[nPile - 1]!) nPile--
    if (nPile < pile.length && paragraphe) paresseuse = true
    let base = nPile > 0 ? pile[nPile - 1]! : 0
    let p = l.contenu
    let colP = l.retrait // colonne de p (après les « > »)
    let rel = colP - base

    // Analyse du début de bloc (répétée après une marque de liste).
    let debutDeLigne = true
    /** Un bloc commence ici : le paragraphe en cours se termine ; en début de ligne, les conteneurs quittés se ferment. */
    const nouveauBloc = () => {
      finirUnite()
      paragraphe = false
      if (debutDeLigne) {
        pile = pile.slice(0, nPile)
        qCourant = l.q
        tableau = null
      }
    }
    for (;;) {
      const fin = l.finContenu
      if (rel >= 4) {
        if (paragraphe && debutDeLigne) unite.push([p, fin])
        else {
          // Bloc indenté (à la racine, ou après une marque de liste).
          nouveauBloc()
          zones.push([p, fin])
        }
        break
      }
      // Ligne de tableau.
      if (tableau && debutDeLigne && l.q === tableau.q && !paresseuse) {
        const debutBloc =
          ouvertureBarriere(texte, p, fin) !== null ||
          titreAtx(texte, p, fin) >= 0 ||
          estSeparateur(texte, p, fin) ||
          marqueListe(texte, p, fin) !== null
        if (!debutBloc) {
          cellules(texte, p, fin)
            .slice(0, tableau.colonnes)
            .forEach(([a, b]) => seul(a, b))
          break
        }
      }
      // En-tête de tableau (essayé avant tout autre bloc, comme le moteur Markdown) :
      // la ligne suivante est une délimitation de même nombre de colonnes.
      if (!paresseuse && contientBarre(texte, p, fin) && pos < texte.length) {
        const suiv = lireLigne(texte, pos)
        if (suiv.q === l.q && suiv.retrait >= base && suiv.retrait - base < 4) {
          const cols = delimitationTableau(texte, suiv)
          const entete = cellules(texte, p, fin)
          if (cols > 0 && entete.length === cols) {
            nouveauBloc()
            entete.forEach(([a, b]) => seul(a, b))
            tableau = { q: l.q, base, colonnes: cols }
            pos = suiv.suivante
            break
          }
        }
      }
      const barr = ouvertureBarriere(texte, p, fin)
      if (barr) {
        nouveauBloc()
        barriere = { car: barr[0], lg: barr[1], q: l.q, base, debut: debutDeLigne ? l.debut : p }
        break
      }
      const atx = titreAtx(texte, p, fin)
      if (atx >= 0) {
        nouveauBloc()
        seul(atx, fin)
        break
      }
      if (debutDeLigne && paragraphe && !paresseuse && estSoulignement(texte, p, fin)) {
        nouveauBloc()
        break
      }
      if (estSeparateur(texte, p, fin)) {
        nouveauBloc()
        break
      }
      const liste = marqueListe(texte, p, fin)
      if (liste) {
        const [m, ordonnee, numero] = liste
        let c = m
        const colApres = colP + (m - p)
        let col = colApres
        while (c < fin && estEspace(texte.charCodeAt(c))) {
          col += texte.charCodeAt(c) === TAB ? 4 - (col % 4) : 1
          c++
        }
        const esp = col - colApres
        const videApres = c >= fin
        // Dans un paragraphe, seule une liste non vide (et ordonnée à partir de 1) l'interrompt.
        // (Une ligne paresseuse, elle, est toujours interrompue.)
        if (!paragraphe || !debutDeLigne || paresseuse || (!videApres && (!ordonnee || numero === 1))) {
          nouveauBloc()
          const largeur = videApres || esp > 4 ? 1 : esp
          base = colApres + largeur
          pile.push(base)
          nPile = pile.length
          paresseuse = false
          debutDeLigne = false
          if (videApres) {
            itemVide = true
            break
          }
          p = c
          colP = base
          // Plus de 4 espaces après la marque : bloc indenté dans l'élément.
          rel = esp > 4 ? 4 : 0
          continue
        }
      }
      const note = definitionNote(texte, p, fin)
      if (note >= 0) {
        nouveauBloc()
        seul(note, fin)
        break
      }
      // Texte ordinaire : paragraphe (nouveau, ou continué, éventuellement paresseusement).
      if (!paragraphe || !debutDeLigne) nouveauBloc()
      else tableau = null
      unite.push([p, fin])
      paragraphe = true
      break
    }
  }
  finirUnite()
  if (barriere) zones.push([barriere.debut, texte.length])
  zones.sort((a, b) => a[0] - b[0])
  return zones
}

/** Zones [début, fin) des commentaires « %% … %% » (marques comprises), triées. */
export function zonesCommentaires(texte: string): Zone[] {
  if (!texte.includes('%%')) return []
  const debut = finFrontmatter(texte)
  if (texte.indexOf('%%', debut) < 0) return []
  const code = zonesCode(texte, debut)
  let z = 0
  const prochain = (depuis: number): number => {
    let i = depuis
    for (;;) {
      const p = texte.indexOf('%%', i)
      if (p < 0) return -1
      while (z < code.length && code[z]![1] <= p) z++
      const zone = code[z]
      if (zone && zone[0] <= p) {
        i = zone[1]
        continue
      }
      return p
    }
  }
  const res: Zone[] = []
  for (let i = debut; i < texte.length; ) {
    const o = prochain(i)
    if (o < 0) break
    const f = prochain(o + 2)
    if (f < 0) {
      res.push([o, texte.length])
      break
    }
    res.push([o, f + 2])
    i = f + 2
  }
  return res
}

/**
 * Texte où chaque commentaire est remplacé, ligne par ligne, par la marque
 * invisible MARQUE_COMMENTAIRE (fins de ligne conservées). Sur les lignes
 * suivant la première, les « > » de citation sont conservés, à la profondeur
 * où le commentaire commence : un commentaire placé dans un encadré ou une
 * citation ne la coupe pas. Les lignes vides d'un commentaire deviennent
 * non vides : le paragraphe qui l'entoure n'est pas scindé.
 */
export function masquerCommentaires(texte: string, zones: readonly Zone[] = zonesCommentaires(texte)): string {
  if (zones.length === 0) return texte
  let out = ''
  let pos = 0
  for (const [a, b] of zones) {
    out += texte.slice(pos, a)
    // Profondeur de citation de la ligne où commence le commentaire.
    const debutLigne = texte.lastIndexOf('\n', a - 1) + 1
    let profondeur = 0
    for (let i = debutLigne; i < a; i++) {
      const c = texte.charCodeAt(i)
      if (c === 0x3e) profondeur++
      else if (!estEspace(c)) break
    }
    out += MARQUE_COMMENTAIRE
    let i = a
    for (;;) {
      const nl = texte.indexOf('\n', i)
      if (nl < 0 || nl >= b) break
      if (nl > a && texte.charCodeAt(nl - 1) === 0x0d) out += '\r'
      out += '\n'
      // Préfixe de citation de la ligne suivante, jusqu'à `profondeur` « > ».
      let j = nl + 1
      let gardeJusqua = j
      let n = 0
      while (j < b && n < profondeur) {
        const c = texte.charCodeAt(j)
        if (c === 0x3e) {
          n++
          gardeJusqua = j + 1
        } else if (!estEspace(c)) break
        j++
      }
      out += texte.slice(nl + 1, gardeJusqua) + MARQUE_COMMENTAIRE
      i = nl + 1
    }
    pos = b
  }
  return out + texte.slice(pos)
}
