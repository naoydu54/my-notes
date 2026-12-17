import { useEffect, useState, type FormEvent } from 'react'
import {
  changerMotDePasse,
  configurerEmail,
  demanderLienRecuperation,
  installer,
  lireCompte,
  messageErreur,
  recupererParCle,
  recupererParLien,
  regenererCleRecuperation,
  testerEmail,
  type ConfigEmail,
  type EtatCompte,
  type ResultatConnexion,
} from './api'
import { identifiantValide, LONGUEUR_MIN_MOT_DE_PASSE, portParDefaut, problemeNouveauMotDePasse } from './compte'
import { ChampCopiable } from './ConnecteurIA'
import { useLangue, useT } from './i18n'
import { dateRelative } from './securite'

const message = messageErreur

/** Nouveau mot de passe + confirmation (champs contrôlés). */
function ChampsNouveauMotDePasse(props: {
  valeur: string
  confirmation: string
  onValeur: (v: string) => void
  onConfirmation: (v: string) => void
  libelle?: string
}) {
  const t = useT()
  return (
    <>
      <label>
        {props.libelle ?? t('compte.nouveauMotDePasse')}
        <input
          type="password"
          name="new-password"
          autoComplete="new-password"
          minLength={LONGUEUR_MIN_MOT_DE_PASSE}
          required
          value={props.valeur}
          onChange={(e) => props.onValeur(e.target.value)}
        />
        <span className="discret">{t('installation.aideMotDePasse', { min: LONGUEUR_MIN_MOT_DE_PASSE })}</span>
      </label>
      <label>
        {t('installation.confirmation')}
        <input
          type="password"
          name="confirm-password"
          autoComplete="new-password"
          required
          value={props.confirmation}
          onChange={(e) => props.onConfirmation(e.target.value)}
        />
      </label>
    </>
  )
}

/** Clé de récupération tout juste créée : affichée une seule fois. */
export function CleRecuperationAffichee({ cle, intro, onConfirme }: { cle: string; intro?: string; onConfirme: () => void }) {
  const t = useT()
  const [notee, setNotee] = useState(false)
  return (
    <div className="cle-recuperation">
      {intro && <p className="avis-securite">{intro}</p>}
      <p>{t('recuperation.cleExplication')}</p>
      <ChampCopiable libelle={t('recuperation.cleTitre')} valeur={cle} />
      <label className="case">
        <input type="checkbox" checked={notee} onChange={(e) => setNotee(e.target.checked)} /> {t('recuperation.cleNotee')}
      </label>
      <button type="button" className="principal" disabled={!notee} onClick={onConfirme}>
        {t('installation.continuer')}
      </button>
    </div>
  )
}

/** Mot de passe (et code TOTP) redemandés avant une action sensible. */
function ChampsConfirmation(props: { totp: boolean; motDePasse: string; code: string; onMotDePasse: (v: string) => void; onCode: (v: string) => void }) {
  const t = useT()
  return (
    <>
      <label className="champ">
        {t('connecteur.motDePasse')}
        <input type="password" autoComplete="current-password" value={props.motDePasse} onChange={(e) => props.onMotDePasse(e.target.value)} />
      </label>
      {props.totp && (
        <label className="champ">
          {t('connecteur.code')}
          <input value={props.code} inputMode="numeric" autoComplete="one-time-code" onChange={(e) => props.onCode(e.target.value)} />
        </label>
      )}
    </>
  )
}

/**
 * Réglage de l'envoi d'e-mails. motDePasseConnu : mot de passe du compte déjà
 * saisi (installation) ; sinon il est redemandé.
 */
