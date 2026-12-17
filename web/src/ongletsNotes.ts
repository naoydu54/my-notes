// Onglets de notes (façon Obsidian) et vue partagée en deux panneaux.
//
// Modèle pur (testé sans navigateur) : chaque panneau a sa liste d'onglets et son
// onglet actif ; un panneau est « actif » (celui qui reçoit les ouvertures depuis
// la liste, la recherche…). Seul l'onglet actif de chaque panneau est affiché :
// changer d'onglet enregistre d'abord la note quittée (voir Espace.tsx).
//
// Mémorisé sur cet appareil (localStorage `notes.onglets`, chemins de notes : effacé
// à la déconnexion, voir donneesLocales.ts). Réglage « Onglets multiples » :
// `notes.ongletsMultiples` ('0' / '1', absent = activé).

import { useSyncExternalStore } from 'react'
import { remplacerPrefixe } from './chemins'
import { CLE_ONGLETS } from './donneesLocales'

export interface Onglet {
  id: string
  chemin: string
  /** Fichier affiché avant dans cet onglet (« Fermer » d'un diagramme y revient). */
  precedent?: string
  /**
   * Onglet d'aperçu (façon VS Code, titre en italique) : le prochain clic simple sur
   * une note de la liste le réutilise. Devient permanent au double-clic ou dès
   * qu'on modifie la note.
   */
  temporaire?: boolean
}

export interface Panneau {
  id: string
  onglets: Onglet[]
  /** Identifiant de l'onglet actif (null si le panneau est vide). */
  actif: string | null
}

export type Disposition = 'cote' | 'dessous'

export interface EtatOnglets {
  /** Un ou deux panneaux. */
  panneaux: Panneau[]
  /** Panneau actif. */
  actif: string
  /** Second panneau à droite (« cote ») ou en bas (« dessous »). */
  disposition: Disposition
  /** Part du premier panneau (0,2 à 0,8). */
  ratio: number
}

export const RATIO_MIN = 0.2
export const RATIO_MAX = 0.8
export const bornerRatio = (r: number) => Math.min(RATIO_MAX, Math.max(RATIO_MIN, Number.isFinite(r) ? r : 0.5))

let compteur = 0
const nouvelId = (prefixe: string) => `${prefixe}${++compteur}`

const nouvelOnglet = (chemin: string): Onglet => ({ id: nouvelId('o'), chemin })
const panneauVide = (): Panneau => ({ id: nouvelId('p'), onglets: [], actif: null })

export function etatInitial(chemin: string | null = null): EtatOnglets {
  const p = panneauVide()
  if (chemin !== null) {
    const o = nouvelOnglet(chemin)
    p.onglets = [o]
    p.actif = o.id
  }
  return { panneaux: [p], actif: p.id, disposition: 'cote', ratio: 0.5 }
}

export const panneauActif = (e: EtatOnglets): Panneau => e.panneaux.find((p) => p.id === e.actif) ?? e.panneaux[0]!

export const ongletActifDe = (p: Panneau): Onglet | null => p.onglets.find((o) => o.id === p.actif) ?? null

/** Fichier affiché dans le panneau actif (null : aucun). */
export const cheminActif = (e: EtatOnglets): string | null => ongletActifDe(panneauActif(e))?.chemin ?? null

/** Fichiers affichés (onglet actif de chaque panneau). */
export const cheminsAffiches = (e: EtatOnglets): string[] =>
  e.panneaux.map((p) => ongletActifDe(p)?.chemin).filter((c): c is string => c !== undefined)

function remplacerPanneau(e: EtatOnglets, p: Panneau): EtatOnglets {
  return { ...e, panneaux: e.panneaux.map((x) => (x.id === p.id ? p : x)) }
}

/** Retire les panneaux vides (il en reste toujours au moins un). */
function nettoyer(e: EtatOnglets): EtatOnglets {
  if (e.panneaux.length < 2) return e
  const pleins = e.panneaux.filter((p) => p.onglets.length > 0)
  if (pleins.length === e.panneaux.length) return e
  const panneaux = pleins.length > 0 ? pleins : [e.panneaux[0]!]
  const actif = panneaux.some((p) => p.id === e.actif) ? e.actif : panneaux[0]!.id
  return { ...e, panneaux, actif }
}

