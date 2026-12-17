import type { ResultatConnexion } from './api'
import { Icone } from './icones'
import { useLangue, useT } from './i18n'
import { contenuBandeau } from './securite'

interface Props {
  resultat: ResultatConnexion
  onFermer: () => void
}

/**
 * Bandeau discret affiché juste après une connexion : date et appareil de la
 * connexion précédente et, mises en évidence, les tentatives échouées depuis.
 * Rien à dire : rien n'est affiché.
 */
export function BandeauConnexion({ resultat, onFermer }: Props) {
  const t = useT()
  const langue = useLangue()
  const contenu = contenuBandeau(resultat, new Date(), langue)
  if (!contenu) return null
  return (
    <div className={contenu.echecs ? 'bandeau-connexion avec-echecs' : 'bandeau-connexion'} role="status">
      <div className="texte">
        {contenu.derniere && <p>{contenu.derniere}</p>}
        {contenu.echecs && (
          <>
            <p className="echecs">
              <strong>{contenu.echecs}</strong>
            </p>
            <p className="discret">{t('bandeau.aideEchecs')}</p>
          </>
        )}
      </div>
      <button type="button" className="fermer-bandeau" aria-label={t('bandeau.fermer')} data-infobulle={t('bandeau.fermer')} onClick={onFermer}>
        <Icone nom="fermer" />
      </button>
    </div>
  )
}
