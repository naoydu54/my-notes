import { useEffect, useState } from 'react'
import {
  messageErreur,
  debutEnregistrementCle,
  finEnregistrementCle,
  lireSession,
  listerClesAcces,
  listerConnexions,
  listerSessions,
  renommerCleAcces,
  supprimerAutresSessions,
  supprimerCleAcces,
  supprimerSession,
  type CleAcces,
  type Connexion,
  type Echecs,
  type PolitiqueSessions,
  type SessionActive,
} from './api'
import { CompteSecurite } from './Compte'
import { clesAccesPrisesEnCharge, estAnnulation, optionsCreation, reponseEnregistrement, type IdentifiantCle } from './cleAcces'
import { useLangue, useT } from './i18n'
import {
  dateComplete,
  dateRelative,
  libelleAppareil,
  libelleIP,
  libelleMethode,
  textesPolitique,
} from './securite'

const message = messageErreur

/** Longueur maximale du nom d'une clé d'accès (comme le serveur). */
export const LONGUEUR_MAX_NOM_CLE = 60

interface Props {
  /** La session courante a été fermée depuis la liste : retour à l'écran de connexion. */
  onDeconnecte?: () => void
}

/**
 * Section « Sécurité » des réglages : politique des sessions (lecture seule),
 * appareils connectés, clés d'accès, connexions récentes. Les confirmations
 * se font dans la page (aucune boîte du navigateur).
 */
