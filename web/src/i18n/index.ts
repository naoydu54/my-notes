import { useMemo, useSyncExternalStore } from 'react'
import type { Catalogue, Cle } from './catalogue'
import { de } from './de'
import { en } from './en'
import { es } from './es'
import { fr } from './fr'
import { LANGUES, type Langue, type Message } from './types'

/**
 * Langue de l'interface (petit module maison, sans dépendance).
 *
 * - Textes : un catalogue par langue (fr.ts est la référence, les autres sont
 *   typés pour contenir toutes ses clés). `t('cle', { nom: 'x', n: 2 })`.
 * - Choix propre à l'appareil (localStorage `notes.langue`, comme le thème) :
 *   « auto » (langue du navigateur) ou une langue précise.
 * - Changement à chaud : les composants qui utilisent `useT()` sont redessinés.
 */

export type { Cle } from './catalogue'
export { LANGUES, type Langue } from './types'

export const CATALOGUES: Readonly<Record<Langue, Catalogue>> = { fr, en, es, de }

/** Nom de chaque langue, écrit dans sa propre langue (sélecteur des Réglages). */
export const NOMS_LANGUES: Readonly<Record<Langue, string>> = {
  fr: 'Français',
  en: 'English',
  es: 'Español',
  de: 'Deutsch',
}

export const LANGUE_AUTO = 'auto'
export type ChoixLangue = Langue | typeof LANGUE_AUTO
export const CLE_LANGUE = 'notes.langue'

const estLangue = (v: unknown): v is Langue => typeof v === 'string' && (LANGUES as readonly string[]).includes(v)

/** Langue de l'interface d'après celles du navigateur (première reconnue), sinon l'anglais. */
export function langueNavigateur(langues: readonly string[] | undefined = languesDuNavigateur()): Langue {
  for (const l of langues ?? []) {
    const base = l.toLowerCase().split(/[-_]/)[0]
    if (estLangue(base)) return base
  }
  return 'en'
}

function languesDuNavigateur(): readonly string[] {
  if (typeof navigator === 'undefined') return []
  if (Array.isArray(navigator.languages) && navigator.languages.length > 0) return navigator.languages
  return navigator.language ? [navigator.language] : []
}

/** Choix enregistré sur cet appareil (« auto » par défaut). */
export function choixLangue(): ChoixLangue {
  try {
    const v = localStorage.getItem(CLE_LANGUE)
    if (estLangue(v)) return v
  } catch {
    /* stockage indisponible : automatique */
  }
  return LANGUE_AUTO
}

const resoudre = (c: ChoixLangue): Langue => (c === LANGUE_AUTO ? langueNavigateur() : c)

let courante: Langue = resoudre(choixLangue())
const abonnes = new Set<() => void>()

/** Langue affichée en ce moment. */
export const langueCourante = (): Langue => courante

function appliquer() {
  const l = resoudre(choixLangue())
  if (typeof document !== 'undefined') document.documentElement.lang = l
  if (l === courante) return
  courante = l
  abonnes.forEach((f) => f())
}

/** Change la langue affichée sans l'enregistrer (tests). */
export function fixerLangueCourante(l: Langue) {
  if (l === courante) return
  courante = l
  abonnes.forEach((f) => f())
}

/** Enregistre le choix de langue de cet appareil et l'applique aussitôt. */
export function choisirLangue(c: ChoixLangue) {
  try {
    if (c === LANGUE_AUTO) localStorage.removeItem(CLE_LANGUE)
    else localStorage.setItem(CLE_LANGUE, c)
  } catch {
    /* stockage indisponible : appliqué pour cette session seulement */
  }
  appliquer()
}

let installee = false
/** À appeler une fois au démarrage (main.tsx), avant l'affichage. */
export function installerLangue() {
  if (installee) return
  installee = true
  appliquer()
  if (typeof document !== 'undefined') document.documentElement.lang = courante
  if (typeof window === 'undefined') return
  // Choix fait dans un autre onglet, ou langue du système changée (mode automatique).
  window.addEventListener('storage', (e) => {
    if (e.key === CLE_LANGUE || e.key === null) appliquer()
  })
  window.addEventListener('languagechange', appliquer)
}

