import { useState } from 'react'
import { ecrireFichier, ErreurApi } from './api'
import { cheminCopieConflit } from './chemins'
import type { Enregistreur, InfoEtat } from './enregistreur'
import { t as tCourant, useT, type Cle } from './i18n'

export const LIBELLES: Record<InfoEtat['etat'], Cle> = {
  enregistre: 'enregistrement.enregistre',
  modifie: 'enregistrement.enCours',
  enregistrement: 'enregistrement.enCours',
  erreur: 'enregistrement.erreur',
  conflit: 'enregistrement.conflit',
}

/** Indicateur d'enregistrement (enregistré / en cours / erreur / conflit). */
export function Indicateur({ info }: { info: InfoEtat }) {
  const t = useT()
  return (
    <span className={`indicateur etat-${info.etat}`} role="status" title={info.message}>
      {t(LIBELLES[info.etat])}
    </span>
  )
}

/** Écrit la version de l'utilisateur dans une copie « (conflit …) » à côté de l'original. */
export async function garderCopie(chemin: string, contenu: string): Promise<string> {
  const date = new Date()
  for (let rang = 1; rang <= 20; rang++) {
    const copie = cheminCopieConflit(chemin, date, rang)
    try {
      await ecrireFichier(copie, contenu, '')
      return copie
    } catch (e) {
      if (!(e instanceof ErreurApi && e.statut === 409)) throw e
    }
  }
  throw new Error(tCourant('enregistrement.pasDeNomLibre'))
}

interface Props {
  info: InfoEtat
  enr: Enregistreur
  chemin: string
  /** Nature du fichier (accord des messages). */
  quoi: 'note' | 'dessin' | 'diagramme'
  recharger: () => void
  onArbreModifie: () => void
  onAvis: (message: string) => void
}

/** Bandeaux d'erreur et de conflit, avec les choix proposés à l'utilisateur. */
export function BandeauxEnregistrement({ info, enr, chemin, quoi, recharger, onArbreModifie, onAvis }: Props) {
  const [occupe, setOccupe] = useState(false)
  const t = useT()
  const agir = (f: () => Promise<void>) => {
    setOccupe(true)
    f()
      .catch((e: unknown) => onAvis(e instanceof Error ? e.message : String(e)))
      .finally(() => setOccupe(false))
  }
  if (info.etat === 'erreur') {
    return (
      <p className="bandeau bandeau-erreur" role="alert">
        {t('enregistrement.impossible', { message: info.message ?? '' })}
        {info.definitif ? '' : ' ' + t('enregistrement.nouvelEssai')}
      </p>
    )
  }
  if (info.etat !== 'conflit') return null
  const disparu: Record<Props['quoi'], Cle> = {
    note: 'enregistrement.noteDisparue',
    dessin: 'enregistrement.dessinDisparu',
    diagramme: 'enregistrement.diagrammeDisparu',
  }
  const modifie: Record<Props['quoi'], Cle> = {
    note: 'enregistrement.noteModifieeAilleurs',
    dessin: 'enregistrement.dessinModifieAilleurs',
    diagramme: 'enregistrement.diagrammeModifieAilleurs',
  }
  return (
    <div className="bandeau bandeau-conflit" role="alert">
      <p>
        {t(info.disparu ? disparu[quoi] : modifie[quoi])} {t('enregistrement.nonEnregistrees')}
      </p>
      <div className="actions-bandeau">
        {info.disparu ? (
          <button
            type="button"
            className="secondaire"
            disabled={occupe}
            onClick={() =>
              agir(async () => {
                await ecrireFichier(chemin, enr.contenuActuel(), '')
                onArbreModifie()
                recharger()
              })
            }
          >
            {t('enregistrement.recreer')}
          </button>
        ) : (
          <button type="button" className="secondaire" disabled={occupe} onClick={recharger}>
            {t('enregistrement.recharger')}
          </button>
        )}
        <button
          type="button"
          className="secondaire"
          disabled={occupe}
          onClick={() =>
            agir(async () => {
              const copie = await garderCopie(chemin, enr.contenuActuel())
              onArbreModifie()
              onAvis(t('enregistrement.copieEnregistree', { copie }))
              recharger()
            })
          }
        >
          {t('enregistrement.garderCopie')}
        </button>
      </div>
    </div>
  )
}
