import { useEffect, useRef, useState } from 'react'
import { Icone } from './icones'
import { creerPartage, listerPartages, reactiverPartage, supprimerPartage, supprimerPartagesInvalides, type DureePartage, type Partage } from './api'
import { estMarkdown, nomDe, parentDe, sansExtensionMd } from './chemins'
import { Dialogue } from './Dialogue'
import { formaterDate, t, useT, type Cle } from './i18n'

const message = (e: unknown) => (e instanceof Error ? e.message : String(e))

const DUREES: [DureePartage, Cle][] = [
  ['1j', 'partage.unJour'],
  ['7j', 'partage.septJours'],
  ['30j', 'partage.trenteJours'],
  ['illimite', 'partage.sansLimite'],
]

const dateCourte = (iso: string) => {
  const d = new Date(iso)
  return Number.isNaN(d.getTime()) ? iso : formaterDate(d, { dateStyle: 'medium', timeStyle: 'short' })
}

/** « Créé le …, expire le … » / « sans limite ». */
export const descriptionPartage = (p: Partage) =>
  `${t('partage.creeLe', { date: dateCourte(p.cree) })} · ${p.expire ? t('partage.expireLe', { date: dateCourte(p.expire) }) : t('partage.sansLimiteDuree')}`

const libelleNote = (c: string) => (estMarkdown(c) ? sansExtensionMd(nomDe(c)) : nomDe(c))

/** Copie dans le presse-papiers ; à défaut, sélectionne le champ pour une copie à la main. */
async function copier(texte: string, champ: HTMLInputElement | null): Promise<boolean> {
  try {
    await navigator.clipboard.writeText(texte)
    return true
  } catch {
    champ?.focus()
    champ?.select()
    return false
  }
}

function ListePartages({
  partages,
  enCours,
  onArreter,
  onReactiver,
  onOuvrir,
}: {
  partages: Partage[]
  enCours: string | null
  onArreter: (p: Partage) => void
  onReactiver: (p: Partage) => void
  onOuvrir?: (chemin: string) => void
}) {
  const tr = useT() // aussi : nouveau rendu de descriptionPartage au changement de langue
  return (
    <ul className="liste-corbeille">
      {partages.map((p) => (
        <li key={p.id}>
          <span className="infos">
            {onOuvrir && p.statut !== 'suspendu' && (
              <button type="button" className="lien nom-partage" onClick={() => onOuvrir(p.chemin)} title={p.chemin}>
                {libelleNote(p.chemin)}
                {parentDe(p.chemin) !== '' && <span className="discret"> ({parentDe(p.chemin)})</span>}
              </button>
            )}
            <span className="discret">{descriptionPartage(p)}</span>
            {p.statut === 'invalide' && <span className="erreur">{tr('partage.invalide')}</span>}
            {p.statut === 'inconnu' && <span className="discret">{tr('partage.nonVerifiable')}</span>}
            {p.statut === 'a-confirmer' && <span className="avertissement">{tr('partage.aConfirmer')}</span>}
            {p.statut === 'suspendu' && (
              <>
                {onOuvrir && <span title={p.chemin}>{libelleNote(p.chemin)}</span>}
                <span className="discret">{tr('partage.suspendu')}</span>
              </>
            )}
          </span>
          {p.statut === 'a-confirmer' && (
            <button type="button" className="secondaire" disabled={enCours !== null} onClick={() => onReactiver(p)}>
              {enCours === 'reactiver:' + p.id ? tr('commun.patientez') : tr('partage.reactiver')}
            </button>
          )}
          <button
            type="button"
            className="secondaire danger-texte"
            disabled={enCours !== null}
            onClick={() => onArreter(p)}
          >
            {enCours === p.id
              ? tr('commun.patientez')
              : p.statut === 'invalide' || p.statut === 'a-confirmer'
                ? tr('partage.supprimer')
                : tr('partage.arreter')}
          </button>
        </li>
      ))}
    </ul>
  )
}

