// Fonctions pures sur les fichiers de dessin `.excalidraw` (JSON Excalidraw standard).
// Ce module n'importe pas Excalidraw : il reste léger et testable.

import { detecterFormat, type Format } from '../finsDeLigne'
import { horodatage } from '../liens'
import { formaterNombre, t } from '../i18n'

export interface DonneesDessin {
  type?: unknown
  version?: unknown
  source?: unknown
  elements?: unknown
  appState?: Record<string, unknown> | null
  files?: Record<string, unknown> | null
}

export interface DessinLu {
  donnees: DonneesDessin
  /** Convention d'écriture du fichier (fins de ligne, BOM), conservée à l'enregistrement. */
  format: Format
}

/** Lit le contenu d'un fichier `.excalidraw`. Lève une erreur lisible s'il est invalide. */
export function lireDessin(contenu: string): DessinLu {
  let format = detecterFormat(contenu)
  // JSON aux fins de ligne mélangées : on réécrira en LF (seulement après une vraie modification).
  if (format.fin === 'melange') format = { ...format, fin: 'lf' }
  let donnees: unknown
  try {
    donnees = JSON.parse(contenu.replace(/^﻿/, ''))
  } catch {
    throw new Error(t('dessin.jsonIllisible'))
  }
  if (!donnees || typeof donnees !== 'object' || Array.isArray(donnees)) {
    throw new Error(t('dessin.invalide'))
  }
  const d = donnees as DonneesDessin
  if (d.type !== undefined && d.type !== 'excalidraw') {
    throw new Error(t('dessin.mauvaisType', { type: String(d.type) }))
  }
  if (d.elements !== undefined && !Array.isArray(d.elements)) {
    throw new Error(t('dessin.elementsIllisibles'))
  }
  return { donnees: { ...d, elements: elementsSurs(d.elements) }, format }
}

/** Types d'éléments jamais affichés : cadres web (iframe, embeddable). */
const TYPES_REFUSES = new Set(['iframe', 'embeddable'])

/**
 * Sécurité : un fichier piégé pourrait faire afficher par Excalidraw du HTML
 * arbitraire (éléments « iframe » dont `customData.generationData.html` devient
 * un `srcdoc`, ou message d'erreur interpolé sans échappement). On retire donc
 * les éléments iframe/embeddable et le champ `customData` de tous les éléments
 * AVANT de donner la scène à Excalidraw (éditeur et aperçu).
 *
 * Intégrité : ce filtrage ne provoque aucune écriture (la scène de référence
 * est la scène filtrée et rien n'est écrit sans vraie modification). Mais à la
 * première vraie modification du dessin, ces éléments et `customData`
 * disparaîtront du fichier.
 */
export function elementsSurs(elements: unknown): unknown[] | undefined {
  if (!Array.isArray(elements)) return undefined
  const res: unknown[] = []
  for (const e of elements) {
    if (!e || typeof e !== 'object') continue
    const el = e as Record<string, unknown>
    if (typeof el.type === 'string' && TYPES_REFUSES.has(el.type)) continue
    if ('customData' in el) {
      const { customData: _ignore, ...reste } = el
      res.push(reste)
    } else {
      res.push(el)
    }
  }
  return res
}

/** Contenu d'un nouveau dessin vide. */
export function dessinVide(): string {
  return (
    JSON.stringify(
      {
        type: 'excalidraw',
        version: 2,
        source: 'notes-app',
        elements: [],
        appState: { gridSize: null, viewBackgroundColor: '#ffffff' },
        files: {},
      },
      null,
      2,
    ) + '\n'
  )
}

/** Nom d'un nouveau dessin : « Sans titre AAAA-MM-JJ HHhMM.excalidraw » (rang ≥ 2 : « (2) »…). */
export function nomNouveauDessin(date: Date, rang = 1): string {
  return `${t('nom.nouveauDessin', { date: horodatage(date) })}${rang > 1 ? ` (${rang})` : ''}.excalidraw`
}

/**
 * Remplace la source produite par Excalidraw (l'adresse du site) par celle du
 * fichier d'origine : on ne veut pas écrire l'adresse du serveur dans les dessins.
 */
export function avecSource(json: string, source: unknown): string {
  const obj = JSON.parse(json) as Record<string, unknown>
  obj.source = typeof source === 'string' && source !== '' ? source : 'notes-app'
  return JSON.stringify(obj, null, 2)
}

