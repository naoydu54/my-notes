import { useEffect, useState } from 'react'
import { Icone } from './icones'
import { listerEtiquettes, notesEtiquette, type Etiquette } from './api'
import { estMarkdown, parentDe, sansExtensionMd, nomDe } from './chemins'
import { Dialogue } from './Dialogue'
import { useT } from './i18n'

const message = (e: unknown) => (e instanceof Error ? e.message : String(e))

interface Props {
  /** Étiquette affichée à l'ouverture (clic sur une étiquette en vue lecture). */
  initiale?: string
  onOuvrir: (chemin: string) => void
  onFermer: () => void
}

/** Étiquettes (#mot) de toutes les notes, et notes portant une étiquette. */
export function Etiquettes({ initiale, onOuvrir, onFermer }: Props) {
  const [etiquettes, setEtiquettes] = useState<Etiquette[] | null>(null)
  const [choisie, setChoisie] = useState<string | null>(initiale ?? null)
  const [notes, setNotes] = useState<{ chemin: string; nom: string }[] | null>(null)
  const [filtre, setFiltre] = useState('')
  const [erreur, setErreur] = useState('')
  const t = useT()

  useEffect(() => {
    listerEtiquettes()
      .then((l) => setEtiquettes([...l].sort((a, b) => a.nom.localeCompare(b.nom, 'fr'))))
      .catch((e: unknown) => setErreur(message(e)))
  }, [])

  useEffect(() => {
    if (choisie === null) return
    let annule = false
    setNotes(null)
    setErreur('')
    notesEtiquette(choisie)
      .then((n) => {
        if (!annule) setNotes([...n].sort((a, b) => a.chemin.localeCompare(b.chemin, 'fr')))
      })
      .catch((e: unknown) => {
        if (!annule) setErreur(message(e))
      })
    return () => {
      annule = true
    }
  }, [choisie])

  const visibles = (etiquettes ?? []).filter((e) => e.nom.toLowerCase().includes(filtre.trim().toLowerCase().replace(/^#/, '')))

  return (
    <Dialogue
      titre={choisie === null ? t('espace.etiquettes') : `#${choisie}`}
      onFermer={onFermer}
      actions={
        <>
          {choisie !== null && (
            <button type="button" className="secondaire avec-icone" onClick={() => setChoisie(null)}>
              <Icone nom="fleche-gauche" /> {t('etiquettes.toutes')}
            </button>
          )}
          <button type="button" className="principal" onClick={onFermer}>
            {t('commun.fermer')}
          </button>
        </>
      }
    >
      {erreur && (
        <p className="erreur" role="alert">
          {erreur}
        </p>
      )}
      {choisie === null ? (
        etiquettes === null ? (
          !erreur && <p className="discret">{t('commun.chargement')}</p>
        ) : etiquettes.length === 0 ? (
          <p className="discret">{t('etiquettes.aucune')}</p>
        ) : (
          <>
            {etiquettes.length > 12 && (
              <label className="champ">
                {t('etiquettes.filtrer')}
                <input
                  type="search"
                  value={filtre}
                  onChange={(e) => setFiltre(e.target.value)}
                  autoComplete="off"
                  spellCheck={false}
                />
              </label>
            )}
            <ul className="liste-etiquettes">
              {visibles.map((e) => (
                <li key={e.nom}>
                  <button type="button" className="etiquette-bouton" onClick={() => setChoisie(e.nom)}>
                    #{e.nom} <span className="discret">{e.nombre}</span>
                  </button>
                </li>
              ))}
            </ul>
          </>
        )
      ) : notes === null ? (
        !erreur && <p className="discret">{t('commun.chargement')}</p>
      ) : notes.length === 0 ? (
        <p className="discret">{t('etiquettes.aucuneNote')}</p>
      ) : (
        <>
          <p className="discret">{t('etiquettes.sousEtiquettes', { etiquette: choisie })}</p>
          <ul className="liste-choix">
            {notes.map((n) => (
              <li key={n.chemin}>
                <button type="button" className="choix" onClick={() => onOuvrir(n.chemin)}>
                  <span className="nom">{estMarkdown(n.chemin) ? sansExtensionMd(nomDe(n.chemin)) : n.nom}</span>
                  {parentDe(n.chemin) !== '' && <span className="discret">{parentDe(n.chemin)}</span>}
                </button>
              </li>
            ))}
          </ul>
        </>
      )}
    </Dialogue>
  )
}