export function FormulaireEmail(props: {
  email: ConfigEmail | undefined
  totp: boolean
  motDePasseConnu?: string
  onChange: () => Promise<void> | void
}) {
  const t = useT()
  const e = props.email
  const configure = e !== undefined && e.source !== ''
  const [edition, setEdition] = useState(!configure)
  const [serveur, setServeur] = useState(e?.serveur ?? '')
  const [securite, setSecurite] = useState<string>(e?.securite ?? 'starttls')
  const [port, setPort] = useState(String(e?.port ?? 587))
  const [utilisateur, setUtilisateur] = useState(e?.utilisateur ?? '')
  const [mdpSmtp, setMdpSmtp] = useState('')
  const [expediteur, setExpediteur] = useState(e?.expediteur ?? '')
  const [adresse, setAdresse] = useState(e?.adresse ?? '')
  const [motDePasse, setMotDePasse] = useState('')
  const [code, setCode] = useState('')
  const [erreur, setErreur] = useState('')
  const [avis, setAvis] = useState('')
  const [enCours, setEnCours] = useState<string | null>(null)

  const mdpCompte = props.motDePasseConnu ?? motDePasse

  const agir = async (quoi: string, f: () => Promise<void>) => {
    setEnCours(quoi)
    setErreur('')
    setAvis('')
    try {
      await f()
    } catch (err) {
      setErreur(message(err))
    } finally {
      setEnCours(null)
    }
  }

  const enregistrer = (ev: FormEvent) => {
    ev.preventDefault()
    if (serveur.trim() === '' || adresse.trim() === '' || (expediteur.trim() === '' && utilisateur.trim() === '')) {
      setErreur(t('email.champManquant'))
      return
    }
    if (mdpCompte === '') {
      setErreur(t('connecteur.saisirMotDePasse'))
      return
    }
    void agir('enregistrer', async () => {
      await configurerEmail({
        motDePasse: mdpCompte,
        code: code.trim(),
        serveur: serveur.trim(),
        port: Number(port),
        securite,
        utilisateur: utilisateur.trim(),
        motDePasseSmtp: mdpSmtp,
        motDePasseSmtpInchange: configure && e?.motDePasseDefini === true && mdpSmtp === '',
        expediteur: (expediteur.trim() || utilisateur.trim()),
        adresse: adresse.trim(),
      })
      setMotDePasse('')
      setCode('')
      setMdpSmtp('')
      setEdition(false)
      await props.onChange()
      setAvis(t('email.enregistre'))
    })
  }

  const desactiver = () => {
    if (mdpCompte === '') {
      setEdition(true)
      setErreur(t('connecteur.saisirMotDePasse'))
      return
    }
    void agir('desactiver', async () => {
      await configurerEmail({ motDePasse: mdpCompte, code: code.trim(), desactiver: true })
      setMotDePasse('')
      setCode('')
      await props.onChange()
      setEdition(true)
      setAvis(t('email.desactive'))
    })
  }

  const tester = () =>
    void agir('tester', async () => {
      const r = await testerEmail()
      setAvis(t('email.testReussi', { adresse: r.adresse }))
    })

  const occupe = enCours !== null
  const libelleSecurite = (s: string | undefined) =>
    s === 'tls' ? t('email.securiteTLS') : s === 'aucune' ? t('email.securiteAucune') : t('email.securiteStartTLS')

  return (
    <div className="formulaire-email">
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
      {e?.source === 'variables' ? (
        <>
          <p>{t('email.resume', { adresse: e.adresse ?? '', serveur: e.serveur ?? '', port: String(e.port ?? ''), securite: libelleSecurite(e.securite) })}</p>
          <p className="discret">{t('email.parVariables')}</p>
        </>
      ) : configure && !edition ? (
        <p>{t('email.resume', { adresse: e.adresse ?? '', serveur: e.serveur ?? '', port: String(e.port ?? ''), securite: libelleSecurite(e.securite) })}</p>
      ) : (
        <form className="creation-connecteur" onSubmit={enregistrer}>
          <label className="champ">
            {t('email.adresse')}
            <input type="email" autoComplete="email" value={adresse} onChange={(ev) => setAdresse(ev.target.value)} />
          </label>
          <label className="champ">
            {t('email.serveur')}
            <input value={serveur} placeholder="smtp.exemple.fr" autoCapitalize="none" spellCheck={false} onChange={(ev) => setServeur(ev.target.value)} />
          </label>
          <div className="ligne-formulaire">
            <label className="champ">
              {t('email.securite')}
              <select
                value={securite}
                onChange={(ev) => {
                  setSecurite(ev.target.value)
                  setPort(String(portParDefaut(ev.target.value)))
                }}
              >
                <option value="tls">{t('email.securiteTLS')}</option>
                <option value="starttls">{t('email.securiteStartTLS')}</option>
                <option value="aucune">{t('email.securiteAucune')}</option>
              </select>
            </label>
            <label className="champ">
              {t('email.port')}
              <input inputMode="numeric" value={port} onChange={(ev) => setPort(ev.target.value.replace(/\D/g, ''))} />
            </label>
          </div>
          <label className="champ">
            {t('email.utilisateur')}
            <input autoComplete="off" autoCapitalize="none" spellCheck={false} value={utilisateur} onChange={(ev) => setUtilisateur(ev.target.value)} />
          </label>
          <label className="champ">
            {t('email.motDePasse')}
            <input
              type="password"
              autoComplete="off"
              value={mdpSmtp}
              placeholder={configure && e?.motDePasseDefini ? t('email.motDePasseInchange') : ''}
              onChange={(ev) => setMdpSmtp(ev.target.value)}
            />
            <span className="discret">{t('email.aideMotDePasse')}</span>
          </label>
          <label className="champ">
            {t('email.expediteur')}
            <input type="email" autoComplete="off" value={expediteur} placeholder={utilisateur} onChange={(ev) => setExpediteur(ev.target.value)} />
          </label>
          {props.motDePasseConnu === undefined ? (
            <ChampsConfirmation totp={props.totp} motDePasse={motDePasse} code={code} onMotDePasse={setMotDePasse} onCode={setCode} />
          ) : (
            props.totp && (
              <label className="champ">
                {t('connecteur.code')}
                <input value={code} inputMode="numeric" autoComplete="one-time-code" onChange={(ev) => setCode(ev.target.value)} />
              </label>
            )
          )}
          <div className="actions-bandeau">
            {configure && (
              <button type="button" className="secondaire" disabled={occupe} onClick={() => setEdition(false)}>
                {t('commun.annuler')}
              </button>
            )}
            <button type="submit" className="principal" disabled={occupe}>
              {enCours === 'enregistrer' ? t('commun.patientez') : t('email.enregistrer')}
            </button>
          </div>
        </form>
      )}
      {configure && (
        <div className="actions-bandeau">
          <button type="button" className="secondaire" disabled={occupe} onClick={tester}>
            {enCours === 'tester' ? t('commun.patientez') : t('email.tester')}
          </button>
          {e.source === 'interface' && !edition && (
            <>
              <button type="button" className="secondaire" disabled={occupe} onClick={() => setEdition(true)}>
                {t('email.modifier')}
              </button>
              <button type="button" className="secondaire danger-texte" disabled={occupe} onClick={desactiver}>
                {enCours === 'desactiver' ? t('commun.patientez') : t('email.desactiver')}
              </button>
            </>
          )}
        </div>
      )}
    </div>
  )
}

