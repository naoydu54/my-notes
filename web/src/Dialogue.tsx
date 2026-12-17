import { useEffect, useRef, type ReactNode } from 'react'
import { Icone } from './icones'
import { useT } from './i18n'
import { elementActifProfond } from './focus'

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
    // Élément réellement focalisé (dans le shadow DOM de l'éditeur, pas son hôte).
    const precedent = elementActifProfond() as HTMLElement | null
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
      // Rendu du focus seulement s'il n'est pas allé ailleurs entre-temps (autre panneau,
      // champ de recherche…) et si l'élément existe encore.
      const actif = document.activeElement
      const libre = !actif || actif === document.body || !actif.isConnected || (boite.current?.contains(actif) ?? false)
      if (libre && precedent?.isConnected) precedent.focus?.()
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
            data-infobulle={t('commun.fermer')}
            disabled={occupe}
            onClick={onFermer}
          >
            <Icone nom="fermer" taille={20} />
          </button>
        </div>
        <div className="corps-dialogue">{children}</div>
        <div className="actions-dialogue">{actions}</div>
      </div>
    </div>
  )
}
