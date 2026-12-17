// Préférences partagées entre appareils (ordre manuel, favoris), stockées par
// le serveur dans .notes-app/preferences.json, et notes récentes (propres à
// l'appareil, dans le stockage du navigateur).

import { useCallback, useEffect, useRef, useState } from 'react'
import { t } from './i18n'
import { CLE_RECENTS } from './donneesLocales'
import { ecrirePreferences, ErreurApi, lirePreferences, preferencesSures, type Preferences } from './api'

const VIDES: Preferences = { ordre: {}, favoris: [] }

function depuisErreur(e: unknown): { preferences: Preferences; version: string } | null {
  if (!(e instanceof ErreurApi) || e.statut !== 409) return null
  const d = e.donnees as { preferences?: Partial<Preferences>; version?: unknown } | null
  if (!d || typeof d.version !== 'string') return null
  return {
    preferences: preferencesSures(d.preferences),
    version: d.version,
  }
}

/**
 * Préférences du serveur. `modifier(f)` applique `f` aux préférences et
 * enregistre ; si un autre appareil a écrit entre-temps (conflit), `f` est
 * réappliquée sur la version la plus récente, sans rien perdre.
 */
export function usePreferences(onErreur: (message: string) => void) {
  const [prefs, setPrefsEtat] = useState<Preferences>(VIDES)
  // Copie synchrone de l'état, pour enchaîner les modifications sans attendre un rendu.
  const courant = useRef<Preferences>(VIDES)
  const setPrefs = useCallback((p: Preferences) => {
    courant.current = p
    setPrefsEtat(p)
  }, [])
  const version = useRef('')
  const file = useRef(Promise.resolve())
  const surErreur = useRef(onErreur)
  surErreur.current = onErreur

  const recharger = useCallback(() => {
    file.current = file.current.then(async () => {
      try {
        const r = await lirePreferences()
        version.current = r.version
        setPrefs(r.preferences)
      } catch {
        // Sans gravité : l'arborescence s'affiche dans l'ordre alphabétique.
      }
    })
    return file.current
  }, [setPrefs])

  useEffect(() => {
    void recharger()
  }, [recharger])

  const modifier = useCallback((f: (p: Preferences) => Preferences) => {
    // Les modifications passent l'une après l'autre, pour toujours partir de la dernière version.
    file.current = file.current.then(async () => {
      let essai = f(courant.current)
      setPrefs(essai)
      for (let i = 0; i < 3; i++) {
        try {
          version.current = await ecrirePreferences(essai, version.current)
          return
        } catch (e) {
          const actuel = depuisErreur(e)
          if (!actuel) {
            surErreur.current(e instanceof Error ? e.message : String(e))
            return
          }
          version.current = actuel.version
          essai = f(actuel.preferences)
          setPrefs(essai)
        }
      }
      surErreur.current(t('preferences.conflit'))
    })
  }, [setPrefs])

  return { prefs, modifier, recharger }
}

// --- Notes récentes (propres à cet appareil) -------------------------------------

const MAX_RECENTS = 8

export function lireRecents(): string[] {
  try {
    const v: unknown = JSON.parse(localStorage.getItem(CLE_RECENTS) ?? '[]')
    return Array.isArray(v) ? v.filter((x): x is string => typeof x === 'string').slice(0, MAX_RECENTS) : []
  } catch {
    return []
  }
}

export function ecrireRecents(r: string[]) {
  try {
    localStorage.setItem(CLE_RECENTS, JSON.stringify(r.slice(0, MAX_RECENTS)))
  } catch {
    // Stockage indisponible : sans gravité.
  }
}

/** Met `chemin` en tête des récents. */
export const ajouterRecent = (r: string[], chemin: string) => [chemin, ...r.filter((x) => x !== chemin)].slice(0, MAX_RECENTS)
