import { useState, type FormEvent } from 'react'
import type { Preferences, ReglagesJournal } from './api'
import { Dialogue } from './Dialogue'
import { Securite } from './Securite'
import { choisirTheme, THEME_AUTO, THEMES, themeChoisi } from './apparence'
import { DOSSIER_JOURNAL_DEFAUT, DOSSIER_MODELES_DEFAUT, verifierCheminReglage } from './modeles'
import { choisirReduction, reductionActivee } from './editeur/photos'
import { choisirLangue, choixLangue, LANGUE_AUTO, LANGUES, NOMS_LANGUES, useT, type ChoixLangue } from './i18n'

interface Props {
  prefs: Preferences
  /** Dossiers existants (suggestions). */
  dossiers: string[]
  /** Notes .md existantes (suggestions pour le modèle du journal). */
  notes: string[]
  onEnregistrer: (journal: ReglagesJournal, modeles: { dossier: string }) => void
  onFermer: () => void
  /** La session courante a été fermée depuis la section Sécurité. */
  onDeconnecte?: () => void
}

/** Réglages : apparence, langue et images (cet appareil), note du jour et modèles (partagés), sécurité du compte. */
export function Reglages({ prefs, dossiers, notes, onEnregistrer, onFermer, onDeconnecte }: Props) {
  const [dossierJournal, setDossierJournal] = useState(prefs.journal?.dossier ?? '')
  const [modeleJournal, setModeleJournal] = useState(prefs.journal?.modele ?? '')
  const [dossierModeles, setDossierModeles] = useState(prefs.modeles?.dossier ?? '')
  const [erreur, setErreur] = useState('')
  const [theme, setTheme] = useState(themeChoisi)
  const changerTheme = (id: string) => {
    setTheme(id)
    choisirTheme(id) // appliqué tout de suite, sur cet appareil
  }
  const [langue, setLangue] = useState<ChoixLangue>(choixLangue)
  const changerLangue = (l: ChoixLangue) => {
    setLangue(l)
    choisirLangue(l) // appliqué tout de suite, sur cet appareil
  }
  const [reduire, setReduire] = useState(reductionActivee)
  const changerReduction = (actif: boolean) => {
    setReduire(actif)
    choisirReduction(actif) // appliqué tout de suite, sur cet appareil
  }
  const t = useT()

  const valider = (e?: FormEvent) => {
    e?.preventDefault()
    const pb =
      verifierCheminReglage(dossierJournal, false) ||
      verifierCheminReglage(modeleJournal, true) ||
      verifierCheminReglage(dossierModeles, false)
    if (pb) {
      setErreur(pb)
      return
    }
    const journal: ReglagesJournal = { dossier: dossierJournal.trim() }
    if (modeleJournal.trim() !== '') journal.modele = modeleJournal.trim()
    onEnregistrer(journal, { dossier: dossierModeles.trim() })
  }

  return (
    <Dialogue
      titre={t('reglages.titre')}
      classe="large"
      onFermer={onFermer}
      actions={
        <>
          <button type="button" className="secondaire" onClick={onFermer}>
            {t('commun.annuler')}
          </button>
          <button type="submit" form="formulaire-reglages" className="principal">
            {t('commun.enregistrer')}
          </button>
        </>
      }
    >
      <form id="formulaire-reglages" onSubmit={valider}>
        <h3 className="sous-titre">{t('reglages.apparence')}</h3>
        <div className="choix-themes" role="radiogroup" aria-label={t('reglages.themeCouleur')}>
          {[{ id: THEME_AUTO, nom: 'reglages.automatique' as const }, ...THEMES].map((th) => (
            <button
              key={th.id}
              type="button"
              role="radio"
              aria-checked={theme === th.id}
              className="secondaire"
              onClick={() => changerTheme(th.id)}
            >
              <span className={`vignette-theme v-${th.id}`} aria-hidden="true">
                <span />
                <span>
                  <i />
                </span>
              </span>
              {t(th.nom)}
            </button>
          ))}
        </div>
        <p className="discret">{t('reglages.aideTheme')}</p>
        <h3 className="sous-titre">{t('reglages.langue')}</h3>
        <div className="choix-langues" role="radiogroup" aria-label={t('reglages.langueInterface')}>
          {([LANGUE_AUTO, ...LANGUES] as ChoixLangue[]).map((l) => (
            <button
              key={l}
              type="button"
              role="radio"
              aria-checked={langue === l}
              className="secondaire"
              lang={l === LANGUE_AUTO ? undefined : l}
              onClick={() => changerLangue(l)}
            >
              {l === LANGUE_AUTO ? t('reglages.langueAuto') : NOMS_LANGUES[l]}
            </button>
          ))}
        </div>
        <p className="discret">{t('reglages.aideLangue')}</p>
        <h3 className="sous-titre">{t('reglages.images')}</h3>
        <label className="case">
          <input type="checkbox" checked={reduire} onChange={(e) => changerReduction(e.target.checked)} />
          {t('reglages.reduirePhotos')}
        </label>
        <p className="discret">{t('reglages.aideReduirePhotos')}</p>
        <h3 className="sous-titre">{t('reglages.noteDuJour')}</h3>
        <label className="champ">
          {t('reglages.dossierJournal')}
          <input
            value={dossierJournal}
            placeholder={DOSSIER_JOURNAL_DEFAUT}
            list="reglages-dossiers"
            onChange={(e) => setDossierJournal(e.target.value)}
            autoComplete="off"
            spellCheck={false}
          />
        </label>
        <label className="champ">
          {t('reglages.modeleJournal')}
          <input
            value={modeleJournal}
            placeholder={t('reglages.aucunModele')}
            list="reglages-notes"
            onChange={(e) => setModeleJournal(e.target.value)}
            autoComplete="off"
            spellCheck={false}
          />
        </label>
        <h3 className="sous-titre">{t('reglages.modeles')}</h3>
        <label className="champ">
          {t('reglages.dossierModeles')}
          <input
            value={dossierModeles}
            placeholder={DOSSIER_MODELES_DEFAUT}
            list="reglages-dossiers"
            onChange={(e) => setDossierModeles(e.target.value)}
            autoComplete="off"
            spellCheck={false}
          />
        </label>
        <p className="discret">{t('reglages.aideModeles')}</p>
        <datalist id="reglages-dossiers">
          {dossiers.map((d) => (
            <option key={d} value={d} />
          ))}
        </datalist>
        <datalist id="reglages-notes">
          {notes.map((n) => (
            <option key={n} value={n} />
          ))}
        </datalist>
        {erreur && (
          <p className="erreur" role="alert">
            {erreur}
          </p>
        )}
      </form>
      {/* Hors du formulaire : ses actions sont immédiates (pas de bouton « Enregistrer »). */}
      <Securite onDeconnecte={onDeconnecte} />
    </Dialogue>
  )
}
