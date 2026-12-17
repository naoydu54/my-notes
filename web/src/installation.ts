import { useEffect, useState } from 'react'

/**
 * Installation de l'application sur l'écran d'accueil (PWA).
 *
 * - Chrome, Edge, Android : le navigateur envoie « beforeinstallprompt » quand
 *   l'application est installable ; on le garde pour l'afficher sur demande.
 * - iPhone / iPad (Safari) : aucune invite possible ; on explique la marche à
 *   suivre (Partager → « Sur l'écran d'accueil »).
 * - Déjà installée (fenêtre autonome) : rien à proposer.
 *
 * L'événement peut arriver avant l'affichage du menu : l'écoute commence dès
 * le chargement de ce module (importé par main.tsx).
 */

interface EvenementInstallation extends Event {
  prompt: () => Promise<void>
  userChoice: Promise<{ outcome: 'accepted' | 'dismissed' }>
}

export type ModeInstallation = 'invite' | 'ios' | 'aucun'

let invite: EvenementInstallation | null = null
const abonnes = new Set<() => void>()
const prevenir = () => abonnes.forEach((f) => f())

if (typeof window !== 'undefined') {
  window.addEventListener('beforeinstallprompt', (e) => {
    e.preventDefault()
    invite = e as EvenementInstallation
    prevenir()
  })
  window.addEventListener('appinstalled', () => {
    invite = null
    prevenir()
  })
}

/** Vrai si la page tourne déjà comme application installée. */
export function estInstallee(): boolean {
  if (typeof window === 'undefined') return false
  const nav = navigator as Navigator & { standalone?: boolean }
  return nav.standalone === true || window.matchMedia?.('(display-mode: standalone)').matches === true
}

/** iPhone, iPod ou iPad (y compris l'iPad qui se présente comme un Mac). */
export function estAppareilApple(ua: string, pointsTactiles: number): boolean {
  if (/iPhone|iPad|iPod/.test(ua)) return true
  return /Macintosh/.test(ua) && pointsTactiles > 1
}

export function modeInstallation(): ModeInstallation {
  if (estInstallee()) return 'aucun'
  if (invite) return 'invite'
  if (typeof navigator !== 'undefined' && estAppareilApple(navigator.userAgent, navigator.maxTouchPoints ?? 0)) return 'ios'
  return 'aucun'
}

/** Affiche l'invite du navigateur ; renvoie vrai si l'utilisateur a accepté. */
export async function lancerInstallation(): Promise<boolean> {
  const e = invite
  if (!e) return false
  invite = null
  await e.prompt()
  const choix = await e.userChoice
  prevenir()
  return choix.outcome === 'accepted'
}

export function useInstallation(): ModeInstallation {
  const [mode, setMode] = useState<ModeInstallation>(modeInstallation)
  useEffect(() => {
    const maj = () => setMode(modeInstallation())
    abonnes.add(maj)
    maj()
    return () => {
      abonnes.delete(maj)
    }
  }, [])
  return mode
}
