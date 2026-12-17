import { useEffect, useState } from 'react'
import { Icone } from './icones'
import { listerCorbeille, restaurer, type ElementCorbeille } from './api'
import { estMarkdown, sansExtensionMd } from './chemins'
import { Dialogue } from './Dialogue'
import { formaterDate, useT } from './i18n'

interface Props {
  onFermer: () => void
  /** Appelé après chaque restauration réussie, avec le chemin restauré. */
  onRestaure: (chemin: string) => void
}

const date = (iso: string) => {
  const d = new Date(iso)
  return Number.isNaN(d.getTime()) ? '' : formaterDate(d, { dateStyle: 'short', timeStyle: 'short' })
}

/** Date de la suppression si elle est connue, sinon date de modification (anciens éléments). */
export const dateAffichee = (e: ElementCorbeille) => e.supprime || e.modifie

const libelle = (e: ElementCorbeille) =>
  e.type === 'fichier' && estMarkdown(e.origine) ? sansExtensionMd(e.origine) : e.origine

/** Contenu de la corbeille (.trash), avec restauration élément par élément. */
export function Corbeille({ onFermer, onRestaure }: Props) {
  const [elements, setElements] = useState<ElementCorbeille[] | null>(null)
  const [erreur, setErreur] = useState('')
  const [enCours, setEnCours] = useState<string | null>(null)
  const t = useT()

  const charger = () =>
    listerCorbeille()
      .then((l) => {
        // Les plus récemment supprimés d'abord.
        setElements([...l].sort((a, b) => dateAffichee(b).localeCompare(dateAffichee(a)) || a.origine.localeCompare(b.origine)))
        setErreur('')
      })
      .catch((e: unknown) => setErreur(e instanceof Error ? e.message : String(e)))

  useEffect(() => {
    void charger()
  }, [])

  const restaurerElement = async (e: ElementCorbeille) => {
    setEnCours(e.chemin)
    setErreur('')
    try {
      const c = await restaurer(e.chemin)
      onRestaure(c)
      await charger()
    } catch (err) {
      setErreur(err instanceof Error ? err.message : String(err))
    } finally {
      setEnCours(null)
    }
  }

  return (
    <Dialogue
      titre={t('espace.corbeille')}
      onFermer={onFermer}
      occupe={enCours !== null}
      actions={
        <button type="button" className="principal" onClick={onFermer} disabled={enCours !== null}>
          {t('commun.fermer')}
        </button>
      }
    >
      {erreur && (
        <p className="erreur" role="alert">
          {erreur}
        </p>
      )}
      {elements === null ? (
        !erreur && <p className="discret">{t('commun.chargement')}</p>
      ) : elements.length === 0 ? (
        <p className="discret">{t('corbeille.vide')}</p>
      ) : (
        <ul className="liste-corbeille">
          {elements.map((e) => (
            <li key={e.chemin}>
              <span className="infos">
                <span className="nom">
                  {e.type === 'dossier' && <Icone nom="dossier" taille={16} className="en-ligne" />}
                  {libelle(e)}
                </span>
                <span className="discret">
                  {e.type === 'dossier' && e.contenu !== undefined && (
                    <>
                      {t('corbeille.dossierEntier')} · {t('corbeille.nFichiers', { n: e.contenu })} ·{' '}
                    </>
                  )}
                  {e.supprime ? t('corbeille.supprimeLe', { date: date(e.supprime) }) : date(e.modifie)}
                </span>
              </span>
              <button
                type="button"
                className="secondaire"
                disabled={enCours !== null}
                onClick={() => void restaurerElement(e)}
              >
                {enCours === e.chemin ? t('commun.patientez') : t('corbeille.restaurer')}
              </button>
            </li>
          ))}
        </ul>
      )}
      <p className="discret">{t('corbeille.rienSupprime')}</p>
    </Dialogue>
  )
}
