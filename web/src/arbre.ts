// Fonctions pures sur l'arborescence renvoyée par GET /api/arbre.

import type { Noeud } from './api'
import { estDans, parentDe, remplacerPrefixe } from './chemins'

/** Retire les éléments cachés (nom commençant par « . »), par prudence : le serveur les masque déjà. */
export function sansCaches(n: Noeud): Noeud {
  if (!n.enfants) return n
  return { ...n, enfants: n.enfants.filter((e) => !e.nom.startsWith('.')).map(sansCaches) }
}

export function trouver(racine: Noeud, chemin: string): Noeud | null {
  if (racine.chemin === chemin) return racine
  for (const e of racine.enfants ?? []) {
    if (estDans(chemin, e.chemin)) {
      const r = trouver(e, chemin)
      if (r) return r
    }
  }
  return null
}

/** Liste de tous les dossiers (racine comprise, en premier), en profondeur. */
export function listeDossiers(racine: Noeud): string[] {
  const res: string[] = []
  const parcourir = (n: Noeud) => {
    if (n.type !== 'dossier') return
    res.push(n.chemin)
    for (const e of n.enfants ?? []) parcourir(e)
  }
  parcourir(racine)
  return res
}

/** Dossiers où l'on peut déplacer `chemin` (ni lui-même, ni ses sous-dossiers, ni son dossier actuel). */
export function destinationsPossibles(racine: Noeud, chemin: string, parentActuel: string): string[] {
  return listeDossiers(racine).filter((d) => d !== parentActuel && !(d !== '' && estDans(d, chemin)))
}

/** Met à jour l'ensemble des dossiers dépliés après un déplacement de `de` vers `vers`. */
export function deplacerDeplies(deplies: Iterable<string>, de: string, vers: string): Set<string> {
  const res = new Set<string>()
  for (const d of deplies) res.add(remplacerPrefixe(d, de, vers) ?? d)
  return res
}

/**
 * Vrai si l'on peut glisser `source` dans le dossier `dossier` : pas dans son
 * dossier actuel (rien ne changerait), ni dans lui-même ou un de ses sous-dossiers.
 */
export function depotPossible(source: string, dossier: string): boolean {
  if (source === '' || dossier === parentDe(source)) return false
  return !(dossier !== '' && estDans(dossier, source))
}

/**
 * Applique l'ordre manuel : dans chaque dossier, les éléments cités dans
 * `ordre[dossier]` viennent d'abord, dans cet ordre ; les autres suivent dans
 * l'ordre du serveur (dossiers puis fichiers, alphabétique).
 */
export function appliquerOrdre(n: Noeud, ordre: Record<string, string[]>): Noeud {
  if (!n.enfants) return n
  const enfants = n.enfants.map((e) => appliquerOrdre(e, ordre))
  const liste = listeOrdre(ordre, n.chemin)
  if (!liste || liste.length === 0) return { ...n, enfants }
  const rang = new Map<string, number>()
  liste.forEach((nom, i) => {
    if (!rang.has(nom)) rang.set(nom, i)
  })
  const places = enfants.filter((e) => rang.has(e.nom)).sort((a, b) => (rang.get(a.nom) ?? 0) - (rang.get(b.nom) ?? 0))
  const autres = enfants.filter((e) => !rang.has(e.nom))
  return { ...n, enfants: [...places, ...autres] }
}

/**
 * Nouvel ordre d'un dossier après avoir placé `nom` juste avant (ou après)
 * `reference`. `affiches` = noms dans l'ordre actuellement affiché : l'ordre
 * enregistré devient l'ordre complet, pour que la position soit stable même
 * si de nouveaux éléments apparaissent ensuite.
 */
export function placer(affiches: string[], nom: string, reference: string, avant: boolean): string[] {
  const res = affiches.filter((x) => x !== nom)
  const i = res.indexOf(reference)
  if (i < 0) return [...res, nom]
  res.splice(avant ? i : i + 1, 0, nom)
  return res
}

/**
 * Ordre enregistré pour un dossier. Accès protégé : un dossier nommé
 * « constructor » ou « toString » ne doit pas lire une propriété héritée.
 */
export function listeOrdre(ordre: Record<string, string[]>, dossier: string): string[] | undefined {
  if (!Object.hasOwn(ordre, dossier)) return undefined
  const l: unknown = ordre[dossier]
  return Array.isArray(l) ? l.filter((x): x is string => typeof x === 'string') : undefined
}
