import { useEffect, useRef, useState, type FormEvent, type ReactNode } from 'react'
import { Icone } from './icones'
import { deplacer, lireLiensEntrants, listerPartages, type LienEntrant, type Noeud, type Partage, type ResultatDeplacement } from './api'
import { destinationsPossibles } from './arbre'
import { estDans, estMarkdown, joindre, nomDe, parentDe, sansExtensionMd, verifierNom } from './chemins'
import { Dialogue } from './Dialogue'
import { t as tCourant, useT } from './i18n'

const message = (e: unknown) => (e instanceof Error ? e.message : String(e))

/** Libellé lisible d'un dossier (la racine n'a pas de nom). */
export const libelleDossier = (d: string) => (d === '' ? tCourant('commun.racine') : d)

// --- Saisie d'un nom (nouvelle note, nouveau dossier) ---------------------------

interface PropsNom {
  titre: string
  libelle: string
  initial?: string
  /** Suffixe ajouté au nom saisi (ex. « .md »), affiché à côté du champ. */
  suffixe?: string
  bouton: string
  /**
   * Lève une erreur (affichée) en cas d'échec. `modele` = chemin du modèle choisi, "" pour aucun ;
   * `type` = identifiant du type choisi (voir `types`), "" sans choix de type.
   */
  onValider: (nom: string, modele: string, type: string) => Promise<void>
  onFermer: () => void
  /** Modèles proposés (chemins de notes) ; liste absente ou vide = pas de choix de modèle. */
  modeles?: string[]
  /** Types proposés (note, dessin, diagramme) : le premier est choisi par défaut et utilise `suffixe` et les modèles. */
  types?: { id: string; libelle: string; suffixe: string }[]
}

export function DialogueNom({
  titre,
  libelle,
  initial = '',
  suffixe = '',
  bouton,
  onValider,
  onFermer,
  modeles = [],
  types = [],
}: PropsNom) {
  const [nom, setNom] = useState(initial)
  const [modele, setModele] = useState('')
  const [type, setType] = useState(types[0]?.id ?? '')
  const typeChoisi = types.find((t) => t.id === type)
  // Les modèles ne valent que pour le premier type (la note).
  const avecModeles = modeles.length > 0 && (types.length === 0 || type === types[0]?.id)
  const fin = typeChoisi?.suffixe ?? suffixe
  const [erreur, setErreur] = useState('')
  const [occupe, setOccupe] = useState(false)
  const t = useT()

  const valider = (e?: FormEvent) => {
    e?.preventDefault()
    const complet = nom + fin
    const pb = verifierNom(complet)
    if (pb) {
      setErreur(pb)
      return
    }
    setErreur('')
    setOccupe(true)
    onValider(complet, avecModeles ? modele : '', type).catch((err: unknown) => {
      setErreur(message(err))
      setOccupe(false)
    })
  }

  return (
    <Dialogue
      titre={titre}
      onFermer={onFermer}
      occupe={occupe}
      actions={
        <>
          <button type="button" className="secondaire" onClick={onFermer} disabled={occupe}>
            {t('commun.annuler')}
          </button>
          <button type="submit" form="formulaire-nom" className="principal" disabled={occupe}>
            {occupe ? t('commun.patientez') : bouton}
          </button>
        </>
      }
    >
      <form id="formulaire-nom" onSubmit={valider}>
        {types.length > 1 && (
          <fieldset className="choix-type">
            <legend>{t('dialogues.type')}</legend>
            {types.map((ty) => (
              <label key={ty.id} className="option-type">
                <input type="radio" name="type" value={ty.id} checked={type === ty.id} onChange={() => setType(ty.id)} />
                {ty.libelle}
              </label>
            ))}
          </fieldset>
        )}
        <label className="champ">
          {libelle}
          <span className="avec-suffixe">
            <input
              value={nom}
              onChange={(e) => setNom(e.target.value)}
              data-focus-initial
              autoCapitalize="sentences"
              autoComplete="off"
              spellCheck={false}
            />
            {fin && <span className="suffixe">{fin}</span>}
          </span>
        </label>
        {avecModeles && (
          <label className="champ">
            {t('dialogues.modele')}
            <select value={modele} onChange={(e) => setModele(e.target.value)}>
              <option value="">{t('commun.aucun')}</option>
              {modeles.map((m) => (
                <option key={m} value={m}>
                  {sansExtensionMd(nomDe(m))}
                </option>
              ))}
            </select>
          </label>
        )}
        {erreur && (
          <p className="erreur" role="alert">
            {erreur}
          </p>
        )}
      </form>
    </Dialogue>
  )
}