/**
 * Première installation : code d'installation, identifiant, mot de passe ;
 * puis clé de récupération (une seule fois) ; puis e-mail (facultatif).
 */
export function PremiereInstallation({ totp, onTermine }: { totp: boolean; onTermine: (r: ResultatConnexion) => void }) {
  const t = useT()
  const [code, setCode] = useState('')
  const [identifiant, setIdentifiant] = useState('')
  const [motDePasse, setMotDePasse] = useState('')
  const [confirmation, setConfirmation] = useState('')
  const [erreur, setErreur] = useState('')
  const [enCours, setEnCours] = useState(false)
  const [resultat, setResultat] = useState<ResultatConnexion | null>(null)
  const [etape, setEtape] = useState<'formulaire' | 'cle' | 'email'>('formulaire')
  const [compte, setCompte] = useState<EtatCompte | null>(null)

  const valider = (e: FormEvent) => {
    e.preventDefault()
    const pb =
      (code.trim() === '' ? t('compte.codeManquant') : '') ||
      (!identifiantValide(identifiant) ? t('compte.identifiantManquant') : '') ||
      (() => {
        const p = problemeNouveauMotDePasse(motDePasse, confirmation)
        return p ? t(p, { min: LONGUEUR_MIN_MOT_DE_PASSE }) : ''
      })()
    if (pb) {
      setErreur(pb)
      return
    }
    setErreur('')
    setEnCours(true)
    installer(code.trim(), identifiant.trim(), motDePasse)
      .then((r) => {
        setResultat({ ...r, totp })
        setConfirmation('')
        setEtape(r.cleRecuperation ? 'cle' : 'email')
      })
      .catch((err: unknown) => setErreur(message(err)))
      .finally(() => setEnCours(false))
  }

  const terminer = () => {
    setMotDePasse('')
    if (resultat) onTermine({ ...resultat, cleRecuperation: undefined })
  }

  const rechargerCompte = async () => {
    setCompte(await lireCompte())
  }

  return (
    <main className="centre">
      <div className="connexion installation">
        <h1>{t('installation.titre')}</h1>
        {etape === 'formulaire' && (
          <form className="connexion" onSubmit={valider}>
            <p>{t('installation.intro')}</p>
            <label>
              {t('installation.code')}
              <input
                name="code-installation"
                autoComplete="off"
                autoCapitalize="characters"
                spellCheck={false}
                placeholder="XXXX-XXXX"
                required
                value={code}
                onChange={(e) => setCode(e.target.value)}
              />
              <span className="discret">{t('installation.aideCode')}</span>
            </label>
            <label>
              {t('connexion.identifiant')}
              <input
                name="username"
                autoComplete="username"
                autoCapitalize="none"
                autoCorrect="off"
                spellCheck={false}
                required
                value={identifiant}
                onChange={(e) => setIdentifiant(e.target.value)}
              />
            </label>
            <ChampsNouveauMotDePasse
              libelle={t('connexion.motDePasse')}
              valeur={motDePasse}
              confirmation={confirmation}
              onValeur={setMotDePasse}
              onConfirmation={setConfirmation}
            />
            {erreur && (
              <p className="erreur" role="alert">
                {erreur}
              </p>
            )}
            <button type="submit" disabled={enCours}>
              {enCours ? t('installation.enCours') : t('installation.creer')}
            </button>
          </form>
        )}
        {etape === 'cle' && resultat?.cleRecuperation && (
          <CleRecuperationAffichee cle={resultat.cleRecuperation} onConfirme={() => setEtape('email')} />
        )}
        {etape === 'email' && (
          <>
            <h2 className="sous-titre">{t('email.etapeInstallation')}</h2>
            <p className="discret">{t('email.explication')}</p>
            {compte === null ? (
              <div className="actions-bandeau">
                <button type="button" className="secondaire" onClick={terminer}>
                  {t('email.plusTard')}
                </button>
                <button type="button" className="principal" onClick={() => void rechargerCompte().catch((e: unknown) => setErreur(message(e)))}>
                  {t('email.configurer')}
                </button>
              </div>
            ) : (
              <>
                <FormulaireEmail email={compte.email} totp={totp} motDePasseConnu={motDePasse} onChange={rechargerCompte} />
                <div className="actions-bandeau">
                  <button type="button" className="principal" onClick={terminer}>
                    {t('email.terminer')}
                  </button>
                </div>
              </>
            )}
            {erreur && (
              <p className="erreur" role="alert">
                {erreur}
              </p>
            )}
          </>
        )}
      </div>
    </main>
  )
}

