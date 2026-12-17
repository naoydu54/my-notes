import { useState } from 'react'
import { estMarkdown, nomDe, sansExtensionMd } from './chemins'

interface Props {
  titre: string
  chemins: string[]
  ouvert: string | null
  /** Chemins qui existent encore (les autres sont masqués). */
  existe: (chemin: string) => boolean
  onOuvrir: (chemin: string) => void
  cle: string
}

const libelle = (c: string) => (estMarkdown(c) ? sansExtensionMd(nomDe(c)) : nomDe(c))

/** Petite section repliable en haut de la liste (favoris, récents). */
export function SectionRaccourcis({ titre, chemins, ouvert, existe, onOuvrir, cle }: Props) {
  const [replie, setReplie] = useState(() => {
    try {
      return localStorage.getItem(cle) === '1'
    } catch {
      return false
    }
  })
  const visibles = chemins.filter(existe)
  if (visibles.length === 0) return null
  const basculer = () =>
    setReplie((r) => {
      try {
        localStorage.setItem(cle, r ? '0' : '1')
      } catch {
        // Sans gravité.
      }
      return !r
    })
  return (
    <section className="section-raccourcis">
      <button type="button" className="titre-section" aria-expanded={!replie} onClick={basculer}>
        <span aria-hidden="true">{replie ? '▸' : '▾'}</span> {titre}
      </button>
      {!replie && (
        <ul>
          {visibles.map((c) => (
            <li key={c}>
              <button
                type="button"
                className={`raccourci${c === ouvert ? ' actif' : ''}`}
                title={c}
                aria-current={c === ouvert ? 'page' : undefined}
                onClick={() => onOuvrir(c)}
              >
                {libelle(c)}
              </button>
            </li>
          ))}
        </ul>
      )}
    </section>
  )
}