// --- Renommer / déplacer, avec simulation de la mise à jour des liens -------------

interface PropsDeplacement {
  mode: 'renommer' | 'deplacer'
  noeud: Noeud
  racine: Noeud
  /** Prépare l'opération (enregistre la note ouverte). Lève une erreur pour l'empêcher. */
  avant: () => Promise<void>
  onFait: (de: string, vers: string, resultat: ResultatDeplacement) => void
  onFermer: () => void
  /** Dossier de destination déjà choisi (glisser-déposer) : l'opération démarre aussitôt. */
  destImmediate?: string
}

export function DialogueDeplacement({ mode, noeud, racine, avant, onFait, onFermer, destImmediate }: PropsDeplacement) {
  const note = noeud.type === 'fichier' && estMarkdown(noeud.chemin)
  const parent = parentDe(noeud.chemin)
  const destinations = mode === 'deplacer' ? destinationsPossibles(racine, noeud.chemin, parent) : []
  const [nom, setNom] = useState(note ? sansExtensionMd(noeud.nom) : noeud.nom)
  const [dest, setDest] = useState(
    destImmediate !== undefined && destinations.includes(destImmediate) ? destImmediate : (destinations[0] ?? ''),
  )
  const [etape, setEtape] = useState<'saisie' | 'liens'>('saisie')
  const [simu, setSimu] = useState<ResultatDeplacement>({ fichiersModifies: [], echecs: [], nonAnalysees: [] })
  const [majLiens, setMajLiens] = useState(true)
  const [erreur, setErreur] = useState('')
  const [occupe, setOccupe] = useState(false)
  const t = useT()

  const nomFinal = note ? nom + '.md' : nom
  const vers = mode === 'renommer' ? joindre(parent, nomFinal) : joindre(dest, noeud.nom)

  const executer = async (avecLiens: boolean) => {
    const resultat = await deplacer({ de: noeud.chemin, vers, majLiens: avecLiens, simulation: false })
    onFait(noeud.chemin, vers, resultat)
  }

  const continuer = async () => {
    if (mode === 'renommer') {
      const pb = verifierNom(nomFinal)
      if (pb) throw new Error(pb)
      if (vers === noeud.chemin) {
        onFermer()
        return
      }
    } else if (destinations.length === 0) {
      throw new Error(t('dialogues.aucunAutreDossier'))
    }
    await avant()
    const prevu = await deplacer({ de: noeud.chemin, vers, majLiens: true, simulation: true })
    if (prevu.fichiersModifies.length === 0 && prevu.echecs.length === 0 && prevu.nonAnalysees.length === 0) {
      await executer(false)
    } else {
      setSimu(prevu)
      setEtape('liens')
      setOccupe(false)
    }
  }

  const lancer = (f: () => Promise<void>) => (e?: FormEvent) => {
    e?.preventDefault()
    setErreur('')
    setOccupe(true)
    f().catch((err: unknown) => {
      setErreur(message(err))
      setOccupe(false)
    })
  }

  // Glisser-déposer : pas de saisie, on enchaîne directement (simulation, puis
  // déplacement, ou question sur les liens s'il y en a).
  const demarre = useRef(false)
  useEffect(() => {
    if (destImmediate === undefined || demarre.current) return
    demarre.current = true
    lancer(continuer)()
  }, [])

  const nomAffiche = note ? sansExtensionMd(noeud.nom) : noeud.nom
  const titre =
    mode === 'renommer' ? t('dialogues.renommerNom', { nom: nomAffiche }) : t('dialogues.deplacerNom', { nom: nomAffiche })

  if (etape === 'liens') {
    const concernes = simu.fichiersModifies
    const total = concernes.reduce((s, f) => s + f.liens, 0)
    return (
      <Dialogue
        titre={titre}
        onFermer={onFermer}
        occupe={occupe}
        actions={
          <>
            <button type="button" className="secondaire" onClick={onFermer} disabled={occupe}>
              {t('commun.annuler')}
            </button>
            <button type="button" className="principal" onClick={lancer(() => executer(majLiens))} disabled={occupe}>
              {occupe ? t('commun.patientez') : t('dialogues.confirmer')}
            </button>
          </>
        }
      >
        {concernes.length > 0 && (
          <>
            <p>
              {t('dialogues.liensVers', {
                n: total,
                notes: t('dialogues.nNotes', { n: concernes.length }),
              })}
            </p>
            <ul className="liste-concernes">
              {concernes.map((f) => (
                <li key={f.chemin}>
                  {f.chemin} <span className="discret">({f.liens})</span>
                </li>
              ))}
            </ul>
            <label className="case">
              <input type="checkbox" checked={majLiens} onChange={(e) => setMajLiens(e.target.checked)} />
              {t('dialogues.majLiens')}
            </label>
            {!majLiens && <p className="avertissement">{t('dialogues.sansMaj')}</p>}
          </>
        )}
        <NotesNonMisesAJour echecs={simu.echecs} nonAnalysees={simu.nonAnalysees} />
        {erreur && (
          <p className="erreur" role="alert">
            {erreur}
          </p>
        )}
      </Dialogue>
    )
  }

  return (
    <Dialogue
      titre={titre}
      onFermer={onFermer}
      occupe={occupe}
      actions={
        <>
          <button type="button" className="secondaire" onClick={onFermer} disabled={occupe}>
            {t('commun.annuler')}
          </button>
          <button type="submit" form="formulaire-deplacement" className="principal" disabled={occupe}>
            {occupe ? t('commun.patientez') : mode === 'renommer' ? t('dialogues.renommer') : t('dialogues.deplacer')}
          </button>
        </>
      }
    >
      <form id="formulaire-deplacement" onSubmit={lancer(continuer)}>
        {mode === 'renommer' ? (
          <label className="champ">
            {t('dialogues.nouveauNom')}
            <span className="avec-suffixe">
              <input
                value={nom}
                onChange={(e) => setNom(e.target.value)}
                autoComplete="off"
                spellCheck={false}
              />
              {note && <span className="suffixe">.md</span>}
            </span>
          </label>
        ) : destinations.length === 0 ? (
          <p>{t('dialogues.aucunAutreDossier')}</p>
        ) : (
          <label className="champ">
            {t('dialogues.destination')}
            <select value={dest} onChange={(e) => setDest(e.target.value)}>
              {destinations.map((d) => (
                <option key={d} value={d}>
                  {libelleDossier(d)}
                </option>
              ))}
            </select>
          </label>
        )}
        {erreur && (
          <p className="erreur" role="alert">
            {erreur}
          </p>
        )}
      </form>
    </Dialogue>
  )
}