/**
 * Ouvre `chemin` dans un panneau (actif par défaut). Déjà ouvert dans ce panneau :
 * son onglet devient actif. Sinon `nouvel` ajoute un onglet après l'onglet actif ;
 * sans `nouvel`, l'onglet actif affiche ce fichier (comme un clic dans Obsidian).
 */
export function ouvrir(
  e: EtatOnglets,
  chemin: string,
  options: {
    nouvel?: boolean
    panneau?: string
    /** Clic simple dans la liste : onglet d'aperçu (réutilise l'onglet temporaire du panneau). */
    temporaire?: boolean
    /** Double-clic : l'onglet du fichier devient permanent. */
    epingler?: boolean
  } = {},
): EtatOnglets {
  const id = options.panneau ?? e.actif
  const p = e.panneaux.find((x) => x.id === id) ?? panneauActif(e)
  const existant = p.onglets.find((o) => o.chemin === chemin)
  if (existant) {
    const r = { ...remplacerPanneau(e, { ...p, actif: existant.id }), actif: p.id }
    return options.epingler ? epingler(r, p.id, existant.id) : r
  }
  const courant = ongletActifDe(p)
  if (options.epingler && !options.nouvel) {
    // Double-clic sur une note pas encore ouverte : comme le clic simple, puis permanent.
    const r = ouvrir(e, chemin, { panneau: p.id, temporaire: true })
    const np = r.panneaux.find((x) => x.id === p.id)!
    return np.actif ? epingler(r, p.id, np.actif) : r
  }
  if (options.temporaire && !options.nouvel) {
    const temp = p.onglets.find((o) => o.temporaire)
    if (temp) {
      const r: Onglet = { id: temp.id, chemin, temporaire: true }
      return { ...remplacerPanneau(e, { ...p, onglets: p.onglets.map((o) => (o.id === temp.id ? r : o)), actif: temp.id }), actif: p.id }
    }
    const o: Onglet = { ...nouvelOnglet(chemin), temporaire: true }
    const i = courant ? p.onglets.indexOf(courant) + 1 : p.onglets.length
    return { ...remplacerPanneau(e, { ...p, onglets: [...p.onglets.slice(0, i), o, ...p.onglets.slice(i)], actif: o.id }), actif: p.id }
  }
  if (!options.nouvel && courant) {
    const remplace: Onglet = { ...courant, chemin, precedent: courant.chemin }
    return {
      ...remplacerPanneau(e, { ...p, onglets: p.onglets.map((o) => (o.id === courant.id ? remplace : o)) }),
      actif: p.id,
    }
  }
  const o = nouvelOnglet(chemin)
  const i = courant ? p.onglets.indexOf(courant) + 1 : p.onglets.length
  const onglets = [...p.onglets.slice(0, i), o, ...p.onglets.slice(i)]
  return { ...remplacerPanneau(e, { ...p, onglets, actif: o.id }), actif: p.id }
}

/** L'onglet devient permanent (double-clic, note modifiée). Sans effet s'il l'est déjà. */
export function epingler(e: EtatOnglets, panneau: string, onglet: string): EtatOnglets {
  const p = e.panneaux.find((x) => x.id === panneau)
  const o = p?.onglets.find((x) => x.id === onglet)
  if (!p || !o?.temporaire) return e
  const r: Onglet = { ...o }
  delete r.temporaire
  return remplacerPanneau(e, { ...p, onglets: p.onglets.map((x) => (x.id === onglet ? r : x)) })
}

/**
 * « Ouvrir à côté » : le fichier s'ouvre (onglet permanent) dans l'autre panneau,
 * créé à droite s'il n'y en a qu'un.
 */
export function ouvrirACote(e: EtatOnglets, chemin: string): EtatOnglets {
  const source = panneauActif(e)
  const autre = e.panneaux.find((p) => p.id !== source.id)
  if (autre) return ouvrir(e, chemin, { nouvel: true, panneau: autre.id, epingler: true })
  const n = nouvelOnglet(chemin)
  const p: Panneau = { id: nouvelId('p'), onglets: [n], actif: n.id }
  return { ...e, panneaux: [...e.panneaux, p], actif: p.id, disposition: e.disposition }
}

