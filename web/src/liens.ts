// Outils purs sur les liens façon Obsidian : [[cible#Titre|alias]], ![[image.png|300]].
// Mêmes règles de comparaison que le résolveur du serveur (casse et forme Unicode ignorées).

import { estMarkdown, nomDe } from './chemins'

/** Clé de comparaison d'un nom ou d'un chemin (minuscules + NFC). */
export const cleLien = (s: string) => s.toLowerCase().normalize('NFC')

export interface LienWiki {
  /** Cible brute (sans « #… » ni « |… ») ; "" pour un lien vers un titre de la note courante. */
  cible: string
  /** Partie après « # » (titre ou ^bloc), "" sinon. */
  sousPartie: string
  /** Texte après « | » (alias, ou largeur pour une image), null s'il n'y en a pas. */
  alias: string | null
}

/** Découpe l'intérieur d'un lien `[[…]]`. */
export function decouperLien(interieur: string): LienWiki {
  let reste = interieur
  let alias: string | null = null
  const barre = reste.indexOf('|')
  if (barre >= 0) {
    alias = reste.slice(barre + 1)
    reste = reste.slice(0, barre)
  }
  let sousPartie = ''
  const diese = reste.indexOf('#')
  if (diese >= 0) {
    sousPartie = reste.slice(diese + 1).trim()
    reste = reste.slice(0, diese)
  }
  return { cible: reste.trim(), sousPartie, alias }
}

/**
 * Largeur demandée dans `![[image.png|300]]` ou `![[image.png|300x200]]`
 * (null si l'alias n'est pas une dimension).
 */
export function largeurDemandee(alias: string | null): number | null {
  if (alias === null) return null
  const m = /^\s*(\d{1,5})(?:\s*x\s*\d{1,5})?\s*$/.exec(alias)
  if (!m) return null
  const n = Number(m[1])
  return n > 0 ? n : null
}

/** Nom affiché d'un fichier : sans « .md » pour une note, complet sinon. */
export function nomAffiche(chemin: string): string {
  const nom = nomDe(chemin)
  return estMarkdown(chemin) ? nom.slice(0, -3) : nom
}

/**
 * Texte à écrire dans `[[…]]` pour désigner `chemin` : le nom seul s'il est
 * unique parmi `fichiers`, sinon le chemin complet (sans « .md » pour une note).
 */
export function texteLien(chemin: string, fichiers: readonly string[]): string {
  const nom = cleLien(nomDe(chemin))
  let homonymes = 0
  for (const f of fichiers) if (cleLien(nomDe(f)) === nom) homonymes++
  // Une note « X.md » et un fichier « X » sans extension seraient aussi en concurrence.
  if (estMarkdown(chemin)) {
    const sansMd = nom.slice(0, -3)
    for (const f of fichiers) if (cleLien(nomDe(f)) === sansMd) homonymes++
  }
  const complet = estMarkdown(chemin) ? chemin.slice(0, -3) : chemin
  return homonymes <= 1 ? nomAffiche(chemin) : complet
}

/** Lien externe autorisé (ouvert dans un nouvel onglet). */
export const estLienExterne = (url: string) => /^(https?:|mailto:)/i.test(url.trim())

/** Adresse avec un schéma (« xxx: »), autorisé ou non. */
export const aUnSchema = (url: string) => /^[a-z][a-z0-9+.-]*:/i.test(url.trim()) || url.trim().startsWith('//')

/** Extensions reconnues pour les intégrations. */
export type GenreIntegration = 'image' | 'pdf' | 'note' | 'dessin' | 'drawio' | 'autre'

export function genreIntegration(chemin: string): GenreIntegration {
  const n = chemin.toLowerCase()
  if (n.endsWith('.drawio.svg') || n.endsWith('.drawio.png')) return 'drawio'
  if (n.endsWith('.excalidraw')) return 'dessin'
  if (/\.(png|jpe?g|gif|webp|svg|avif|bmp)$/.test(n)) return 'image'
  if (n.endsWith('.pdf')) return 'pdf'
  if (n.endsWith('.md')) return 'note'
  return 'autre'
}

const deux = (n: number) => String(n).padStart(2, '0')

/** Horodatage « AAAA-MM-JJ HHhMM » utilisé dans les noms créés automatiquement. */
export function horodatage(d: Date): string {
  return `${d.getFullYear()}-${deux(d.getMonth() + 1)}-${deux(d.getDate())} ${deux(d.getHours())}h${deux(d.getMinutes())}`
}