// --- Confirmation simple ------------------------------------------------------------

interface PropsConfirmer {
  titre: string
  children: ReactNode
  bouton: string
  danger?: boolean
  onConfirmer: () => Promise<void> | void
  onFermer: () => void
  annuler?: string
}

export function DialogueConfirmer({ titre, children, bouton, danger, onConfirmer, onFermer, annuler }: PropsConfirmer) {
  const [erreur, setErreur] = useState('')
  const [occupe, setOccupe] = useState(false)
  const t = useT()
  const confirmer = () => {
    setErreur('')
    setOccupe(true)
    Promise.resolve()
      .then(onConfirmer)
      .catch((err: unknown) => {
        setErreur(message(err))
        setOccupe(false)
      })
  }
  return (
    <Dialogue
      titre={titre}
      onFermer={onFermer}
      occupe={occupe}
      actions={
        <>
          <button type="button" className="secondaire" onClick={onFermer} disabled={occupe}>
            {annuler ?? t('commun.annuler')}
          </button>
          <button type="button" className={danger ? 'principal danger' : 'principal'} onClick={confirmer} disabled={occupe}>
            {occupe ? t('commun.patientez') : bouton}
          </button>
        </>
      }
    >
      {children}
      {erreur && (
        <p className="erreur" role="alert">
          {erreur}
        </p>
      )}
    </Dialogue>
  )
}

