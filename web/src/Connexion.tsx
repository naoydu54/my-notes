import { useEffect, useRef, useState, type FormEvent } from 'react'
import { debutConnexionCle, finConnexionCle, seConnecter, type ResultatConnexion } from './api'
import {
  clesAccesPrisesEnCharge,
  estAnnulation,
  optionsRequete,
  propositionAutomatiqueDisponible,
  reponseConnexion,
  type IdentifiantCle,
} from './cleAcces'
import { useT } from './i18n'

interface Props {
  totp: boolean
  /** Clés d'accès utilisables avec l'adresse du serveur (ne dit pas s'il en existe d'enregistrées). */
  clesAcces?: boolean
  onConnecte: (s: ResultatConnexion) => void
  /** « Mot de passe oublié ? » (compte créé depuis l'interface) ; absent : lien masqué. */
  onOublie?: () => void
}

/** Un défi du serveur vaut 2 minutes : la proposition automatique est renouvelée avant. */
const RENOUVELLEMENT_PROPOSITION_MS = 100_000

export function Connexion({ totp, clesAcces = false, onConnecte, onOublie }: Props) {
  const [identifiant, setIdentifiant] = useState('')
  const [motDePasse, setMotDePasse] = useState('')
  const [code, setCode] = useState('')
  const [erreur, setErreur] = useState('')
  const [enCours, setEnCours] = useState<'mot-de-passe' | 'cle' | null>(null)
  const t = useT()
  const cleDisponible = clesAcces && clesAccesPrisesEnCharge()
  /** Demande navigator.credentials.get en cours (une seule à la fois). */
  const demande = useRef<AbortController | null>(null)
  const surConnecte = useRef(onConnecte)
  surConnecte.current = onConnecte
  const [relance, setRelance] = useState(0)
  /** Connexion par le bouton en cours : la proposition automatique n'y touche pas. */
  const modale = useRef(false)

  const annulerDemande = () => {
    demande.current?.abort()
    demande.current = null
  }

  /** Cérémonie complète de connexion par clé d'accès ; conditionnelle = proposition automatique. */
  const connexionCle = async (conditionnelle: boolean) => {
    annulerDemande()
    const ctrl = new AbortController()
    demande.current = ctrl
    const debut = await debutConnexionCle()
    if (ctrl.signal.aborted) return
    const cred = await navigator.credentials.get({
      publicKey: optionsRequete(debut.options.publicKey),
      signal: ctrl.signal,
      ...(conditionnelle ? { mediation: 'conditional' as CredentialMediationRequirement } : {}),
    })
    if (!cred || ctrl.signal.aborted) return
    demande.current = null
    if (!conditionnelle) setEnCours('cle')
    const r = await finConnexionCle(debut.ceremonie, reponseConnexion(cred as unknown as IdentifiantCle))
    surConnecte.current({ ...r, totp })
  }

  // Proposition automatique dans le champ identifiant (si le navigateur le permet).
  useEffect(() => {
    if (!cleDisponible) return
    let fini = false
    let minuteur: ReturnType<typeof setTimeout> | undefined
    void propositionAutomatiqueDisponible().then((ok) => {
      if (!ok || fini || modale.current) return
      minuteur = setTimeout(() => setRelance((n) => n + 1), RENOUVELLEMENT_PROPOSITION_MS)
      connexionCle(true).catch((e: unknown) => {
        if (fini || estAnnulation(e)) return
        setErreur(e instanceof Error ? e.message : String(e))
        setEnCours(null)
      })
    })
    return () => {
      fini = true
      clearTimeout(minuteur)
      if (!modale.current) annulerDemande()
    }
  }, [cleDisponible, relance])

  const valider = (e: FormEvent) => {
    e.preventDefault()
    setErreur('')
    setEnCours('mot-de-passe')
    seConnecter(identifiant, motDePasse, code)
      .then((s) => {
        setMotDePasse('')
        annulerDemande()
        onConnecte({ ...s, totp })
      })
      .catch((err: unknown) => {
        setErreur(err instanceof Error ? err.message : String(err))
        setCode('')
      })
      .finally(() => setEnCours(null))
  }

  const avecCle = () => {
    setErreur('')
    setEnCours('cle')
    modale.current = true
    connexionCle(false)
      .catch((e: unknown) => {
        if (!estAnnulation(e)) setErreur(e instanceof Error ? e.message : String(e))
      })
      .finally(() => {
        modale.current = false
        setEnCours(null)
        // Relance la proposition automatique (la demande précédente a été remplacée).
        setRelance((n) => n + 1)
      })
  }

  return (
    <main className="centre">
      <form className="connexion" onSubmit={valider}>
        <h1>Notes</h1>
        <label>
          {t('connexion.identifiant')}
          <input
            name="username"
            autoComplete={cleDisponible ? 'username webauthn' : 'username'}
            autoCapitalize="none"
            autoCorrect="off"
            spellCheck={false}
            required
            value={identifiant}
            onChange={(e) => setIdentifiant(e.target.value)}
          />
        </label>
        <label>
          {t('connexion.motDePasse')}
          <input
            name="password"
            type="password"
            autoComplete="current-password"
            required
            value={motDePasse}
            onChange={(e) => setMotDePasse(e.target.value)}
          />
        </label>
        {totp && (
          <label>
            {t('connexion.code')}
            <input
              name="one-time-code"
              inputMode="numeric"
              autoComplete="one-time-code"
              pattern="[0-9]{6}"
              maxLength={6}
              required
              value={code}
              onChange={(e) => setCode(e.target.value.replace(/\D/g, ''))}
            />
          </label>
        )}
        {erreur && <p className="erreur" role="alert">{erreur}</p>}
        <button type="submit" disabled={enCours !== null}>
          {enCours === 'mot-de-passe' ? t('connexion.enCours') : t('connexion.seConnecter')}
        </button>
        {cleDisponible && (
          <>
            <p className="separateur-connexion discret">{t('connexion.ou')}</p>
            <button type="button" className="secondaire" disabled={enCours !== null} onClick={avecCle}>
              {enCours === 'cle' ? t('connexion.cleAccesEnCours') : t('connexion.avecCleAcces')}
            </button>
          </>
        )}
        {onOublie && (
          <button type="button" className="lien" onClick={onOublie}>
            {t('recuperation.oublie')}
          </button>
        )}
      </form>
    </main>
  )
}
