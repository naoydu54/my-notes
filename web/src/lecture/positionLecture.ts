// Correspondance de position entre l'éditeur et la vue lecture : la vue
// lecture porte, sur chaque bloc, la ligne source dont il provient
// (attribut data-source-ligne, voir rendu.ts). En passant d'un mode à
// l'autre, on se place sur la même ligne du texte.

const ATTR = 'data-source-ligne'

/** Ligne (1 = première) du texte à la position `pos`. */
export function ligneDePosition(texte: string, pos: number): number {
  let n = 1
  const fin = Math.min(Math.max(0, pos), texte.length)
  for (let i = texte.indexOf('\n'); i >= 0 && i < fin; i = texte.indexOf('\n', i + 1)) n++
  return n
}

/** Position du début de la ligne `ligne` (1 = première), bornée au texte. */
export function positionDeLigne(texte: string, ligne: number): number {
  let pos = 0
  for (let n = 1; n < ligne; n++) {
    const i = texte.indexOf('\n', pos)
    if (i < 0) return pos
    pos = i + 1
  }
  return pos
}

interface Repere {
  ligne: number
  haut: number
  bas: number
}

function reperes(defilement: HTMLElement): Repere[] {
  const res: Repere[] = []
  for (const el of Array.from(defilement.querySelectorAll<HTMLElement>(`[${ATTR}]`))) {
    const ligne = Number(el.getAttribute(ATTR))
    if (!Number.isInteger(ligne) || ligne < 1) continue
    const r = el.getBoundingClientRect()
    res.push({ ligne, haut: r.top, bas: r.bottom })
  }
  return res
}

/**
 * Ligne source affichée en haut de la zone de lecture : celle du bloc le plus
 * précis (début le plus tardif) qui couvre le haut de la zone, sinon celle du
 * premier bloc qui suit. null si la note n'a pas de repères.
 */
export function ligneVisibleLecture(defilement: HTMLElement): number | null {
  const haut = defilement.getBoundingClientRect().top + 2
  let couvrant: number | null = null
  let suivant: Repere | null = null
  for (const r of reperes(defilement)) {
    if (r.haut <= haut && r.bas > haut) couvrant = Math.max(couvrant ?? 0, r.ligne)
    else if (r.haut > haut && (suivant === null || r.haut < suivant.haut)) suivant = r
  }
  return couvrant ?? suivant?.ligne ?? null
}

/**
 * Défilement (scrollTop) qui amène en haut de la zone le bloc de la ligne
 * `ligne` (le dernier bloc qui commence à cette ligne ou avant). null si
 * aucun repère.
 */
export function defilementPourLigne(defilement: HTMLElement, ligne: number): number | null {
  let choisi: Repere | null = null
  for (const r of reperes(defilement)) {
    if (r.ligne <= ligne && (choisi === null || r.ligne > choisi.ligne)) choisi = r
  }
  if (!choisi) return null
  return Math.max(0, defilement.scrollTop + choisi.haut - defilement.getBoundingClientRect().top)
}

/**
 * Vrai si, en revenant de la lecture, la position mémorisée de l'éditeur
 * (ligne `ligneEditeur` en haut) est toujours dans le bloc affiché en haut de
 * la lecture (ligne `ligneLecture`) : l'utilisateur n'a pas défilé, on garde
 * exactement la position et le curseur de l'éditeur.
 */
export function memeEndroit(lignesReperes: readonly number[], ligneLecture: number, ligneEditeur: number): boolean {
  if (ligneEditeur < ligneLecture) return false
  const suivante = lignesReperes.filter((l) => l > ligneLecture).reduce((m, l) => Math.min(m, l), Infinity)
  return ligneEditeur < suivante
}

/** Lignes des repères de la vue lecture (ordre du document). */
export const lignesReperes = (defilement: HTMLElement): number[] => reperes(defilement).map((r) => r.ligne)
