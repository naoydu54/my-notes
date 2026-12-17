// Éditeur de diagrammes draw.io (fichiers `.drawio.svg`), en plein écran.
//
// draw.io est servi par le serveur de notes (/drawio/<version>/) et ouvert dans
// un cadre (iframe) isolé (origine opaque, voir protocole.ts) ; les échanges passent par PontDrawio.
// Le SVG enregistré n'est jamais inséré dans la page de l'application : il est
// seulement transmis à draw.io (dans son cadre) et affiché ailleurs par <img>.

import { useEffect, useRef, useState } from 'react'
import { ecrireFichier, ErreurApi, lireFichier, surReconnexion, urlBrut } from '../api'
import { useThemeAffiche } from '../apparence'
import { BandeauxEnregistrement, Indicateur } from '../Enregistrement'
import type { InfoEtat } from '../enregistreur'
import type { PropsVueFichier } from '../VueFichier'
import { EnregistreurDiagramme } from './enregistreurDiagramme'
import { adresseDrawio, BAC_A_SABLE, PontDrawio } from './protocole'
import { t as tCourant, useT } from '../i18n'

type Etat =
  | { type: 'chargement' }
  | { type: 'erreur'; message: string }
  | { type: 'pret'; enr: EnregistreurDiagramme; contenu: string }

export default function VueDiagramme(p: PropsVueFichier & { titre: string; onFermer?: () => void }) {
  const { chemin, generation, enregistreurRef, onArbreModifie, onAvis } = p
  const titre = p.titre.replace(/\.drawio\.svg$/i, '')
  const [etat, setEtat] = useState<Etat>({ type: 'chargement' })
  const [info, setInfo] = useState<InfoEtat>({ etat: 'enregistre' })
  const [rechargement, setRechargement] = useState(0)
  const version = p.infos?.drawio ?? ''
  const rappels = useRef(p)
  rappels.current = p
  const t = useT()

  useEffect(() => {
    let annule = false
    let enr: EnregistreurDiagramme | null = null
    setEtat({ type: 'chargement' })
    setInfo({ etat: 'enregistre' })
    lireFichier(chemin)
      .then((f) => {
        if (annule) return
        if (!f.modifiable) throw new Error(tCourant('diagramme.nonUtf8'))
        enr = new EnregistreurDiagramme(chemin, f.contenu, f.version, ecrireFichier, (i) => {
          if (!annule) setInfo(i)
        })
        enregistreurRef.current = enr
        setEtat({ type: 'pret', enr, contenu: f.contenu })
      })
      .catch((e: unknown) => {
        if (annule) return
        const message =
          e instanceof ErreurApi && e.statut === 404
            ? tCourant('diagramme.introuvable')
            : e instanceof Error
              ? e.message
              : String(e)
        setEtat({ type: 'erreur', message })
      })
    return () => {
      annule = true
      if (enr) {
        enr.arreter()
        if (enregistreurRef.current === enr) enregistreurRef.current = null
      }
    }
  }, [chemin, generation, rechargement, enregistreurRef])

  const recharger = () => setRechargement((r) => r + 1)

  // Reconnexion après une expiration de session : une vue restée en erreur
  // (« Connexion requise ») ou un éditeur jamais prêt réessaie tout seul.
  const etatRef = useRef(etat)
  etatRef.current = etat
  const cadrePret = useRef(false)
  const [relance, setRelance] = useState(0)
  useEffect(
    () =>
      surReconnexion(() => {
        if (etatRef.current.type === 'erreur') setRechargement((r) => r + 1)
        else if (etatRef.current.type === 'pret' && !cadrePret.current) setRelance((r) => r + 1)
      }),
    [],
  )

  const fermer = () => {
    const f = rappels.current.onFermer
    if (f) f()
    else history.back()
  }

  const entete = (indicateur: boolean) => (
    <header className="entete-note">
      <h1>{titre}</h1>
      {indicateur && <Indicateur info={info} />}
      <a className="bouton-lien secondaire bouton-entete" href={urlBrut(chemin)} target="_blank" rel="noopener noreferrer">
        {t('diagramme.image')}
      </a>
      <button type="button" className="principal" onClick={fermer}>
        {t('commun.fermer')}
      </button>
    </header>
  )

  if (etat.type === 'chargement') {
    return (
      <article className="vue vue-diagramme">
        {entete(false)}
        <p className="discret marge">{t('fichier.chargementDiagramme')}</p>
      </article>
    )
  }
  if (etat.type === 'erreur') {
    return (
      <article className="vue vue-diagramme">
        {entete(false)}
        <div className="marge">
          <p className="erreur" role="alert">
            {etat.message}
          </p>
          <button type="button" className="secondaire" onClick={recharger}>
            {t('commun.reessayer')}
          </button>
        </div>
      </article>
    )
  }
  if (version === '') {
    return (
      <article className="vue vue-diagramme">
        {entete(false)}
        <div className="marge">
          <p>{t('diagramme.nonInstalle')}</p>
          <img className="apercu" src={urlBrut(chemin)} alt={titre} />
        </div>
      </article>
    )
  }
  return (
    <article className="vue vue-diagramme">
      {entete(true)}
      <BandeauxEnregistrement
        info={info}
        enr={etat.enr}
        chemin={chemin}
        quoi="diagramme"
        recharger={recharger}
        onArbreModifie={onArbreModifie}
        onAvis={onAvis}
      />
      <CadreDrawio
        key={`${generation}-${rechargement}-${relance}`}
        onPret={(p) => {
          cadrePret.current = p
        }}
        version={version}
        enr={etat.enr}
        contenu={etat.contenu}
        titre={titre}
        onFermer={fermer}
        onAvis={onAvis}
      />
    </article>
  )
}

