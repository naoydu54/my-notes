import { useEffect, useRef, useState } from 'react'
import { Icone } from './icones'
import {
  messageErreur,
  creerConnecteur,
  lireSession,
  listerConnecteurs,
  supprimerConnecteur,
  type Connecteur,
  type DroitsConnecteur,
} from './api'
import {
  commandeClaudeCode,
  configurationJSON,
  descriptionConnecteur,
  LIBELLES_DROITS,
  LONGUEUR_MAX_NOM,
  nettoyerDossierConnecteur,
  urlAvecCle,
  verifierDossierConnecteur,
  verifierNomConnecteur,
} from './connecteurIA'
import { Dialogue } from './Dialogue'
import { useT } from './i18n'

const message = messageErreur

/** Copie dans le presse-papiers ; à défaut, sélectionne le champ pour une copie à la main. */
async function copier(texte: string, champ: HTMLInputElement | HTMLTextAreaElement | null): Promise<boolean> {
  try {
    await navigator.clipboard.writeText(texte)
    return true
  } catch {
    champ?.focus()
    champ?.select()
    return false
  }
}

/** Champ en lecture seule avec bouton « Copier ». */
export function ChampCopiable({ libelle, valeur, multiligne = false }: { libelle: string; valeur: string; multiligne?: boolean }) {
  const champ = useRef<HTMLInputElement & HTMLTextAreaElement>(null)
  const [copie, setCopie] = useState(false)
  const t = useT()
  return (
    <div className="champ-copiable">
      <label className="champ">
        {libelle}
        {multiligne ? (
          <textarea
            ref={champ}
            className="bloc-config"
            value={valeur}
            readOnly
            rows={valeur.split('\n').length}
            spellCheck={false}
            onFocus={(e) => e.target.select()}
          />
        ) : (
          <input ref={champ} value={valeur} readOnly spellCheck={false} onFocus={(e) => e.target.select()} />
        )}
      </label>
      <button type="button" className="secondaire" onClick={() => void copier(valeur, champ.current).then(setCopie)}>
        {copie ? (
          <>
            <Icone nom="coche" /> {t('commun.copie')}
          </>
        ) : (
          t('commun.copier')
        )}
      </button>
    </div>
  )
}

/** Clé tout juste créée : affichée une seule fois, avec des exemples de configuration. */
function NouvelleCle({ url, cle }: { url: string; cle: string }) {
  const t = useT()
  return (
    <div className="nouvelle-cle">
      <p className="avertissement">{t('connecteur.cleUneFois')}</p>
      <ChampCopiable libelle={t('connecteur.adresseMcp')} valeur={url} />
      <ChampCopiable libelle={t('connecteur.cleEntete')} valeur={cle} />
      <ChampCopiable libelle={t('connecteur.configJson')} valeur={configurationJSON(url, cle)} multiligne />
      <ChampCopiable libelle={t('connecteur.commandeClaudeCode')} valeur={commandeClaudeCode(url, cle)} multiligne />
      <p className="discret">{t('connecteur.historiqueTerminal')}</p>
      <ChampCopiable libelle={t('connecteur.adresseAvecCle')} valeur={urlAvecCle(url, cle)} />
      <p className="avertissement">{t('connecteur.cleDansAdresse')}</p>
      <p className="discret">{t('connecteur.garderConfirmation')}</p>
    </div>
  )
}