/** « Mot de passe oublié ? » : clé de récupération, ou lien par e-mail. */
export function MotDePasseOublie({ onConnecte, onRetour }: { onConnecte: (r: ResultatConnexion) => void; onRetour: () => void }) {
  const t = useT()
  const [cle, setCle] = useState('')
  const [nouveau, setNouveau] = useState('')
  const [confirmation, setConfirmation] = useState('')
  const [erreur, setErreur] = useState('')
  const [avis, setAvis] = useState('')
  const [enCours, setEnCours] = useState<string | null>(null)
  const [resultat, setResultat] = useState<ResultatConnexion | null>(null)

  const valider = (e: FormEvent) => {
    e.preventDefault()
    const p = cle.trim() === '' ? 'recuperation.cleManquante' : problemeNouveauMotDePasse(nouveau, confirmation)
    if (p) {
      setErreur(t(p, { min: LONGUEUR_MIN_MOT_DE_PASSE }))
      return
    }
    setErreur('')
    setAvis('')
    setEnCours('cle')
    recupererParCle(cle.trim(), nouveau)
      .then((r) => {
        setNouveau('')
        setConfirmation('')
        setCle('')
        if (r.cleRecuperation) setResultat(r)
        else onConnecte(r)
      })
      .catch((err: unknown) => setErreur(message(err)))
      .finally(() => setEnCours(null))
  }

  const parEmail = () => {
    setErreur('')
    setAvis('')
    setEnCours('email')
    demanderLienRecuperation()
      .then(() => setAvis(t('recuperation.emailEnvoye')))
      .catch((err: unknown) => setErreur(message(err)))
      .finally(() => setEnCours(null))
  }

  if (resultat?.cleRecuperation) {
    return (
      <main className="centre">
        <div className="connexion">
          <h1>{t('recuperation.titre')}</h1>
          <CleRecuperationAffichee
            cle={resultat.cleRecuperation}
            intro={t('recuperation.nouvelleCle')}
            onConfirme={() => onConnecte({ ...resultat, cleRecuperation: undefined })}
          />
        </div>
      </main>
    )
  }

  return (
    <main className="centre">
      <div className="connexion">
        <h1>{t('recuperation.titre')}</h1>
        <form className="connexion" onSubmit={valider}>
          <h2 className="sous-titre">{t('recuperation.avecCle')}</h2>
          <label>
            {t('recuperation.cleSaisie')}
            <input
              autoComplete="off"
              autoCapitalize="characters"
              spellCheck={false}
              required
              value={cle}
              onChange={(e) => setCle(e.target.value)}
            />
          </label>
          <ChampsNouveauMotDePasse valeur={nouveau} confirmation={confirmation} onValeur={setNouveau} onConfirmation={setConfirmation} />
          <p className="discret">{t('recuperation.aideSessions')}</p>
          <button type="submit" disabled={enCours !== null}>
            {enCours === 'cle' ? t('commun.patientez') : t('recuperation.valider')}
          </button>
        </form>
        <p className="separateur-connexion discret">{t('connexion.ou')}</p>
        <p className="discret">{t('recuperation.aideEmail')}</p>
        <button type="button" className="secondaire" disabled={enCours !== null} onClick={parEmail}>
          {enCours === 'email' ? t('commun.patientez') : t('recuperation.parEmail')}
        </button>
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
        <button type="button" className="lien" onClick={onRetour}>
          {t('recuperation.retour')}
        </button>
      </div>
    </main>
  )
}