interface PropsCadre {
  version: string
  enr: EnregistreurDiagramme
  contenu: string
  titre: string
  onFermer: () => void
  onAvis: (m: string) => void
  /** Prévenu quand l'éditeur est prêt (vrai) ou démonté (faux). */
  onPret?: (pret: boolean) => void
}

function CadreDrawio({ version, enr, contenu, titre, onFermer, onAvis, onPret }: PropsCadre) {
  const cadre = useRef<HTMLIFrameElement | null>(null)
  const [pret, setPret] = useState(false)
  // Thème choisi à l'ouverture (changer de thème recharge l'éditeur sinon).
  const sombre = useThemeAffiche().sombre
  const [adresse] = useState(() => adresseDrawio(version, sombre))
  const t = useT()
  const rappels = useRef({ onFermer, onAvis, onPret })
  rappels.current = { onFermer, onAvis, onPret }
  useEffect(() => {
    rappels.current.onPret?.(pret)
  }, [pret])
  useEffect(() => () => rappels.current.onPret?.(false), [])

  useEffect(() => {
    const pont = new PontDrawio({
      cadre: () => cadre.current?.contentWindow ?? null,
      contenu,
      surContenu: (svg) => enr.contenuRecu(svg),
      surPret: () => setPret(true),
      surQuitter: () => rappels.current.onFermer(),
      surErreur: (m) => rappels.current.onAvis(m),
    })
    enr.avantVider = () => pont.vider()
    enr.enAttente = () => pont.enAttente
    const surMessage = (ev: MessageEvent) => pont.recevoir(ev)
    window.addEventListener('message', surMessage)
    return () => {
      window.removeEventListener('message', surMessage)
      // L'espace a déjà tout enregistré (enr.vider) avant de fermer la vue.
      pont.arreter()
      enr.avantVider = null
      enr.enAttente = () => false
    }
  }, [enr, contenu])

  return (
    <div className="zone-diagramme">
      {!pret && <p className="discret marge chargement-diagramme">{t('diagramme.chargementEditeur')}</p>}
      <iframe
        ref={cadre}
        className={pret ? 'cadre-drawio' : 'cadre-drawio en-chargement'}
        src={adresse}
        title={t('diagramme.editeur', { titre })}
        referrerPolicy="no-referrer"
        sandbox={BAC_A_SABLE}
        // Écriture seule dans le presse-papiers (Copier vers d'autres applications).
        // Pas de clipboard-read : Ctrl+V / Cmd+V passe par l'événement « paste » natif
        // (clipboardData), qui ne demande aucune permission ; draw.io ne lit le
        // presse-papiers par l'API asynchrone qu'en secours (menu Coller, ou si
        // aucun événement « paste » n'est reçu). Le copier-coller interne à draw.io
        // n'en dépend pas. On évite ainsi qu'un diagramme puisse lire le presse-papiers.
        allow="clipboard-write"
      />
    </div>
  )
}