export function activer(e: EtatOnglets, panneau: string, onglet?: string): EtatOnglets {
  const p = e.panneaux.find((x) => x.id === panneau)
  if (!p) return e
  if (onglet === undefined || !p.onglets.some((o) => o.id === onglet)) return p.id === e.actif ? e : { ...e, actif: p.id }
  if (p.actif === onglet && e.actif === panneau) return e
  return { ...remplacerPanneau(e, { ...p, actif: onglet }), actif: p.id }
}

/** Ferme un onglet ; l'onglet voisin (à droite, sinon à gauche) devient actif. Panneau vidé : supprimé. */
export function fermer(e: EtatOnglets, panneau: string, onglet: string): EtatOnglets {
  const p = e.panneaux.find((x) => x.id === panneau)
  if (!p) return e
  const i = p.onglets.findIndex((o) => o.id === onglet)
  if (i < 0) return e
  const onglets = p.onglets.filter((o) => o.id !== onglet)
  const actif = p.actif !== onglet ? p.actif : (onglets[i] ?? onglets[i - 1])?.id ?? null
  return nettoyer(remplacerPanneau(e, { ...p, onglets, actif }))
}

/** Onglet précédent de l'onglet (« Fermer » d'un diagramme) : revient au fichier d'avant, sinon ferme l'onglet. */
export function revenir(e: EtatOnglets, panneau: string, onglet: string): EtatOnglets {
  const p = e.panneaux.find((x) => x.id === panneau)
  const o = p?.onglets.find((x) => x.id === onglet)
  if (!p || !o) return e
  if (o.precedent && o.precedent !== o.chemin) {
    const r: Onglet = { id: o.id, chemin: o.precedent }
    return remplacerPanneau(e, { ...p, onglets: p.onglets.map((x) => (x.id === o.id ? r : x)) })
  }
  return fermer(e, panneau, onglet)
}

/**
 * Déplace un onglet à la position `index` d'un panneau (réordonnancement, ou
 * passage dans l'autre panneau ; le panneau d'origine vidé disparaît).
 */
export function deplacer(e: EtatOnglets, onglet: string, versPanneau: string, index: number): EtatOnglets {
  const source = e.panneaux.find((p) => p.onglets.some((o) => o.id === onglet))
  const cible = e.panneaux.find((p) => p.id === versPanneau)
  if (!source || !cible) return e
  const trouve = source.onglets.find((x) => x.id === onglet)!
  // Un onglet qu'on déplace exprès n'est plus un simple aperçu.
  const o: Onglet = { ...trouve }
  delete o.temporaire
  if (source.id === cible.id) {
    const sans = source.onglets.filter((x) => x.id !== onglet)
    const avant = source.onglets.indexOf(trouve)
    const pos = Math.max(0, Math.min(sans.length, index > avant ? index - 1 : index))
    const onglets = [...sans.slice(0, pos), o, ...sans.slice(pos)]
    return { ...remplacerPanneau(e, { ...source, onglets, actif: o.id }), actif: source.id }
  }
  // Même fichier déjà ouvert dans le panneau cible : on garde celui-là.
  const doublon = cible.onglets.find((x) => x.chemin === o.chemin)
  let r = fermer(e, source.id, onglet)
  const c = r.panneaux.find((p) => p.id === cible.id)!
  if (doublon) return { ...remplacerPanneau(r, { ...c, actif: doublon.id }), actif: c.id }
  const pos = Math.max(0, Math.min(c.onglets.length, index))
  r = remplacerPanneau(r, { ...c, onglets: [...c.onglets.slice(0, pos), o, ...c.onglets.slice(pos)], actif: o.id })
  return { ...r, actif: c.id }
}

/**
 * Vue partagée : l'onglet part dans un second panneau (à droite ou en bas). S'il y a
 * déjà deux panneaux, il passe dans l'autre. Seul onglet du seul panneau : le même
 * fichier s'ouvre aussi dans le second panneau (comme « Scinder » d'Obsidian).
 */
