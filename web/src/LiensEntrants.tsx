import { useEffect, useState } from 'react'
import { Icone } from './icones'
import { lireLiensEntrants, type LienEntrant } from './api'
import { estMarkdown, sansExtensionMd } from './chemins'
import { useT } from './i18n'

interface Props {
  chemin: string
  /** Change quand l'arborescence ou les notes changent : relance la recherche. */
  generation: number
  onOuvrir: (chemin: string) => void
}

const CLE_OUVERT = 'notes.liensEntrantsOuvert'

/** Bandeau en bas de la note : les notes qui pointent vers elle. */
export function LiensEntrants({ chemin, generation, onOuvrir }: Props) {
  const [liste, setListe] = useState<LienEntrant[] | null>(null)
  const tr = useT()
  const [ouvert, setOuvert] = useState(() => {
    try {
      return localStorage.getItem(CLE_OUVERT) === '1'
    } catch {
      return false
    }
  })

  useEffect(() => {
    let actif = true
    setListe(null)
    // Petit délai : en passant vite d'une note à l'autre, une seule analyse est demandée au serveur.
    const t = setTimeout(() => {
      lireLiensEntrants(chemin)
        .then((l) => actif && setListe(l))
        .catch(() => actif && setListe(null)) // Serveur occupé ou erreur : bandeau masqué plutôt que faux « aucune ».
    }, 400)
    return () => {
      actif = false
      clearTimeout(t)
    }
  }, [chemin, generation])

  const basculer = () =>
    setOuvert((o) => {
      try {
        localStorage.setItem(CLE_OUVERT, o ? '0' : '1')
      } catch {
        // Sans gravité.
      }
      return !o
    })

  if (liste === null) return null
  const n = liste.length
  return (
    <section className="liens-entrants" aria-label={tr('entrants.titre')}>
      <button type="button" className="entete-entrants" aria-expanded={ouvert} onClick={basculer} disabled={n === 0}>
        {n > 0 && <Icone nom={ouvert ? 'chevron-bas' : 'chevron-droite'} taille={16} />}
        {n === 0 ? tr('entrants.aucune') : tr('entrants.nombre', { n })}
      </button>
      {ouvert && n > 0 && (
        <ul>
          {liste.map((l) => (
            <li key={l.chemin}>
              <button type="button" className="lien" onClick={() => onOuvrir(l.chemin)} title={l.chemin}>
                {estMarkdown(l.chemin) ? sansExtensionMd(l.chemin) : l.chemin}
              </button>
              {l.liens > 1 && <span className="discret"> ({tr('entrants.liens', { n: l.liens })})</span>}
            </li>
          ))}
        </ul>
      )}
    </section>
  )
}