/** Lien reçu par e-mail : choix du nouveau mot de passe. */
export function NouveauMotDePasseLien({ jeton, onConnecte, onRetour }: { jeton: string; onConnecte: (r: ResultatConnexion) => void; onRetour: () => void }) {
  const t = useT()
  const [nouveau, setNouveau] = useState('')
  const [confirmation, setConfirmation] = useState('')
  const [erreur, setErreur] = useState('')
  const [enCours, setEnCours] = useState(false)

  const valider = (e: FormEvent) => {
    e.preventDefault()
    const p = problemeNouveauMotDePasse(nouveau, confirmation)
    if (p) {
      setErreur(t(p, { min: LONGUEUR_MIN_MOT_DE_PASSE }))
      return
    }
    setErreur('')
    setEnCours(true)
    recupererParLien(jeton, nouveau)
      .then(onConnecte)
      .catch((err: unknown) => setErreur(message(err)))
      .finally(() => setEnCours(false))
  }

  return (
    <main className="centre">
      <form className="connexion" onSubmit={valider}>
        <h1>{t('recuperation.lienTitre')}</h1>
        <ChampsNouveauMotDePasse valeur={nouveau} confirmation={confirmation} onValeur={setNouveau} onConfirmation={setConfirmation} />
        <p className="discret">{t('recuperation.aideSessions')}</p>
        {erreur && (
          <p className="erreur" role="alert">
            {erreur}
          </p>
        )}
        <button type="submit" disabled={enCours}>
          {enCours ? t('commun.patientez') : t('recuperation.valider')}
        </button>
        <button type="button" className="lien" onClick={onRetour}>
          {t('recuperation.retour')}
        </button>
      </form>
    </main>
  )
}