export function scinder(e: EtatOnglets, onglet: string, disposition: Disposition): EtatOnglets {
  const source = e.panneaux.find((p) => p.onglets.some((o) => o.id === onglet))
  if (!source) return e
  if (e.panneaux.length >= 2) {
    const autre = e.panneaux.find((p) => p.id !== source.id)!
    return { ...deplacer(e, onglet, autre.id, autre.onglets.length), disposition }
  }
  const o = source.onglets.find((x) => x.id === onglet)!
  if (source.onglets.length < 2) {
    const copie: Panneau = { id: nouvelId('p'), onglets: [], actif: null }
    const n = nouvelOnglet(o.chemin)
    copie.onglets = [n]
    copie.actif = n.id
    return { ...e, panneaux: [...e.panneaux, copie], actif: copie.id, disposition }
  }
  const sans = fermer(e, source.id, onglet)
  const nouveau: Panneau = { id: nouvelId('p'), onglets: [o], actif: o.id }
  return { ...sans, panneaux: [...sans.panneaux, nouveau], actif: nouveau.id, disposition }
}

/** Renommage ou déplacement d'un fichier ou dossier : les onglets suivent. */
export function renommer(e: EtatOnglets, de: string, vers: string): EtatOnglets {
  let change = false
  const suivre = (c: string) => {
    const n = remplacerPrefixe(c, de, vers)
    if (n === null) return c
    change = true
    return n
  }
  const panneaux = e.panneaux.map((p) => ({
    ...p,
    onglets: p.onglets.map((o) => {
      const r: Onglet = { ...o, chemin: suivre(o.chemin) }
      if (o.precedent !== undefined) r.precedent = suivre(o.precedent)
      return r
    }),
  }))
  return change ? { ...e, panneaux } : e
}

/** Ferme les onglets dont le fichier vérifie `pred` (mise à la corbeille). */
export function fermerSi(e: EtatOnglets, pred: (chemin: string) => boolean): EtatOnglets {
  let r = e
  for (const p of e.panneaux) for (const o of p.onglets) if (pred(o.chemin)) r = fermer(r, p.id, o.id)
  // Les « précédents » partis à la corbeille sont oubliés.
  return {
    ...r,
    panneaux: r.panneaux.map((p) => ({
      ...p,
      onglets: p.onglets.map((o) => (o.precedent !== undefined && pred(o.precedent) ? { id: o.id, chemin: o.chemin } : o)),
    })),
  }
}

/** Un seul panneau (téléphone) : les onglets du second rejoignent le premier. */
export function fusionner(e: EtatOnglets): EtatOnglets {
  if (e.panneaux.length < 2) return e
  const actif = panneauActif(e)
  const ongletActif = ongletActifDe(actif)
  const vus = new Set<string>()
  const onglets: Onglet[] = []
  for (const p of e.panneaux) {
    for (const o of p.onglets) {
      if (vus.has(o.chemin)) continue
      vus.add(o.chemin)
      onglets.push(o)
    }
  }
  const actifId = onglets.find((o) => o.chemin === ongletActif?.chemin)?.id ?? onglets[0]?.id ?? null
  const p: Panneau = { id: e.panneaux[0]!.id, onglets, actif: actifId }
  return { ...e, panneaux: [p], actif: p.id }
}

/** Onglets multiples désactivés : un seul panneau, un seul onglet (le fichier affiché). */
export function unSeulOnglet(e: EtatOnglets): EtatOnglets {
  const p = panneauActif(e)
  const o = ongletActifDe(p)
  if (e.panneaux.length === 1 && p.onglets.length <= 1) return e
  return { ...e, panneaux: [{ id: p.id, onglets: o ? [o] : [], actif: o?.id ?? null }], actif: p.id }
}

// --- Mémorisation (cet appareil) -----------------------------------------------------

interface Enregistre {
  panneaux: { onglets: { chemin: string; precedent?: string; temporaire?: boolean }[]; actif: number }[]
  actif: number
  disposition: Disposition
  ratio: number
}