export function Securite({ onDeconnecte }: Props) {
  const t = useT()
  const langue = useLangue()
  const [maintenant, setMaintenant] = useState(() => new Date())
  const [sessions, setSessions] = useState<SessionActive[] | null>(null)
  const [politique, setPolitique] = useState<PolitiqueSessions | null>(null)
  const [connexions, setConnexions] = useState<Connexion[] | null>(null)
  const [echecs, setEchecs] = useState<Echecs | null>(null)
  const [cles, setCles] = useState<CleAcces[] | null>(null)
  const [clesDispo, setClesDispo] = useState(true)
  const [totp, setTotp] = useState(false)
  const [erreur, setErreur] = useState('')
  const [avis, setAvis] = useState('')
  const [enCours, setEnCours] = useState<string | null>(null)
  const [aConfirmer, setAConfirmer] = useState<string | null>(null)
  // Ajout d'une clé d'accès.
  const [ajout, setAjout] = useState(false)
  const [nom, setNom] = useState('')
  const [motDePasse, setMotDePasse] = useState('')
  const [code, setCode] = useState('')
  // Renommage.
  const [aRenommer, setARenommer] = useState<string | null>(null)
  const [nouveauNom, setNouveauNom] = useState('')

  const charger = async () => {
    setMaintenant(new Date())
    const [s, c, k] = await Promise.allSettled([listerSessions(), listerConnexions(), listerClesAcces()])
    if (s.status === 'fulfilled') {
      setSessions(s.value.sessions)
      setPolitique(s.value.politique)
    }
    if (c.status === 'fulfilled') {
      setConnexions(c.value.connexions)
      setEchecs(c.value.echecs)
    }
    if (k.status === 'fulfilled') {
      setCles(k.value.cles)
      setClesDispo(k.value.disponible)
    }
    const premiere = [s, c, k].find((r) => r.status === 'rejected')
    if (premiere && premiere.status === 'rejected') setErreur(message(premiere.reason))
  }

  useEffect(() => {
    void charger()
    lireSession()
      .then((s) => setTotp(s.totp))
      .catch(() => undefined)
  }, [])

  const agir = async (cle: string, action: () => Promise<void>) => {
    setEnCours(cle)
    setErreur('')
    setAvis('')
    try {
      await action()
      setAConfirmer(null)
      await charger()
    } catch (e) {
      setErreur(message(e))
    } finally {
      setEnCours(null)
    }
  }

  const deconnecter = (s: SessionActive) =>
    agir('session-' + s.id, async () => {
      const r = await supprimerSession(s.id)
      if (r.courante) onDeconnecte?.()
    })

  const deconnecterAutres = () =>
    agir('autres', async () => {
      const n = await supprimerAutresSessions()
      setAvis(t('securite.autresDeconnectes', { n }))
    })

  const ajouterCle = async () => {
    const n = nom.trim()
    const pb =
      (n === '' ? t('securite.nomVide') : '') ||
      ([...n].length > LONGUEUR_MAX_NOM_CLE ? t('securite.nomTropLong', { max: LONGUEUR_MAX_NOM_CLE }) : '') ||
      (motDePasse === '' ? t('connecteur.saisirMotDePasse') : '') ||
      (totp && code.trim() === '' ? t('connecteur.saisirCode') : '')
    if (pb) {
      setErreur(pb)
      return
    }
    setEnCours('ajout')
    setErreur('')
    setAvis('')
    try {
      const debut = await debutEnregistrementCle(motDePasse, totp ? code.trim() : '')
      setMotDePasse('')
      setCode('')
      let cred: Credential | null
      try {
        cred = await navigator.credentials.create({ publicKey: optionsCreation(debut.options.publicKey) })
      } catch (e) {
        if (e instanceof DOMException && e.name === 'InvalidStateError') throw new Error(t('securite.dejaEnregistree'))
        if (estAnnulation(e)) return
        throw new Error(t('securite.erreurAppareil', { message: message(e) }))
      }
      if (!cred) return
      await finEnregistrementCle(debut.ceremonie, n, reponseEnregistrement(cred as unknown as IdentifiantCle))
      setNom('')
      setAjout(false)
      setAvis(t('securite.cleAjoutee'))
      await charger()
    } catch (e) {
      setErreur(message(e))
    } finally {
      setEnCours(null)
    }
  }

  const renommer = (k: CleAcces) => {
    const n = nouveauNom.trim()
    if (n === '') {
      setErreur(t('securite.nomVide'))
      return
    }
    void agir('renommer-' + k.id, async () => {
      await renommerCleAcces(k.id, n)
      setARenommer(null)
    })
  }

  const occupe = enCours !== null
  const autres = sessions?.filter((s) => !s.courante).length ?? 0
  const quand = (d: string | undefined) => dateRelative(d, maintenant, langue)

  return (
    <section className="securite" aria-labelledby="titre-securite">
      <h3 className="sous-titre" id="titre-securite">
        {t('securite.titre')}
      </h3>
      {erreur && (
        <p className="erreur" role="alert">
          {erreur}
        </p>
      )}
      {avis && (
        <p className="avis-securite" role="status">
          {avis}
        </p>
      )}

      <CompteSecurite />

      {politique && (
        <>
          <h4>{t('securite.politique')}</h4>
          {textesPolitique(politique, langue).map((p) => (
            <p key={p} className="politique">
              {p}
            </p>
          ))}
          <p className="discret">{t('securite.aidePolitique')}</p>
        </>
      )}

      <h4>{t('securite.appareils')}</h4>
      {sessions === null ? (
        !erreur && <p className="discret">{t('commun.chargement')}</p>
      ) : (
        <ul className="liste-corbeille liste-securite">
          {sessions.map((s) => (
            <li key={s.id}>
              <span className="infos">
                <strong className="nom">
                  {libelleAppareil(s.systeme, s.navigateur, langue)}
                  {s.courante && <span className="pastille"> {t('securite.cetAppareil')}</span>}
                </strong>
                <span className="discret">
                  {libelleIP(s.ip, langue)} · <span title={dateComplete(s.creee, langue)}>{t('securite.ouverte', { quand: quand(s.creee) })}</span>{' '}
                  · <span title={dateComplete(s.derniereActivite, langue)}>{t('securite.activite', { quand: quand(s.derniereActivite) })}</span>
                </span>
              </span>
              {!s.courante &&
                (aConfirmer === 'session-' + s.id ? (
                  <span className="confirmation-revocation">
                    <button type="button" className="secondaire" disabled={occupe} onClick={() => setAConfirmer(null)}>
                      {t('commun.annuler')}
                    </button>
                    <button type="button" className="danger" disabled={occupe} onClick={() => void deconnecter(s)}>
                      {enCours === 'session-' + s.id ? t('commun.patientez') : t('securite.deconnecter')}
                    </button>
                  </span>
                ) : (
                  <button
                    type="button"
                    className="secondaire danger-texte"
                    disabled={occupe}
                    onClick={() => setAConfirmer('session-' + s.id)}
                  >
                    {t('securite.deconnecter')}
                  </button>
                ))}
            </li>
          ))}
        </ul>
      )}
      {sessions !== null &&
        (autres === 0 ? (
          <p className="discret">{t('securite.aucunAutre')}</p>
        ) : aConfirmer === 'autres' ? (
          <div className="confirmation-securite">
            <span>{t('securite.confirmerAutres', { n: autres })}</span>
            <span className="confirmation-revocation">
              <button type="button" className="secondaire" disabled={occupe} onClick={() => setAConfirmer(null)}>
                {t('commun.annuler')}
              </button>
              <button type="button" className="danger" disabled={occupe} onClick={() => void deconnecterAutres()}>
                {enCours === 'autres' ? t('commun.patientez') : t('dialogues.confirmer')}
              </button>
            </span>
          </div>
        ) : (
          <div className="actions-bandeau">
            <button type="button" className="secondaire danger-texte" disabled={occupe} onClick={() => setAConfirmer('autres')}>
              {t('securite.deconnecterAutres')}
            </button>
          </div>
        ))}
      <p className="discret">{t('securite.aideAppareils')}</p>

      <h4>{t('securite.clesAcces')}</h4>
      <p className="discret">{t('securite.aideClesAcces')}</p>
      {!clesDispo ? (
        <p className="discret">{t('securite.clesIndisponibles')}</p>
      ) : (
        <>
          {cles !== null && cles.length === 0 && <p className="discret">{t('securite.aucuneCle')}</p>}
          {cles !== null && cles.length > 0 && (
            <ul className="liste-corbeille liste-securite">
              {cles.map((k) => (
                <li key={k.id}>
                  {aRenommer === k.id ? (
                    <form
                      className="renommer-cle"
                      onSubmit={(e) => {
                        e.preventDefault()
                        renommer(k)
                      }}
                    >
                      <input
                        value={nouveauNom}
                        maxLength={LONGUEUR_MAX_NOM_CLE}
                        aria-label={t('securite.nomCle')}
                        onChange={(e) => setNouveauNom(e.target.value)}
                        autoComplete="off"
                      />
                      <button type="button" className="secondaire" disabled={occupe} onClick={() => setARenommer(null)}>
                        {t('commun.annuler')}
                      </button>
                      <button type="submit" className="principal" disabled={occupe}>
                        {t('commun.enregistrer')}
                      </button>
                    </form>
                  ) : (
                    <>
                      <span className="infos">
                        <strong className="nom">{k.nom}</strong>
                        <span className="discret">
                          {t('securite.creeeQuand', { quand: quand(k.creee) })} ·{' '}
                          {k.derniereUtilisation
                            ? t('securite.utiliseeQuand', { quand: quand(k.derniereUtilisation) })
                            : t('securite.jamaisUtilisee')}
                          {k.synchronisee && <> · {t('securite.synchronisee')}</>}
                        </span>
                        {k.alerte && <span className="avertissement">{t('securite.alerteCompteur')}</span>}
                      </span>
                      {aConfirmer === 'cle-' + k.id ? (
                        <span className="confirmation-revocation">
                          <button type="button" className="secondaire" disabled={occupe} onClick={() => setAConfirmer(null)}>
                            {t('commun.annuler')}
                          </button>
                          <button
                            type="button"
                            className="danger"
                            disabled={occupe}
                            onClick={() => void agir('cle-' + k.id, () => supprimerCleAcces(k.id))}
                          >
                            {enCours === 'cle-' + k.id ? t('commun.patientez') : t('securite.supprimer')}
                          </button>
                        </span>
                      ) : (
                        <span className="confirmation-revocation">
                          <button
                            type="button"
                            className="secondaire"
                            disabled={occupe}
                            onClick={() => {
                              setARenommer(k.id)
                              setNouveauNom(k.nom)
                            }}
                          >
                            {t('securite.renommer')}
                          </button>
                          <button
                            type="button"
                            className="secondaire danger-texte"
                            disabled={occupe}
                            onClick={() => setAConfirmer('cle-' + k.id)}
                          >
                            {t('securite.supprimer')}
                          </button>
                        </span>
                      )}
                    </>
                  )}
                </li>
              ))}
            </ul>
          )}
          {cles !== null && cles.length > 0 && <p className="discret">{t('securite.aideSuppressionCle')}</p>}
          {!clesAccesPrisesEnCharge() ? (
            <p className="discret">{t('securite.navigateurSansCles')}</p>
          ) : ajout ? (
            <form
              className="creation-connecteur"
              onSubmit={(e) => {
                e.preventDefault()
                void ajouterCle()
              }}
            >
              <label className="champ">
                {t('securite.nomCle')}
                <input
                  value={nom}
                  maxLength={LONGUEUR_MAX_NOM_CLE}
                  placeholder={t('securite.nomCleExemple')}
                  onChange={(e) => setNom(e.target.value)}
                  autoComplete="off"
                />
              </label>
              <label className="champ">
                {t('connecteur.motDePasse')}
                <input
                  type="password"
                  value={motDePasse}
                  onChange={(e) => setMotDePasse(e.target.value)}
                  autoComplete="current-password"
                />
              </label>
              {totp && (
                <label className="champ">
                  {t('connecteur.code')}
                  <input value={code} inputMode="numeric" autoComplete="one-time-code" onChange={(e) => setCode(e.target.value)} />
                </label>
              )}
              <div className="actions-bandeau">
                <button type="button" className="secondaire" disabled={occupe} onClick={() => setAjout(false)}>
                  {t('commun.annuler')}
                </button>
                <button type="submit" className="principal" disabled={occupe}>
                  {enCours === 'ajout' ? t('commun.patientez') : t('securite.creerCle')}
                </button>
              </div>
            </form>
          ) : (
            <div className="actions-bandeau">
              <button
                type="button"
                className="secondaire"
                disabled={occupe}
                onClick={() => {
                  setAjout(true)
                  setErreur('')
                }}
              >
                {t('securite.ajouterCle')}
              </button>
            </div>
          )}
          <p className="discret">{t('securite.aideCleSecrete')}</p>
        </>
      )}

      <h4>{t('securite.historique')}</h4>
      {echecs && echecs.nombre > 0 && (
        <p className="avertissement">
          {t('securite.echecsEnCours', {
            n: echecs.nombre,
            date: dateComplete(echecs.dernier, langue),
            ip: libelleIP(echecs.ip, langue),
          })}
        </p>
      )}
      {connexions !== null && connexions.length === 0 && <p className="discret">{t('securite.aucuneConnexion')}</p>}
      {connexions !== null && connexions.length > 0 && (
        <ul className="liste-corbeille liste-securite historique-connexions">
          {connexions.map((c, i) => (
            <li key={c.date + i}>
              <span className="infos">
                <span className="nom">
                  <span title={dateComplete(c.date, langue)}>{dateComplete(c.date, langue)}</span> ·{' '}
                  {libelleAppareil(c.systeme, c.navigateur, langue)}
                </span>
                <span className="discret">
                  {libelleIP(c.ip, langue)} · {libelleMethode(c.methode, langue)}
                </span>
              </span>
            </li>
          ))}
        </ul>
      )}
    </section>
  )
}
