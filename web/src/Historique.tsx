import { useEffect, useState } from 'react'
import { Icone } from './icones'
import { ErreurConflit, lireVersion, listerVersions, restaurerVersion, type VersionHistorique } from './api'
import { Dialogue } from './Dialogue'
import { versAffichageLectureSeule } from './finsDeLigne'
import { VueLecture } from './lecture/VueLecture'
import { formaterDate, formaterNombre, t as tCourant, useT } from './i18n'

const message = (e: unknown) => (e instanceof Error ? e.message : String(e))

/** « mardi 15 décembre 2026 à 10:15 » (heure locale). */
export function dateLisible(iso: string): string {
  const d = new Date(iso)
  return Number.isNaN(d.getTime()) ? iso : formaterDate(d, { dateStyle: 'full', timeStyle: 'short' })
}

/** « 512 octets », « 1,2 Ko », « 3,4 Mo » (dans la langue de l'interface). */
export function tailleLisible(octets: number): string {
  if (!Number.isFinite(octets) || octets < 1024) return tCourant('taille.octets', { n: Math.max(0, Math.round(octets || 0)) })
  const ko = octets / 1024
  const un = (x: number) => formaterNombre(x, undefined, { maximumFractionDigits: 1 })
  if (ko < 1024) return tCourant('taille.ko', { x: un(ko) })
  return tCourant('taille.mo', { x: un(ko / 1024) })
}

interface Props {
  chemin: string
  titre: string
  /** Enregistre la note ouverte et renvoie sa version actuelle ; lève une erreur si c'est impossible. */
  avant: () => Promise<string>
  /** Appelé après une restauration réussie (la note doit être rechargée). */
  onRestaure: () => void
  onFermer: () => void
}

/** Historique des versions d'une note : liste, aperçu et restauration. */
export function Historique({ chemin, titre, avant, onRestaure, onFermer }: Props) {
  const [versions, setVersions] = useState<VersionHistorique[] | null>(null)
  const [erreur, setErreur] = useState('')
  const [choisie, setChoisie] = useState<VersionHistorique | null>(null)
  const [contenu, setContenu] = useState<string | null>(null)
  const [rendu, setRendu] = useState(false)
  const [confirmer, setConfirmer] = useState(false)
  const [occupe, setOccupe] = useState(false)
  const t = useT()

  useEffect(() => {
    listerVersions(chemin)
      .then(setVersions)
      .catch((e: unknown) => setErreur(message(e)))
  }, [chemin])

  useEffect(() => {
    if (!choisie) return
    let annule = false
    setContenu(null)
    setErreur('')
    lireVersion(chemin, choisie.id)
      .then((c) => {
        if (!annule) setContenu(c)
      })
      .catch((e: unknown) => {
        if (!annule) setErreur(message(e))
      })
    return () => {
      annule = true
    }
  }, [chemin, choisie])

  const restaurer = async () => {
    if (!choisie) return
    setOccupe(true)
    setErreur('')
    try {
      const version = await avant()
      await restaurerVersion(chemin, choisie.id, version)
      onRestaure()
    } catch (e) {
      setErreur(
        e instanceof ErreurConflit
          ? t('historique.conflit')
          : message(e),
      )
      setConfirmer(false)
      setOccupe(false)
    }
  }

  const actions = !choisie ? (
    <button type="button" className="principal" onClick={onFermer}>
      {t('commun.fermer')}
    </button>
  ) : confirmer ? (
    <>
      <button type="button" className="secondaire" onClick={() => setConfirmer(false)} disabled={occupe}>
        {t('commun.annuler')}
      </button>
      <button type="button" className="principal" onClick={() => void restaurer()} disabled={occupe}>
        {occupe ? t('commun.patientez') : t('historique.ouiRestaurer')}
      </button>
    </>
  ) : (
    <>
      <button
        type="button"
        className="secondaire avec-icone"
        onClick={() => {
          setChoisie(null)
          setErreur('')
        }}
      >
        <Icone nom="fleche-gauche" /> {t('historique.versions')}
      </button>
      <button type="button" className="principal" onClick={() => setConfirmer(true)} disabled={contenu === null}>
        {t('historique.restaurerVersion')}
      </button>
    </>
  )

  return (
    <Dialogue titre={t('historique.titre', { titre })} onFermer={onFermer} occupe={occupe} classe="large" actions={actions}>
      {erreur && (
        <p className="erreur" role="alert">
          {erreur}
        </p>
      )}
      {!choisie ? (
        versions === null ? (
          !erreur && <p className="discret">{t('commun.chargement')}</p>
        ) : versions.length === 0 ? (
          <p className="discret">{t('historique.aucune')}</p>
        ) : (
          <ul className="liste-choix">
            {versions.map((v) => (
              <li key={v.id}>
                <button type="button" className="choix" onClick={() => setChoisie(v)}>
                  <span className="nom">{dateLisible(v.date)}</span>
                  <span className="discret">{tailleLisible(v.taille)}</span>
                </button>
              </li>
            ))}
          </ul>
        )
      ) : (
        <>
          <p>
            {t('historique.versionDu')} <strong>{dateLisible(choisie.date)}</strong>{' '}
            <span className="discret">({tailleLisible(choisie.taille)})</span>
          </p>
          <div className="onglets" role="group" aria-label={t('historique.affichage')}>
            <button type="button" className="secondaire" aria-pressed={!rendu} onClick={() => setRendu(false)}>
              {t('historique.texte')}
            </button>
            <button type="button" className="secondaire" aria-pressed={rendu} onClick={() => setRendu(true)}>
              {t('historique.rendu')}
            </button>
          </div>
          {contenu === null ? (
            !erreur && <p className="discret">{t('commun.chargement')}</p>
          ) : rendu ? (
            <div className="apercu-version">
              <VueLecture
                chemin={chemin}
                texte={versAffichageLectureSeule(contenu)}
                onOuvrir={() => {}}
                onLienAbsent={() => {}}
              />
            </div>
          ) : (
            <pre className="apercu-version texte">{contenu}</pre>
          )}
          {confirmer && (
            <p className="avertissement">{t('historique.confirmer')}</p>
          )}
        </>
      )}
    </Dialogue>
  )
}