export function serialiser(e: EtatOnglets): string {
  const d: Enregistre = {
    panneaux: e.panneaux.map((p) => ({
      onglets: p.onglets.map((o) => ({
        chemin: o.chemin,
        ...(o.precedent ? { precedent: o.precedent } : {}),
        ...(o.temporaire ? { temporaire: true } : {}),
      })),
      actif: p.onglets.findIndex((o) => o.id === p.actif),
    })),
    actif: Math.max(0, e.panneaux.findIndex((p) => p.id === e.actif)),
    disposition: e.disposition,
    ratio: e.ratio,
  }
  return JSON.stringify(d)
}

const MAX_ONGLETS = 50

/** Relit un état mémorisé ; null s'il est absent ou invalide. */
export function deserialiser(texte: string | null): EtatOnglets | null {
  if (!texte) return null
  let v: unknown
  try {
    v = JSON.parse(texte)
  } catch {
    return null
  }
  if (typeof v !== 'object' || v === null) return null
  const d = v as Partial<Enregistre>
  if (!Array.isArray(d.panneaux)) return null
  const panneaux: Panneau[] = []
  for (const brut of d.panneaux.slice(0, 2)) {
    if (typeof brut !== 'object' || brut === null || !Array.isArray(brut.onglets)) continue
    const onglets: Onglet[] = []
    for (const o of brut.onglets.slice(0, MAX_ONGLETS)) {
      if (typeof o !== 'object' || o === null || typeof o.chemin !== 'string' || o.chemin === '') continue
      if (onglets.some((x) => x.chemin === o.chemin)) continue
      const n = nouvelOnglet(o.chemin)
      if (typeof o.precedent === 'string' && o.precedent !== '') n.precedent = o.precedent
      // Un seul onglet d'aperçu par panneau.
      if (o.temporaire === true && !onglets.some((x) => x.temporaire)) n.temporaire = true
      onglets.push(n)
    }
    if (onglets.length === 0) continue
    const i = typeof brut.actif === 'number' && brut.actif >= 0 && brut.actif < onglets.length ? brut.actif : 0
    panneaux.push({ id: nouvelId('p'), onglets, actif: onglets[i]!.id })
  }
  if (panneaux.length === 0) return null
  const a = typeof d.actif === 'number' && d.actif >= 0 && d.actif < panneaux.length ? d.actif : 0
  return {
    panneaux,
    actif: panneaux[a]!.id,
    disposition: d.disposition === 'dessous' ? 'dessous' : 'cote',
    ratio: bornerRatio(typeof d.ratio === 'number' ? d.ratio : 0.5),
  }
}

export function lireOnglets(): EtatOnglets | null {
  try {
    return deserialiser(localStorage.getItem(CLE_ONGLETS))
  } catch {
    return null
  }
}

export function ecrireOnglets(e: EtatOnglets) {
  try {
    const vide = e.panneaux.every((p) => p.onglets.length === 0)
    if (vide) localStorage.removeItem(CLE_ONGLETS)
    else localStorage.setItem(CLE_ONGLETS, serialiser(e))
  } catch {
    // Stockage indisponible : sans gravité.
  }
}

// --- Réglage « Onglets multiples » (cet appareil) ---------------------------------------

const CLE_REGLAGE = 'notes.ongletsMultiples'
const abonnes = new Set<() => void>()

export function ongletsMultiplesActives(): boolean {
  try {
    return localStorage.getItem(CLE_REGLAGE) !== '0'
  } catch {
    return true
  }
}

export function choisirOngletsMultiples(actif: boolean) {
  try {
    localStorage.setItem(CLE_REGLAGE, actif ? '1' : '0')
  } catch {
    // Stockage indisponible : sans gravité.
  }
  for (const f of abonnes) f()
}

const abonner = (f: () => void) => {
  abonnes.add(f)
  return () => abonnes.delete(f)
}

/** Réglage « Onglets multiples », suivi à chaud. */
export const useOngletsMultiples = () => useSyncExternalStore(abonner, ongletsMultiplesActives, () => true)