/** Partage d'une note en lecture seule : création d'un lien et liste des partages existants. */
export function DialoguePartage({ chemin, onFermer }: { chemin: string; onFermer: () => void }) {
  const [partages, setPartages] = useState<Partage[] | null>(null)
  const [duree, setDuree] = useState<DureePartage>('7j')
  /** Lien tout juste créé (affiché une seule fois), avec l'identifiant de son partage. */
  const [lien, setLien] = useState<{ id: string; url: string } | null>(null)
  const [copie, setCopie] = useState(false)
  const [erreur, setErreur] = useState('')
  const [enCours, setEnCours] = useState<string | null>(null)
  const champ = useRef<HTMLInputElement>(null)
  const tr = useT()

  const charger = () =>
    listerPartages()
      .then((l) => setPartages(l.filter((p) => p.chemin === chemin)))
      .catch((e: unknown) => setErreur(message(e)))

  useEffect(() => {
    void charger()
    const surFocus = () => void charger()
    window.addEventListener('focus', surFocus)
    return () => window.removeEventListener('focus', surFocus)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [chemin])

  const creer = async () => {
    setEnCours('creation')
    setErreur('')
    setCopie(false)
    try {
      const r = await creerPartage(chemin, duree)
      setLien({ id: r.id, url: r.url })
      await charger()
    } catch (e) {
      setErreur(message(e))
    } finally {
      setEnCours(null)
    }
  }

  const arreter = async (p: Partage) => {
    setEnCours(p.id)
    setErreur('')
    try {
      await supprimerPartage(p.id)
      // Le lien arrêté n'est plus proposé à la copie.
      setLien((l) => (l?.id === p.id ? null : l))
      setCopie(false)
    } catch (e) {
      setErreur(message(e))
    } finally {
      await charger()
      setEnCours(null)
    }
  }

  const reactiver = async (p: Partage) => {
    setEnCours('reactiver:' + p.id)
    setErreur('')
    try {
      await reactiverPartage(p.id)
    } catch (e) {
      setErreur(message(e))
    } finally {
      await charger()
      setEnCours(null)
    }
  }

  return (
    <Dialogue
      titre={tr('partage.titre', { nom: libelleNote(chemin) })}
      onFermer={onFermer}
      occupe={enCours !== null}
      actions={
        <button type="button" className="principal" onClick={onFermer} disabled={enCours !== null}>
          {tr('commun.fermer')}
        </button>
      }
    >
      <p className="discret">{tr('partage.explication')}</p>
      {lien ? (
        <>
          <label className="champ">
            {tr('partage.lien')}
            <input ref={champ} value={lien.url} readOnly onFocus={(e) => e.target.select()} />
          </label>
          <div className="actions-bandeau">
            <button
              type="button"
              className="principal"
              onClick={() => void copier(lien.url, champ.current).then(setCopie)}
            >
              {copie ? (
                <>
                  <Icone nom="coche" /> {tr('commun.copie')}
                </>
              ) : (
                tr('partage.copierLien')
              )}
            </button>
          </div>
          <p className="avertissement">{tr('partage.lienUneFois')}</p>
        </>
      ) : (
        <div className="ligne-formulaire">
          <label className="champ">
            {tr('partage.duree')}
            <select value={duree} onChange={(e) => setDuree(e.target.value as DureePartage)}>
              {DUREES.map(([v, l]) => (
                <option key={v} value={v}>
                  {tr(l)}
                </option>
              ))}
            </select>
          </label>
          <button type="button" className="principal" onClick={() => void creer()} disabled={enCours !== null}>
            {enCours === 'creation' ? tr('commun.patientez') : tr('partage.creerLien')}
          </button>
        </div>
      )}
      {erreur && (
        <p className="erreur" role="alert">
          {erreur}
        </p>
      )}
      {partages !== null && partages.length > 0 && (
        <>
          <h3 className="sous-titre">{tr('partage.enCours')}</h3>
          <ListePartages
            partages={partages}
            enCours={enCours}
            onArreter={(p) => void arreter(p)}
            onReactiver={(p) => void reactiver(p)}
          />
        </>
      )}
    </Dialogue>
  )
}

/** Toutes les notes partagées (menu du compte). */
export function NotesPartagees({ onOuvrir, onFermer }: { onOuvrir: (chemin: string) => void; onFermer: () => void }) {
  const [partages, setPartages] = useState<Partage[] | null>(null)
  const [erreur, setErreur] = useState('')
  const [enCours, setEnCours] = useState<string | null>(null)
  const tr = useT()

  const charger = () =>
    listerPartages()
      .then((l) => setPartages([...l].sort((a, b) => a.chemin.localeCompare(b.chemin, 'fr') || b.cree.localeCompare(a.cree))))
      .catch((e: unknown) => setErreur(message(e)))

  useEffect(() => {
    void charger()
    const surFocus = () => void charger()
    window.addEventListener('focus', surFocus)
    return () => window.removeEventListener('focus', surFocus)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  const arreter = async (p: Partage) => {
    setEnCours(p.id)
    setErreur('')
    try {
      await supprimerPartage(p.id)
    } catch (e) {
      setErreur(message(e))
    } finally {
      await charger()
      setEnCours(null)
    }
  }

  const reactiver = async (p: Partage) => {
    setEnCours('reactiver:' + p.id)
    setErreur('')
    try {
      await reactiverPartage(p.id)
    } catch (e) {
      setErreur(message(e))
    } finally {
      await charger()
      setEnCours(null)
    }
  }

  const supprimerInvalides = async () => {
    setEnCours('invalides')
    setErreur('')
    try {
      await supprimerPartagesInvalides()
    } catch (e) {
      setErreur(message(e))
    } finally {
      await charger()
      setEnCours(null)
    }
  }
  const invalides = (partages ?? []).filter((p) => p.statut === 'invalide').length

  return (
    <Dialogue
      titre={tr('menu.notesPartagees')}
      onFermer={onFermer}
      occupe={enCours !== null}
      actions={
        <button type="button" className="principal" onClick={onFermer} disabled={enCours !== null}>
          {tr('commun.fermer')}
        </button>
      }
    >
      {erreur && (
        <p className="erreur" role="alert">
          {erreur}
        </p>
      )}
      {partages === null ? (
        !erreur && <p className="discret">{tr('commun.chargement')}</p>
      ) : partages.length === 0 ? (
        <p className="discret">{tr('partage.aucune')}</p>
      ) : (
        <>
          <ListePartages
            partages={partages}
            enCours={enCours}
            onArreter={(p) => void arreter(p)}
            onReactiver={(p) => void reactiver(p)}
            onOuvrir={onOuvrir}
          />
          {invalides > 0 && (
            <div className="actions-bandeau">
              <button type="button" className="secondaire danger-texte" disabled={enCours !== null} onClick={() => void supprimerInvalides()}>
                {enCours === 'invalides' ? tr('commun.patientez') : `${tr('partage.supprimerInvalides')} (${invalides})`}
              </button>
            </div>
          )}
        </>
      )}
    </Dialogue>
  )
}