/** Réglages → Sécurité : mot de passe, clé de récupération, e-mail. */
export function CompteSecurite() {
  const t = useT()
  const langue = useLangue()
  const [compte, setCompte] = useState<EtatCompte | null>(null)
  const [erreur, setErreur] = useState('')
  const [avis, setAvis] = useState('')
  const [enCours, setEnCours] = useState<string | null>(null)
  // Changement de mot de passe.
  const [changement, setChangement] = useState(false)
  const [ancien, setAncien] = useState('')
  const [nouveau, setNouveau] = useState('')
  const [confirmation, setConfirmation] = useState('')
  const [code, setCode] = useState('')
  // Nouvelle clé de récupération.
  const [regeneration, setRegeneration] = useState(false)
  const [mdpCle, setMdpCle] = useState('')
  const [codeCle, setCodeCle] = useState('')
  const [nouvelleCle, setNouvelleCle] = useState('')

  const charger = async () => {
    setCompte(await lireCompte())
  }

  useEffect(() => {
    charger().catch((e: unknown) => setErreur(message(e)))
  }, [])

  if (compte === null) return erreur ? <p className="erreur">{erreur}</p> : null
  if (!compte.modifiable) {
    return (
      <>
        <h4>{t('compte.titre')}</h4>
        <p className="discret">{t('compte.parConfiguration')}</p>
      </>
    )
  }

  const changer = (e: FormEvent) => {
    e.preventDefault()
    const p = ancien === '' ? 'connecteur.saisirMotDePasse' : problemeNouveauMotDePasse(nouveau, confirmation)
    if (p) {
      setErreur(t(p, { min: LONGUEUR_MIN_MOT_DE_PASSE }))
      return
    }
    setEnCours('changer')
    setErreur('')
    setAvis('')
    changerMotDePasse(ancien, compte.totp ? code.trim() : '', nouveau)
      .then((r) => {
        setAncien('')
        setNouveau('')
        setConfirmation('')
        setCode('')
        setChangement(false)
        setAvis(t('compte.motDePasseChange', { n: r.autresDeconnectes }))
      })
      .catch((err: unknown) => setErreur(message(err)))
      .finally(() => setEnCours(null))
  }

  const regenerer = (e: FormEvent) => {
    e.preventDefault()
    if (mdpCle === '') {
      setErreur(t('connecteur.saisirMotDePasse'))
      return
    }
    setEnCours('cle')
    setErreur('')
    setAvis('')
    regenererCleRecuperation(mdpCle, compte.totp ? codeCle.trim() : '')
      .then(async (r) => {
        setMdpCle('')
        setCodeCle('')
        setRegeneration(false)
        setNouvelleCle(r.cle)
        await charger()
      })
      .catch((err: unknown) => setErreur(message(err)))
      .finally(() => setEnCours(null))
  }

  const occupe = enCours !== null
  return (
    <>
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
      <h4>{t('compte.changerMotDePasse')}</h4>
      {changement ? (
        <form className="creation-connecteur formulaire-compte" onSubmit={changer}>
          <label className="champ">
            {t('compte.ancienMotDePasse')}
            <input type="password" autoComplete="current-password" value={ancien} onChange={(e) => setAncien(e.target.value)} />
          </label>
          {compte.totp && (
            <label className="champ">
              {t('connecteur.code')}
              <input value={code} inputMode="numeric" autoComplete="one-time-code" onChange={(e) => setCode(e.target.value)} />
            </label>
          )}
          <ChampsNouveauMotDePasse valeur={nouveau} confirmation={confirmation} onValeur={setNouveau} onConfirmation={setConfirmation} />
          <p className="discret">{t('compte.aideChangement')}</p>
          <div className="actions-bandeau">
            <button type="button" className="secondaire" disabled={occupe} onClick={() => setChangement(false)}>
              {t('commun.annuler')}
            </button>
            <button type="submit" className="principal" disabled={occupe}>
              {enCours === 'changer' ? t('commun.patientez') : t('compte.changerMotDePasse')}
            </button>
          </div>
        </form>
      ) : (
        <div className="actions-bandeau">
          <button type="button" className="secondaire" disabled={occupe} onClick={() => setChangement(true)}>
            {t('compte.changerMotDePasse')}
          </button>
        </div>
      )}

      <h4>{t('recuperation.cleTitre')}</h4>
      {nouvelleCle ? (
        <CleRecuperationAffichee cle={nouvelleCle} onConfirme={() => setNouvelleCle('')} />
      ) : (
        <>
          <p className="discret">
            {compte.recuperation
              ? t('recuperation.cleCreeeLe', { quand: dateRelative(compte.recuperation.creee, new Date(), langue) })
              : t('recuperation.aucuneCle')}
          </p>
          {regeneration ? (
            <form className="creation-connecteur" onSubmit={regenerer}>
              <ChampsConfirmation totp={compte.totp} motDePasse={mdpCle} code={codeCle} onMotDePasse={setMdpCle} onCode={setCodeCle} />
              <p className="discret">{t('recuperation.aideRegenerer')}</p>
              <div className="actions-bandeau">
                <button type="button" className="secondaire" disabled={occupe} onClick={() => setRegeneration(false)}>
                  {t('commun.annuler')}
                </button>
                <button type="submit" className="principal" disabled={occupe}>
                  {enCours === 'cle' ? t('commun.patientez') : t('recuperation.regenerer')}
                </button>
              </div>
            </form>
          ) : (
            <div className="actions-bandeau">
              <button type="button" className="secondaire" disabled={occupe} onClick={() => setRegeneration(true)}>
                {t('recuperation.regenerer')}
              </button>
            </div>
          )}
        </>
      )}

      <h4>{t('email.titre')}</h4>
      <p className="discret">{t('email.explication')}</p>
      {compte.email?.source === '' && <p className="discret">{t('email.aucun')}</p>}
      <FormulaireEmail email={compte.email} totp={compte.totp} onChange={charger} />
    </>
  )
}
