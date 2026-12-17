import { useEffect, useRef, useState } from 'react'
import { Icone } from './icones'
import { Dialogue } from './Dialogue'
import { lancerInstallation, useInstallation } from './installation'
import { useLangue, useT } from './i18n'

/** Guide d'utilisation (dépôt du projet) : en français, sinon en anglais. Simple lien, rien n'est chargé. */
export const URL_DOC_FR = 'https://github.com/naoydu54/my-notes/blob/main/docs/guide/README.md'
export const URL_DOC_EN = 'https://github.com/naoydu54/my-notes/blob/main/docs/guide/en/README.md'
export const adresseDocumentation = (langue: string) => (langue === 'fr' ? URL_DOC_FR : URL_DOC_EN)

interface Props {
  utilisateur?: string
  onDeconnecter: () => void
  onRaccourcis: () => void
  onReglages: () => void
  /** Liste des notes partagées ; absent si le partage est désactivé. */
  onPartages?: () => void
  /** Clés du connecteur IA ; absent si le connecteur est désactivé. */
  onConnecteurIA?: () => void
}

/** Nom du compte dans la barre du haut ; un clic ouvre un petit menu (déconnexion). */
export function MenuUtilisateur({ utilisateur, onDeconnecter, onRaccourcis, onReglages, onPartages, onConnecteurIA }: Props) {
  const [ouvert, setOuvert] = useState(false)
  const boite = useRef<HTMLDivElement>(null)
  const bouton = useRef<HTMLButtonElement>(null)
  const installation = useInstallation()
  const [aideApple, setAideApple] = useState(false)
  const t = useT()
  const langue = useLangue()

  // Fermeture par un clic ailleurs ou par la touche Échap.
  useEffect(() => {
    if (!ouvert) return
    const clic = (e: PointerEvent) => {
      if (!boite.current?.contains(e.target as Node)) setOuvert(false)
    }
    const touche = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        setOuvert(false)
        bouton.current?.focus()
      }
    }
    document.addEventListener('pointerdown', clic)
    document.addEventListener('keydown', touche)
    return () => {
      document.removeEventListener('pointerdown', clic)
      document.removeEventListener('keydown', touche)
    }
  }, [ouvert])

  return (
    <div className="menu-utilisateur" ref={boite}>
      <button
        ref={bouton}
        type="button"
        className="bouton-utilisateur"
        aria-haspopup="menu"
        aria-expanded={ouvert}
        data-infobulle={t('menu.compte')}
        onClick={() => setOuvert((o) => !o)}
      >
        <span className="pastille" aria-hidden="true">
          {(utilisateur ?? '?').charAt(0).toUpperCase()}
        </span>
        <span className="nom-utilisateur">{utilisateur ?? t('menu.compte')}</span>
        <Icone nom="chevron-bas" taille={16} />
      </button>
      {ouvert && (
        <div
          className="liste-menu"
          role="menu"
          onKeyDown={(e) => {
            // Flèches haut/bas, Début/Fin : d'un élément du menu à l'autre (motif ARIA « menu »).
            const elements = [...e.currentTarget.querySelectorAll<HTMLButtonElement>('[role="menuitem"]')]
            const i = elements.indexOf(document.activeElement as HTMLButtonElement)
            let suivant: number | null = null
            if (e.key === 'ArrowDown') suivant = i < 0 ? 0 : (i + 1) % elements.length
            else if (e.key === 'ArrowUp') suivant = i < 0 ? elements.length - 1 : (i - 1 + elements.length) % elements.length
            else if (e.key === 'Home') suivant = 0
            else if (e.key === 'End') suivant = elements.length - 1
            if (suivant === null) return
            e.preventDefault()
            elements[suivant]?.focus()
          }}
        >
          <button
            type="button"
            role="menuitem"
            autoFocus
            onClick={() => {
              setOuvert(false)
              onReglages()
            }}
          >
            <Icone nom="reglages" />
            {t('menu.reglages')}
          </button>
          {onPartages && (
            <button
              type="button"
              role="menuitem"
              onClick={() => {
                setOuvert(false)
                onPartages()
              }}
            >
              <Icone nom="partage" />
              {t('menu.notesPartagees')}
            </button>
          )}
          {onConnecteurIA && (
            <button
              type="button"
              role="menuitem"
              onClick={() => {
                setOuvert(false)
                onConnecteurIA()
              }}
            >
              <Icone nom="cle" />
              {t('menu.connecteurIA')}
            </button>
          )}
          {installation !== 'aucun' && (
            <button
              type="button"
              role="menuitem"
              onClick={() => {
                setOuvert(false)
                if (installation === 'invite') void lancerInstallation()
                else setAideApple(true)
              }}
            >
              <Icone nom="installer" />
              {t('menu.installer')}
            </button>
          )}
          <button
            type="button"
            role="menuitem"
            onClick={() => {
              setOuvert(false)
              onRaccourcis()
            }}
          >
            <Icone nom="clavier" />
            {t('menu.raccourcis')}
          </button>
          <a
            role="menuitem"
            href={adresseDocumentation(langue)}
            target="_blank"
            rel="noopener noreferrer"
            onClick={() => setOuvert(false)}
          >
            <Icone nom="livre" />
            {t('menu.documentation')}
          </a>
          <button
            type="button"
            role="menuitem"
            onClick={() => {
              setOuvert(false)
              onDeconnecter()
            }}
          >
            <Icone nom="deconnexion" />
            {t('menu.deconnecter')}
          </button>
        </div>
      )}
      {aideApple && (
        <Dialogue
          titre={t('installation.titreApple')}
          onFermer={() => setAideApple(false)}
          actions={
            <button type="button" className="principal" onClick={() => setAideApple(false)}>
              {t('commun.compris')}
            </button>
          }
        >
          <ol className="etapes-installation">
            <li>{t('installation.etape1')}</li>
            <li>{t('installation.etape2')}</li>
            <li>{t('installation.etape3')}</li>
          </ol>
          <p className="discret">{t('installation.ensuite')}</p>
        </Dialogue>
      )}
    </div>
  )
}
