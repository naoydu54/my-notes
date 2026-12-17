// Outils purs pour la liste des tâches.

import type { Tache } from './api'
import { t } from './i18n'

const MARQUE = /^(\s*(?:[-*+]|\d+[.)])\s+\[)( |x|X)(\])\s?/

/** Texte affiché d'une tâche : la ligne sans la puce ni la case. */
export const texteTache = (ligne: string) => ligne.replace(MARQUE, '').trim() || t('taches.sansTexte')

/** Ligne après avoir coché ou décoché sa case (seul le caractère entre crochets change). */
export function ligneBasculee(ligne: string, cochee: boolean): string {
  const m = /^(\s*(?:[-*+]|\d+[.)])\s+\[)( |x|X)\]/.exec(ligne)
  if (!m) return ligne
  const i = m[1]!.length
  return ligne.slice(0, i) + (cochee ? 'x' : ' ') + ligne.slice(i + 1)
}

/** Tâches groupées par note, dans l'ordre des notes puis des lignes. */
export function grouperTaches(taches: Tache[], toutes: boolean): [string, Tache[]][] {
  const groupes = new Map<string, Tache[]>()
  for (const t of taches) {
    if (!toutes && t.cochee) continue
    const g = groupes.get(t.chemin)
    if (g) g.push(t)
    else groupes.set(t.chemin, [t])
  }
  return [...groupes.entries()]
    .sort((a, b) => a[0].localeCompare(b[0], 'fr'))
    .map(([c, l]) => [c, [...l].sort((a, b) => a.ligne - b.ligne)])
}