// --- Liens cassés par une mise à la corbeille -----------------------------------------

/** Total des liens (et nombre de notes) d'autres notes qui pointent vers l'élément. */
export function resumeLiensEntrants(liste: readonly LienEntrant[]): { liens: number; notes: number } {
  return { liens: liste.reduce((n, l) => n + l.liens, 0), notes: liste.length }
}

/**
 * Avertissement de la confirmation de mise à la corbeille : nombre de liens
 * d'AUTRES notes (hors de l'élément supprimé) qui seront cassés. Rien s'il n'y
 * en a aucun.
 */
export function AvertissementLiensCasses({
  chemin,
  lire = lireLiensEntrants,
}: {
  chemin: string
  lire?: (chemin: string) => Promise<LienEntrant[]>
}) {
  const [etat, setEtat] = useState<{ liens: number; notes: number } | 'chargement' | 'erreur'>('chargement')
  const t = useT()
  useEffect(() => {
    let actif = true
    lire(chemin)
      .then((l) => actif && setEtat(resumeLiensEntrants(l)))
      .catch(() => actif && setEtat('erreur'))
    return () => {
      actif = false
    }
  }, [chemin, lire])
  if (etat === 'chargement') return <p className="discret">{t('espace.liensCassesRecherche')}</p>
  if (etat === 'erreur') return <p className="avertissement">{t('espace.liensCassesInconnus')}</p>
  if (etat.liens === 0) return null
  return (
    <p className="avertissement" role="alert">
      {t('espace.liensCasses', { n: etat.liens, notes: t('dialogues.nNotes', { n: etat.notes }) })}
    </p>
  )
}

/**
 * Partages que la mise à la corbeille de `chemin` (note ou dossier) va
 * suspendre : ceux des notes concernées qui ne le sont pas déjà (ni
 * invalides). Renvoie le nombre de liens et de notes partagées.
 */
export function partagesASuspendre(partages: readonly Partage[], chemin: string): { liens: number; notes: number } {
  const concernes = partages.filter((p) => estDans(p.chemin, chemin) && p.statut !== 'suspendu' && p.statut !== 'invalide')
  return { liens: concernes.length, notes: new Set(concernes.map((p) => p.chemin)).size }
}

/**
 * Avertissement de la boîte de mise à la corbeille : les liens de partage de
 * la note (ou des notes du dossier) seront suspendus jusqu'à sa restauration.
 * Rien n'est affiché si rien n'est partagé, ou si la liste est illisible
 * (partage désactivé sur le serveur).
 */
export function AvertissementPartages({
  chemin,
  dossier,
  lire = listerPartages,
}: {
  chemin: string
  dossier: boolean
  lire?: () => Promise<Partage[]>
}) {
  const [etat, setEtat] = useState<{ liens: number; notes: number } | null>(null)
  const t = useT()
  useEffect(() => {
    let actif = true
    lire()
      .then((l) => actif && setEtat(partagesASuspendre(l, chemin)))
      .catch(() => actif && setEtat(null))
    return () => {
      actif = false
    }
  }, [chemin, lire])
  if (etat === null || etat.liens === 0) return null
  return (
    <p className="avertissement" role="alert">
      {dossier
        ? t('espace.partagesSuspendusDossier', { n: etat.notes })
        : t('espace.partagesSuspendusNote', { n: etat.liens })}
    </p>
  )
}

// --- Menu d'actions d'un élément (feuille d'actions, utilisable au doigt) ------------

export type ActionMenu = 'renommer' | 'deplacer' | 'corbeille' | 'favori' | 'alphabetique' | 'partager' | 'nouvelOnglet' | 'aCote'

