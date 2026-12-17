import { useEffect, useState } from 'react'
import { definirSurSessionExpiree, lireSession, signalerReconnexion, type EtatSession, type ResultatConnexion } from './api'
import { BandeauConnexion } from './BandeauConnexion'
import { Connexion } from './Connexion'
import { Espace } from './Espace'
import { useT } from './i18n'

export function App() {
  const [session, setSession] = useState<EtatSession | null>(null)
  const [expiree, setExpiree] = useState(false)
  const [erreur, setErreur] = useState('')
  /** Résultat de la dernière connexion (bandeau « dernière connexion »), jusqu'à fermeture. */
  const [infoConnexion, setInfoConnexion] = useState<ResultatConnexion | null>(null)
  const t = useT()

  const recharger = () => {
    setErreur('')
    lireSession()
      .then(setSession)
      .catch((e: unknown) => setErreur(e instanceof Error ? e.message : String(e)))
  }

  useEffect(recharger, [])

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
  if (!session.connecte) {
    return (
      <Connexion
        totp={session.totp}
        clesAcces={session.clesAcces}
        onConnecte={(s) => {
          setExpiree(false)
          setInfoConnexion(s)
          setSession({ ...s, clesAcces: session.clesAcces })
        }}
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
            setSession({ connecte: false, totp: session.totp, clesAcces: session.clesAcces })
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