/** Le dessin contient au moins un élément visible (non supprimé). */
export function dessinNonVide(elements: unknown): boolean {
  return (
    Array.isArray(elements) &&
    elements.some((e) => typeof e === 'object' && e !== null && (e as { isDeleted?: unknown }).isDeleted !== true)
  )
}

/** Largeur d'écran sous laquelle un dessin s'ouvre en mode lecture (téléphone). */
export const LARGEUR_TELEPHONE = 600

export type LienElement = { genre: 'note'; chemin: string } | { genre: 'externe'; url: string } | null

/**
 * Classe le lien d'un élément de dessin (`element.link`). Excalidraw ouvrirait
 * dans l'onglet courant tout lien qui CONTIENT l'adresse du site
 * (ex. https://pirate/?u=https://mon-serveur) : on décide nous-mêmes.
 * - même origine exacte et ancre « #/chemin » : note de l'application ;
 * - autre lien http(s) : nouvel onglet, sans référent ;
 * - tout le reste (javascript:, data:, liens internes d'Excalidraw…) : ignoré.
 */
export function classerLienElement(lien: string, origine: string, depuisAncre: (a: string) => string | null): LienElement {
  let u: URL
  try {
    u = new URL(lien.trim())
  } catch {
    return null
  }
  if (u.protocol !== 'http:' && u.protocol !== 'https:') return null
  if (u.origin === origine && u.hash.startsWith('#/')) {
    const chemin = depuisAncre(u.hash)
    return chemin ? { genre: 'note', chemin } : null
  }
  return { genre: 'externe', url: u.href }
}

/**
 * Champs d'un élément qu'Excalidraw change sans modification visible : une
 * annulation (Ctrl+Z) remet la forme d'origine mais incrémente ces compteurs.
 */
const CHAMPS_TECHNIQUES = new Set(['version', 'versionNonce', 'updated'])

/**
 * Forme « comparable » d'une scène sérialisée par Excalidraw : sans les
 * compteurs de version des éléments ni la source. Deux scènes de même forme
 * comparable sont identiques pour l'utilisateur (ex. modification puis
 * annulation) : on n'écrit alors rien. Renvoie le JSON tel quel s'il est illisible.
 */
export function formeComparable(json: string): string {
  let obj: unknown
  try {
    obj = JSON.parse(json)
  } catch {
    return json
  }
  if (!obj || typeof obj !== 'object' || Array.isArray(obj)) return json
  const { source: _source, ...reste } = obj as Record<string, unknown>
  if (Array.isArray(reste.elements)) {
    reste.elements = reste.elements.map((e: unknown) => {
      if (!e || typeof e !== 'object') return e
      return Object.fromEntries(Object.entries(e as Record<string, unknown>).filter(([k]) => !CHAMPS_TECHNIQUES.has(k)))
    })
  }
  return JSON.stringify(reste)
}

/**
 * Taille maximale d'un fichier texte accepté par le serveur de notes
 * (fichiers.TailleMaxNote côté serveur : 10 Mio). Un dessin plus gros (images
 * intégrées) ne peut pas être enregistré.
 */
export const TAILLE_MAX_DESSIN = 10 * 1024 * 1024

/** Taille en octets (UTF-8) d'un texte. */
export function tailleOctets(texte: string): number {
  return new TextEncoder().encode(texte).length
}

/** Message affiché quand un dessin dépasse la taille maximale. */
export function messageTropGros(octets: number): string {
  const mo = (n: number) => formaterNombre(n / 1024 / 1024, undefined, { maximumFractionDigits: 1 })
  return t('dessin.tropGros', { taille: mo(octets), max: mo(TAILLE_MAX_DESSIN) })
}

/** Dessin sans aucun élément : l'aperçu est remplacé par un encadré neutre « Dessin vide — ouvrir pour dessiner ». */
export class ErreurDessinVide extends Error {
  constructor(message: string) {
    super(message)
    this.name = 'ErreurDessinVide'
  }
}

/** Vrai si l'erreur signale un dessin vide (reconnue aussi à travers un import dynamique). */
export const estDessinVide = (e: unknown) => e instanceof Error && e.name === 'ErreurDessinVide'
