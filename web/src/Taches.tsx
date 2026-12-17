import { useEffect, useState } from 'react'
import { ErreurConflit, listerTaches, type Tache } from './api'
import { estMarkdown, nomDe, parentDe, sansExtensionMd } from './chemins'
import { Dialogue } from './Dialogue'
import { grouperTaches, ligneBasculee, texteTache } from './taches'
import { useT } from './i18n'

const message = (e: unknown) => (e instanceof Error ? e.message : String(e))
const CLE_FILTRE = 'notes.tachesToutes'

interface Props {
  onOuvrir: (chemin: string) => void
  /** Coche ou décoche une tâche (enregistre et recharge la note ouverte si besoin). */
  onCocher: (t: Tache, cochee: boolean) => Promise<void>
  onFermer: () => void
}

/** Tâches (« - [ ] ») de toutes les notes, groupées par note. */
export function Taches({ onOuvrir, onCocher, onFermer }: Props) {
  const [taches, setTaches] = useState<Tache[] | null>(null)
  const [tronque, setTronque] = useState(false)
  const [toutes, setToutes] = useState(() => {
    try {
      return localStorage.getItem(CLE_FILTRE) === '1'
    } catch {
      return false
    }
  })
  const [erreur, setErreur] = useState('')
  const [enCours, setEnCours] = useState<string | null>(null)
  const tr = useT()

  const charger = () =>
    listerTaches()
      .then((r) => {
        setTaches(r.taches)
        setTronque(r.tronque)
      })
      .catch((e: unknown) => setErreur(message(e)))

  useEffect(() => {
    void charger()
  }, [])

  const choisirFiltre = (t: boolean) => {
    setToutes(t)
    try {
      localStorage.setItem(CLE_FILTRE, t ? '1' : '0')
    } catch {
      // Sans gravité.
    }
  }

  const cle = (t: Tache) => `${t.chemin}:${t.ligne}`

  const basculer = async (t: Tache) => {
    const cochee = !t.cochee
    setEnCours(cle(t))
    setErreur('')
    try {
      await onCocher(t, cochee)
      setTaches((l) =>
        (l ?? []).map((x) => (cle(x) === cle(t) ? { ...x, cochee, texte: ligneBasculee(x.texte, cochee) } : x)),
      )
    } catch (e) {
      if (e instanceof ErreurConflit) {
        setErreur(tr('taches.conflit'))
        await charger()
      } else {
        setErreur(message(e))
      }
    } finally {
      setEnCours(null)
    }
  }

  const groupes = taches ? grouperTaches(taches, toutes) : []

  return (
    <Dialogue
      titre={tr('espace.taches')}
      classe="large"
      onFermer={onFermer}
      actions={
        <button type="button" className="principal" onClick={onFermer}>
          {tr('commun.fermer')}
        </button>
      }
    >
      <div className="onglets" role="group" aria-label={tr('taches.filtre')}>
        <button type="button" className="secondaire" aria-pressed={!toutes} onClick={() => choisirFiltre(false)}>
          {tr('taches.aFaire')}
        </button>
        <button type="button" className="secondaire" aria-pressed={toutes} onClick={() => choisirFiltre(true)}>
          {tr('taches.toutes')}
        </button>
      </div>
      {erreur && (
        <p className="erreur" role="alert">
          {erreur}
        </p>
      )}
      {tronque && <p className="avertissement">{tr('taches.tronque', { n: 3000 })}</p>}
      {taches === null ? (
        !erreur && <p className="discret">{tr('commun.chargement')}</p>
      ) : groupes.length === 0 ? (
        <p className="discret">{toutes ? tr('taches.aucune') : tr('taches.rienAFaire')}</p>
      ) : (
        <div className="liste-taches">
          {groupes.map(([chemin, liste]) => (
            <section key={chemin}>
              <h3>
                <button type="button" className="lien" onClick={() => onOuvrir(chemin)} title={chemin}>
                  {estMarkdown(chemin) ? sansExtensionMd(nomDe(chemin)) : nomDe(chemin)}
                </button>
                {parentDe(chemin) !== '' && <span className="discret"> {parentDe(chemin)}</span>}
              </h3>
              <ul>
                {liste.map((t) => (
                  <li key={cle(t)} className={t.cochee ? 'faite' : undefined}>
                    <input
                      type="checkbox"
                      checked={t.cochee}
                      disabled={enCours !== null}
                      aria-label={t.cochee ? tr('taches.decocher') : tr('taches.cocher')}
                      onChange={() => void basculer(t)}
                    />
                    <button type="button" className="texte-tache" onClick={() => onOuvrir(t.chemin)}>
                      {texteTache(t.texte)}
                    </button>
                  </li>
                ))}
              </ul>
            </section>
          ))}
        </div>
      )}
    </Dialogue>
  )
}