/** S'abonne aux changements de langue ; renvoie la fonction de désabonnement. */
export function surChangementLangue(f: () => void): () => void {
  abonnes.add(f)
  return () => {
    abonnes.delete(f)
  }
}

// --- Traduction ----------------------------------------------------------------------

export type Valeurs = Readonly<Record<string, string | number>>

/**
 * Forme à employer pour le nombre n : en français, 0 et 1 sont au singulier ;
 * en anglais, espagnol et allemand, seul 1 l'est.
 */
export function formePlurielle(langue: Langue, n: number): 'un' | 'autre' {
  const a = Math.abs(n)
  if (langue === 'fr') return a < 2 ? 'un' : 'autre'
  return a === 1 ? 'un' : 'autre'
}

function choisirForme(langue: Langue, m: Message, valeurs?: Valeurs): string {
  if (typeof m === 'string') return m
  const n = valeurs?.n
  return m[formePlurielle(langue, typeof n === 'number' ? n : Number(n ?? 0))]
}

/** Remplace les variables `{nom}` ; les nombres sont mis en forme selon la langue. */
function interpoler(langue: Langue, texte: string, valeurs?: Valeurs): string {
  if (!valeurs) return texte
  return texte.replace(/\{(\w+)\}/g, (tout, nom: string) => {
    const v = valeurs[nom]
    if (v === undefined) return tout
    return typeof v === 'number' ? formaterNombre(v, langue) : v
  })
}

/** Texte `cle` dans la langue donnée (repli sur le français si la clé manquait). */
export function traduire(langue: Langue, cle: Cle, valeurs?: Valeurs): string {
  const m = CATALOGUES[langue][cle] ?? fr[cle]
  return interpoler(langue, choisirForme(langue, m, valeurs), valeurs)
}

/** Texte `cle` dans la langue courante. Hors composant React (ou dans un rappel). */
export function t(cle: Cle, valeurs?: Valeurs): string {
  return traduire(courante, cle, valeurs)
}

export type FonctionT = typeof t

// --- Formats (dates, nombres) ----------------------------------------------------------

const REGIONS: Readonly<Record<Langue, string>> = { fr: 'fr-FR', en: 'en-US', es: 'es-ES', de: 'de-DE' }

/**
 * Code de langue pour Intl : celui du navigateur s'il est de la même langue
 * (ex. en-GB, fr-CA), sinon la variante usuelle.
 */
export function localeIntl(langue: Langue = courante): string {
  for (const l of languesDuNavigateur()) {
    if (l.toLowerCase().split(/[-_]/)[0] === langue) {
      try {
        return Intl.getCanonicalLocales(l)[0] ?? REGIONS[langue]
      } catch {
        break
      }
    }
  }
  return REGIONS[langue]
}

export function formaterNombre(n: number, langue: Langue = courante, options?: Intl.NumberFormatOptions): string {
  return new Intl.NumberFormat(localeIntl(langue), options).format(n)
}

export function formaterDate(d: Date | string | number, options?: Intl.DateTimeFormatOptions, langue: Langue = courante): string {
  const date = d instanceof Date ? d : new Date(d)
  return new Intl.DateTimeFormat(localeIntl(langue), options).format(date)
}

// --- Composants React ------------------------------------------------------------------

/** Langue courante ; le composant est redessiné quand elle change. */
export function useLangue(): Langue {
  return useSyncExternalStore(surChangementLangue, langueCourante, langueCourante)
}

/** Fonction de traduction liée à la langue courante (nouveau rendu au changement). */
export function useT(): FonctionT {
  const langue = useLangue()
  return useMemo(() => (cle: Cle, valeurs?: Valeurs) => traduire(langue, cle, valeurs), [langue])
}
