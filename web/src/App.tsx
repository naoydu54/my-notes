import { useEffect, useState } from 'react'
import { definirSurSessionExpiree, lireSession, signalerReconnexion, type EtatSession, type ResultatConnexion } from './api'
import { BandeauConnexion } from './BandeauConnexion'
import { MotDePasseOublie, NouveauMotDePasseLien, PremiereInstallation } from './Compte'
import { jetonDuFragment } from './compte'
import { Connexion } from './Connexion'
import { Espace } from './Espace'
import { useT } from './i18n'

export function App() {
  const [session, setSession] = useState<EtatSession | null>(null)
  const [expiree, setExpiree] = useState(false)
  const [erreur, setErreur] = useState('')
  /** Résultat de la dernière connexion (bandeau « dernière connexion »), jusqu'à fermeture. */
  const [infoConnexion, setInfoConnexion] = useState<ResultatConnexion | null>(null)
  /** Écran « Mot de passe oublié ? » affiché à la place de la connexion. */
  const [oubli, setOubli] = useState(false)
  /**
   * Lien de récupération reçu par e-mail (#recuperation=…) : lu une fois au
   * chargement, puis retiré de l'adresse (historique, favoris).
   */
  const [jetonLien, setJetonLien] = useState<string | null>(() => {
    const j = jetonDuFragment(window.location.hash)
    if (j) window.history.replaceState(null, '', window.location.pathname + window.location.search)
    return j
  })
  const t = useT()

  const recharger = () => {
    setErreur('')
    lireSession()
      .then(setSession)
      .catch((e: unknown) => setErreur(e instanceof Error ? e.message : String(e)))
  }

  useEffect(recharger, [])

  // Lien de récupération ouvert dans un onglet où l'application est déjà chargée.
  useEffect(() => {
    const surFragment = () => {
      const j = jetonDuFragment(window.location.hash)
      if (!j) return
      window.history.replaceState(null, '', window.location.pathname + window.location.search)
      setJetonLien(j)
    }
    window.addEventListener('hashchange', surFragment)
    return () => window.removeEventListener('hashchange', surFragment)
  }, [])

  // Session expirée pendant l'utilisation : on redemande la connexion par-dessus
  // l'espace de travail, sans le démonter, pour ne pas perdre une saisie en attente
  // (elle sera enregistrée automatiquement une fois reconnecté).
  useEffect(() => {
    definirSurSessionExpiree(() => setExpiree(true))
    return () => definirSurSessionExpiree(null)
  }, [])

  if (erreur) {
    return (
      <main className="centre">
        <p className="erreur" role="alert">{erreur}</p>
        <button type="button" onClick={recharger}>{t('commun.reessayer')}</button>
      </main>
    )
  }
  if (!session) {
    return <main className="centre"><p>{t('commun.chargement')}</p></main>
  }
  /** Connexion réussie (connexion, installation, récupération). */
  const connecte = (s: ResultatConnexion) => {
    setExpiree(false)
    setOubli(false)
    setJetonLien(null)
    setInfoConnexion(s)
    setSession({ ...s, totp: session.totp, clesAcces: session.clesAcces, compteModifiable: session.compteModifiable })
  }
  if (jetonLien && !session.installation) {
    return <NouveauMotDePasseLien jeton={jetonLien} onConnecte={connecte} onRetour={() => setJetonLien(null)} />
  }
  if (!session.connecte && session.installation) {
    return <PremiereInstallation totp={session.totp} onTermine={(s) => connecte({ ...s, compteModifiable: true })} />
  }
  if (!session.connecte && oubli) {
    return <MotDePasseOublie onConnecte={connecte} onRetour={() => setOubli(false)} />
  }
  if (!session.connecte) {
    return (
      <Connexion
        totp={session.totp}
        clesAcces={session.clesAcces}
        onConnecte={connecte}
        onOublie={session.compteModifiable ? () => setOubli(true) : undefined}
      />
    )
  }

  return (
    <>
      <div className={expiree ? 'masque' : undefined} aria-hidden={expiree || undefined}>
        <Espace
          utilisateur={session.utilisateur}
          bandeau={
            infoConnexion && !expiree ? (
              <BandeauConnexion resultat={infoConnexion} onFermer={() => setInfoConnexion(null)} />
            ) : undefined
          }
          onDeconnecte={() => {
            setInfoConnexion(null)
            // Relit l'état (clés d'accès éventuellement ajoutées entre-temps).
            setSession({ connecte: false, totp: session.totp, clesAcces: session.clesAcces, compteModifiable: session.compteModifiable })
            recharger()
          }}
        />
      </div>
      {expiree && (
        <div className="surcouche-connexion">
          <p className="bandeau">{t('app.sessionExpiree')}</p>
          <Connexion
            totp={session.totp}
            clesAcces={session.clesAcces}
            onConnecte={(s) => {
              setSession({ ...s, totp: session.totp, clesAcces: session.clesAcces })
              setInfoConnexion(s)
              setExpiree(false)
              // Après le rendu : les vues en erreur « Connexion requise » (draw.io…) réessaient.
              setTimeout(signalerReconnexion, 0)
            }}
          />
        </div>
      )}
    </>
  )
}