/** Gestion des clés du connecteur IA (menu du compte). */
export function ConnecteurIA({ onFermer }: { onFermer: () => void }) {
  const [connecteurs, setConnecteurs] = useState<Connecteur[] | null>(null)
  const [nom, setNom] = useState('')
  const [droits, setDroits] = useState<DroitsConnecteur>('lecture')
  const [dossier, setDossier] = useState('')
  const [motDePasse, setMotDePasse] = useState('')
  const [code, setCode] = useState('')
  /** Double authentification active : le code est aussi redemandé. */
  const [totp, setTotp] = useState(false)
  const [creee, setCreee] = useState<{ id: string; url: string; cle: string } | null>(null)
  const [erreur, setErreur] = useState('')
  const [enCours, setEnCours] = useState<string | null>(null)
  const [aConfirmer, setAConfirmer] = useState<string | null>(null)
  const t = useT()

  const charger = () =>
    listerConnecteurs()
      .then(setConnecteurs)
      .catch((e: unknown) => setErreur(message(e)))

  useEffect(() => {
    void charger()
    lireSession()
      .then((s) => setTotp(s.totp))
      .catch(() => undefined)
    // Retour sur la fenêtre : liste et « dernière utilisation » relues.
    const surFocus = () => void charger()
    window.addEventListener('focus', surFocus)
    return () => window.removeEventListener('focus', surFocus)
  }, [])

  const creer = async () => {
    const pb =
      verifierNomConnecteur(nom) ||
      (droits === 'ecriture' ? verifierDossierConnecteur(dossier) : '') ||
      (motDePasse === '' ? t('connecteur.saisirMotDePasse') : '') ||
      (totp && code.trim() === '' ? t('connecteur.saisirCode') : '')
    if (pb) {
      setErreur(pb)
      return
    }
    setEnCours('creation')
    setErreur('')
    try {
      const d = droits === 'ecriture' ? nettoyerDossierConnecteur(dossier) : ''
      const r = await creerConnecteur({
        nom: nom.trim(),
        droits,
        ...(d !== '' ? { dossier: d } : {}),
        motDePasse,
        ...(totp ? { code: code.trim() } : {}),
      })
      setCreee({ id: r.id, url: r.url, cle: r.cle })
      setNom('')
      // Retour au choix le plus sûr pour la clé suivante.
      setDroits('lecture')
      setDossier('')
      setMotDePasse('')
      setCode('')
      await charger()
    } catch (e) {
      setErreur(message(e))
    } finally {
      setEnCours(null)
    }
  }

  const revoquer = async (c: Connecteur) => {
    setEnCours(c.id)
    setErreur('')
    try {
      await supprimerConnecteur(c.id)
      setAConfirmer(null)
      // La configuration de la clé révoquée n'est plus affichée.
      setCreee((x) => (x?.id === c.id ? null : x))
    } catch (e) {
      setErreur(message(e))
    } finally {
      await charger()
      setEnCours(null)
    }
  }

  return (
    <Dialogue
      titre={t('menu.connecteurIA')}
      classe="large"
      onFermer={onFermer}
      occupe={enCours !== null}
      actions={
        <button type="button" className="principal" onClick={onFermer} disabled={enCours !== null}>
          {t('commun.fermer')}
        </button>
      }
    >
      <p className="discret">{t('connecteur.intro')}</p>
      <p className="avertissement">{t('connecteur.avertissement')}</p>

      {creee ? (
        <>
          <h3 className="sous-titre">{t('connecteur.nouvelleCle')}</h3>
          <NouvelleCle url={creee.url} cle={creee.cle} />
          <div className="actions-bandeau">
            <button
              type="button"
              className="secondaire"
              onClick={() => {
                setCreee(null)
                void charger()
              }}
            >
              {t('connecteur.cleCopiee')}
            </button>
          </div>
        </>
      ) : (
        <form
          className="creation-connecteur"
          onSubmit={(e) => {
            e.preventDefault()
            void creer()
          }}
        >
          <h3 className="sous-titre">{t('connecteur.creerUneCle')}</h3>
          <label className="champ">
            {t('connecteur.nom')}
            <input
              value={nom}
              maxLength={LONGUEUR_MAX_NOM}
              placeholder={t('connecteur.nomExemple')}
              onChange={(e) => setNom(e.target.value)}
              autoComplete="off"
            />
          </label>
          <fieldset className="choix-droits">
            <legend>{t('connecteur.droits')}</legend>
            {(['lecture', 'ecriture'] as const).map((d) => (
              <label key={d} className="option-radio">
                <input type="radio" name="droits-connecteur" checked={droits === d} onChange={() => setDroits(d)} />
                {t(LIBELLES_DROITS[d])}
              </label>
            ))}
          </fieldset>
          {droits === 'ecriture' && (
            <label className="champ">
              {t('connecteur.limiterDossier')}
              <input
                value={dossier}
                placeholder={t('connecteur.dossierExemple')}
                onChange={(e) => setDossier(e.target.value)}
                autoComplete="off"
                spellCheck={false}
              />
              <span className="discret">{t('connecteur.lecturePartout')}</span>
            </label>
          )}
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
              <input
                value={code}
                inputMode="numeric"
                autoComplete="one-time-code"
                onChange={(e) => setCode(e.target.value)}
              />
            </label>
          )}
          <div className="actions-bandeau">
            <button type="submit" className="principal" disabled={enCours !== null}>
              {enCours === 'creation' ? t('commun.patientez') : t('connecteur.creerLaCle')}
            </button>
          </div>
        </form>
      )}

      {erreur && (
        <p className="erreur" role="alert">
          {erreur}
        </p>
      )}

      <h3 className="sous-titre">{t('connecteur.clesExistantes')}</h3>
      {connecteurs === null ? (
        !erreur && <p className="discret">{t('commun.chargement')}</p>
      ) : connecteurs.length === 0 ? (
        <p className="discret">{t('connecteur.aucuneCle')}</p>
      ) : (
        <ul className="liste-corbeille">
          {connecteurs.map((c) => (
            <li key={c.id}>
              <span className="infos">
                <strong>{c.nom}</strong>
                <span className="discret">{descriptionConnecteur(c)}</span>
                {c.statut === 'invalide' && <span className="erreur">{t('connecteur.invalide')}</span>}
                {c.statut === 'inconnu' && <span className="discret">{t('connecteur.nonVerifiable')}</span>}
              </span>
              {aConfirmer === c.id ? (
                <span className="confirmation-revocation">
                  <button type="button" className="secondaire" disabled={enCours !== null} onClick={() => setAConfirmer(null)}>
                    {t('commun.annuler')}
                  </button>
                  <button type="button" className="danger" disabled={enCours !== null} onClick={() => void revoquer(c)}>
                    {enCours === c.id ? t('commun.patientez') : t('dialogues.confirmer')}
                  </button>
                </span>
              ) : (
                <button
                  type="button"
                  className="secondaire danger-texte"
                  disabled={enCours !== null}
                  onClick={() => setAConfirmer(c.id)}
                >
                  {c.statut === 'invalide' ? t('partage.supprimer') : t('connecteur.revoquer')}
                </button>
              )}
            </li>
          ))}
        </ul>
      )}
      <p className="discret">{t('connecteur.aideRevocation')}</p>
    </Dialogue>
  )
}
