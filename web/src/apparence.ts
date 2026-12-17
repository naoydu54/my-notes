import { useEffect, useState } from 'react'
import type { Cle } from './i18n'

/**
 * Thèmes de couleur de l'interface, propres à chaque appareil (localStorage) :
 * on peut vouloir un thème sombre sur l'iPhone et clair sur l'ordinateur.
 *
 * Le thème choisi est posé sur <html data-theme="…"> ; les couleurs sont dans
 * style.css. « auto » suit le réglage clair/sombre de l'appareil.
 */

export interface Theme {
  id: string
  /** Clé du nom affiché (voir i18n). */
  nom: Cle
  sombre: boolean
}

export const THEMES: readonly Theme[] = [
  { id: 'clair', nom: 'theme.clair', sombre: false },
  { id: 'sepia', nom: 'theme.sepia', sombre: false },
  { id: 'menthe', nom: 'theme.menthe', sombre: false },
  { id: 'sombre', nom: 'theme.sombre', sombre: true },
  { id: 'nuit', nom: 'theme.nuit', sombre: true },
  { id: 'noir', nom: 'theme.noir', sombre: true },
]

export const THEME_AUTO = 'auto'
const CLE = 'notes.theme'

const media = () => (typeof matchMedia === 'function' ? matchMedia('(prefers-color-scheme: dark)') : null)

/** Thème choisi : un id de THEMES ou « auto ». */
export function themeChoisi(): string {
  try {
    const v = localStorage.getItem(CLE)
    if (v && (v === THEME_AUTO || THEMES.some((t) => t.id === v))) return v
  } catch {
    /* stockage indisponible : thème automatique */
  }
  return THEME_AUTO
}

/** Thème réellement affiché (« auto » remplacé selon l'appareil). */
export function resoudreTheme(choix: string, appareilSombre: boolean): Theme {
  const t = THEMES.find((x) => x.id === choix)
  if (t) return t
  return THEMES.find((x) => x.id === (appareilSombre ? 'sombre' : 'clair'))!
}

export function themeAffiche(): Theme {
  return resoudreTheme(themeChoisi(), media()?.matches === true)
}

/** Vrai si le thème affiché est sombre (dessins, aperçus). */
export const estSombre = () => themeAffiche().sombre

const abonnes = new Set<() => void>()

/** Pose le thème sur la page (attribut, color-scheme, couleur de la barre du téléphone). */
export function appliquerTheme() {
  if (typeof document === 'undefined') return
  const t = themeAffiche()
  const racine = document.documentElement
  racine.dataset.theme = t.id
  racine.style.colorScheme = t.sombre ? 'dark' : 'light'
  const fond = getComputedStyle(racine).getPropertyValue('--fond-lateral').trim()
  const meta = document.querySelector('meta[name="theme-color"]')
  if (meta && fond) meta.setAttribute('content', fond)
  abonnes.forEach((f) => f())
}

export function choisirTheme(id: string) {
  try {
    if (id === THEME_AUTO) localStorage.removeItem(CLE)
    else localStorage.setItem(CLE, id)
  } catch {
    /* stockage indisponible : appliqué pour cette session seulement */
  }
  appliquerTheme()
}

let installe = false
/** À appeler une fois au démarrage (main.tsx), avant l'affichage. */
export function installerTheme() {
  if (installe) return
  installe = true
  appliquerTheme()
  media()?.addEventListener('change', appliquerTheme)
  // Choix fait dans un autre onglet.
  window.addEventListener('storage', (e) => {
    if (e.key === CLE) appliquerTheme()
  })
}

/** Thème affiché, mis à jour à chaque changement (pour les composants). */
export function useThemeAffiche(): Theme {
  const [t, setT] = useState(themeAffiche)
  useEffect(() => {
    const maj = () => setT(themeAffiche())
    abonnes.add(maj)
    return () => {
      abonnes.delete(maj)
    }
  }, [])
  return t
}