interface PropsMenu {
  noeud: Noeud
  onChoix: (action: ActionMenu) => void
  onFermer: () => void
  /** L'élément est-il dans les favoris ? */
  favori: boolean
  /** Dossier avec un ordre manuel (propose de revenir à l'ordre alphabétique). */
  ordreManuel: boolean
  /** Partage activé sur le serveur (action « Partager… » pour les notes). */
  partage?: boolean
  /** Onglets multiples : « Ouvrir dans un nouvel onglet » (fichiers). */
  nouvelOnglet?: boolean
  /** Vue partagée possible (grand écran) : « Ouvrir à côté » (fichiers). */
  aCote?: boolean
}

export function MenuActions({ noeud, onChoix, onFermer, favori, ordreManuel, partage = false, nouvelOnglet = false, aCote = false }: PropsMenu) {
  const nom = noeud.type === 'fichier' ? sansExtensionMd(nomDe(noeud.chemin)) : noeud.nom
  const t = useT()
  return (
    <Dialogue
      titre={nom}
      onFermer={onFermer}
      actions={
        <button type="button" className="secondaire" onClick={onFermer}>
          {t('commun.annuler')}
        </button>
      }
    >
      <div className="menu-actions">
        {nouvelOnglet && noeud.type === 'fichier' && (
          <button type="button" className="secondaire avec-icone" onClick={() => onChoix('nouvelOnglet')}>
            <Icone nom="nouvel-onglet" />
            {t('dialogues.ouvrirNouvelOnglet')}
          </button>
        )}
        {aCote && noeud.type === 'fichier' && (
          <button type="button" className="secondaire avec-icone" onClick={() => onChoix('aCote')}>
            <Icone nom="scinder" />
            {t('dialogues.ouvrirACote')}
          </button>
        )}
        <button type="button" className="secondaire avec-icone" onClick={() => onChoix('favori')}>
          <Icone nom={favori ? 'etoile-barree' : 'etoile'} />
          {favori ? t('dialogues.retirerFavoris') : t('dialogues.ajouterFavoris')}
        </button>
        {ordreManuel && (
          <button type="button" className="secondaire avec-icone" onClick={() => onChoix('alphabetique')}>
            <Icone nom="ordre" />
            {t('dialogues.ordreAlphabetique')}
          </button>
        )}
        {partage && noeud.type === 'fichier' && estMarkdown(noeud.chemin) && (
          <button type="button" className="secondaire avec-icone" onClick={() => onChoix('partager')}>
            <Icone nom="partager" />
            {t('dialogues.partager')}
          </button>
        )}
        <button type="button" className="secondaire avec-icone" onClick={() => onChoix('renommer')}>
          <Icone nom="renommer" />
          {t('dialogues.renommer')}
        </button>
        <button type="button" className="secondaire avec-icone" onClick={() => onChoix('deplacer')}>
          <Icone nom="deplacer" />
          {t('dialogues.deplacer')}
        </button>
        <button type="button" className="secondaire danger-texte avec-icone" onClick={() => onChoix('corbeille')}>
          <Icone nom="corbeille" />
          {t('dialogues.mettreCorbeille')}
        </button>
      </div>
    </Dialogue>
  )
}

/** Liste des notes dont les liens ne seront pas (ou n'ont pas été) mis à jour. */
export function NotesNonMisesAJour({ echecs, nonAnalysees }: { echecs: string[]; nonAnalysees: string[] }) {
  const t = useT()
  return (
    <>
      {echecs.length > 0 && (
        <>
          <p className="avertissement">{t('dialogues.liensIntacts')}</p>
          <ul className="liste-concernes">
            {echecs.map((c) => (
              <li key={c}>{c}</li>
            ))}
          </ul>
        </>
      )}
      {nonAnalysees.length > 0 && (
        <>
          <p className="avertissement">{t('dialogues.nonAnalysees')}</p>
          <ul className="liste-concernes">
            {nonAnalysees.map((c) => (
              <li key={c}>{c}</li>
            ))}
          </ul>
        </>
      )}
    </>
  )
}
