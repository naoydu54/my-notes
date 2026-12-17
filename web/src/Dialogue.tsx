import { useEffect, useRef, type ReactNode } from 'react'
import { useT } from './i18n'

interface Props {
  titre: string
  children: ReactNode
  /** Boutons du bas (le premier bouton « principal » est mis en avant par le style). */
  actions: ReactNode
  onFermer: () => void
  /** Empêche la fermeture pendant une opération en cours. */
  occupe?: boolean
  /** Classe supplémentaire (ex. « large »). */
  classe?: string
}

/**
 * Boîte de dialogue modale (remplace alert/confirm/prompt du navigateur).
 * Échap ou un appui sur le fond la ferment ; le focus va au premier champ ou bouton.
 */
export function Dialogue({ titre, children, actions, onFermer, occupe = false, classe }: Props) {
  const t = useT()
  const boite = useRef<HTMLDivElement>(null)
  const fermer = useRef(onFermer)
  fermer.current = onFermer
  const bloque = useRef(occupe)
  bloque.current = occupe

  useEffect(() => {
    const precedent = document.activeElement as HTMLElement | null
    // Champ désigné (ex. le nom, plutôt que le choix du type), sinon le premier champ ou bouton.
    const designe = boite.current?.querySelector<HTMLElement>('[data-focus-initial]')
    const cible = designe ?? boite.current?.querySelector<HTMLElement>('input, select, textarea, button.principal, button:not(.fermer-dialogue)')
    cible?.focus()
    if (designe instanceof HTMLInputElement) designe.select()
    const touche = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && !bloque.current) {
        e.preventDefault()
        fermer.current()
      }
    }
    document.addEventListener('keydown', touche)
    return () => {
      document.removeEventListener('keydown', touche)
      precedent?.focus?.()
    }
  }, [])

  return (
    <div
      className="fond-dialogue"
      onClick={(e) => {
        if (e.target === e.currentTarget && !occupe) onFermer()
      }}
    >
      <div className={classe ? `dialogue ${classe}` : 'dialogue'} role="dialog" aria-modal="true" aria-labelledby="titre-dialogue" ref={boite}>
        <div className="entete-dialogue">
          <h2 id="titre-dialogue">{titre}</h2>
          <button
            type="button"
            className="fermer-dialogue"
            aria-label={t('commun.fermer')}
            title={t('commun.fermer')}
            disabled={occupe}
            onClick={onFermer}
          >
            ✕
          </button>
        </div>
        <div className="corps-dialogue">{children}</div>
        <div className="actions-dialogue">{actions}</div>
      </div>
    </div>
  )
}
