import { lazy, Suspense, useEffect, useMemo, useRef, useState, type ReactNode, type RefObject } from 'react'
import { cocherCase, ecrireFichier, ErreurApi, ErreurConflit, lireFichier, surReconnexion, televerser, urlBrut, type Fichier, type Infos } from './api'
import { estImage, estMarkdown, joindre, nomDe, parentDe, remplacerPrefixe, sansExtensionMd } from './chemins'
import { dessinVide, nomNouveauDessin } from './dessin/scene'
import { diagrammeVide, estDiagramme, idAleatoire, nomNouveauDiagramme } from './diagramme/protocole'
import { DialogueConfirmer } from './dialogues'
import { CLE_MODES, CLE_SOURCE } from './donneesLocales'
import { Editeur, type ActionsEditeurCompletes, type ControleEditeur, type LienActive, type PositionEditeur } from './editeur/Editeur'
import { BandeauxEnregistrement, Indicateur } from './Enregistrement'
import { Enregistreur, type InfoEtat } from './enregistreur'
import { detecterFormat, versAffichage, versAffichageLectureSeule } from './finsDeLigne'
import { VueLecture } from './lecture/VueLecture'
import { ligneDePosition, lignesReperes, ligneVisibleLecture, memeEndroit, positionDeLigne } from './lecture/positionLecture'
import { Historique } from './Historique'
import { ZoneImpression } from './Impression'
import { aUnSchema, decouperLien, estLienExterne, horodatage, texteLien } from './liens'
import { nomFichierColle, trierFichiersColles } from './editeur/collage'
import { estRetouchable, nomPhoto, preparerEnvoi, reductionActivee } from './editeur/photos'
import { Sommaire } from './Sommaire'
import { BoutonIcone } from './icones'
import { TexteRiche } from './editeur/TexteRiche'
import { blocAuCurseur } from './editeur/blocCourant'
import { nettoyerHtmlColle } from './editeur/htmlVersMarkdown'
import { rendreMarkdown } from './lecture/rendu'
import { assainirHtml } from './lecture/assainir'
import { extraireTitres, type Titre } from './sommaire'
import { t as tCourant, useT } from './i18n'
import { peutPrendreFocus } from './focus'
import { DELAI_APRES_SAISIE_MS, deciderVerification, INTERVALLE_VERIFICATION_MS, recalerPosition } from './verificationNote'

// Excalidraw (plusieurs Mo) n'est chargé qu'à l'ouverture d'un dessin.
const VueDessin = lazy(() => import('./dessin/VueDessin'))
const VueDiagramme = lazy(() => import('./diagramme/VueDiagramme'))

type Etat =
  | { type: 'chargement' }
  | { type: 'erreur'; message: string }
  | { type: 'non-utf8' }
  | { type: 'lecture-seule'; texte: string; version: string }
  | { type: 'note'; enr: Enregistreur; texte: string; /** Change à chaque (re)chargement : nouvel éditeur. */ numero: number }

export interface PropsVueFichier {
  chemin: string
  /** Change pour forcer le rechargement depuis le disque. */
  generation: number
  /** Enregistreur du fichier ouvert, utilisé par l'espace pour enregistrer avant de quitter. */
  enregistreurRef: RefObject<Enregistreur | null>
  onArbreModifie: () => void
  onAvis: (message: string) => void
  /** Ouvre un fichier existant (`nouvelOnglet` : dans un nouvel onglet de l'application). */
  onOuvrir: (chemin: string, nouvelOnglet?: boolean) => void
  /** Ouvre la cible d'un lien (propose de créer la note si elle n'existe pas). */
  onOuvrirCible: (cible: string, depuis: string, nouvelOnglet?: boolean) => void
  /** Onglets multiples actifs : Ctrl/Cmd + clic ou clic molette sur un lien ouvre un onglet. */
  onglets?: boolean
  /** Menu « … » de l'en-tête : actions sur le fichier (renommer, déplacer, corbeille…). */
  onMenu?: () => void
  /** Liste des fichiers connus (complétion des liens). */
  fichiers: () => readonly string[]
  infos: Infos | null
  /** Clic sur une étiquette en vue lecture. */
  onEtiquette?: (nom: string) => void
  /** Fermeture d'un éditeur plein écran (diagramme) : retour au fichier précédent. */
  onFermer?: () => void
  /** Note qu'on vient de créer : l'éditeur prend le focus à l'ouverture, pour écrire tout de suite. */
  focusEditeur?: boolean
  /** Première modification par l'utilisateur (l'onglet d'aperçu devient permanent). */
  onModifiee?: () => void
}

export const estDessin = (chemin: string) => chemin.toLowerCase().endsWith('.excalidraw')

// --- Même note ouverte dans deux onglets ou panneaux -------------------------------
// Après chaque enregistrement, les autres vues de la même note sont prévenues : elles
// se rechargent si elles n'ont rien en attente, sinon la détection de conflit habituelle
// s'affiche (jamais d'écrasement silencieux).
const EVENEMENT_ECRIT = 'notes:fichier-ecrit'
let compteurVues = 0

function signalerEcriture(chemin: string, source: number) {
  window.dispatchEvent(new CustomEvent(EVENEMENT_ECRIT, { detail: { chemin, source } }))
}

/** Bouton « … » de l'en-tête (actions sur le fichier), commun aux notes, dessins et diagrammes. */
export function BoutonMenuFichier({ onMenu }: { onMenu?: () => void }) {
  const t = useT()
  if (!onMenu) return null
  return <BoutonIcone icone="plus-horizontal" libelle={t('fichier.actions')} className="bouton-entete" onClick={onMenu} />
}

export function VueFichier(p: PropsVueFichier) {
  const { chemin } = p
  const nom = nomDe(chemin)
  const titre = estMarkdown(chemin) ? sansExtensionMd(nom) : nom
  const t = useT()

  if (estDiagramme(chemin)) {
    return (
      <Suspense
        fallback={
          <article className="vue vue-diagramme">
            <p className="discret marge">{t('fichier.chargementDiagramme')}</p>
          </article>
        }
      >
        <VueDiagramme {...p} titre={titre} />
      </Suspense>
    )
  }
  if (estDessin(chemin)) {
    return (
      <Suspense
        fallback={
          <article className="vue">
            <p className="discret marge">{t('fichier.chargementDessin')}</p>
          </article>
        }
      >
        <VueDessin {...p} titre={titre} />
      </Suspense>
    )
  }
  if (!estMarkdown(chemin)) {
    return (
      <article className="vue">
        <header className="entete-note">
          <h1>{titre}</h1>
          <BoutonMenuFichier onMenu={p.onMenu} />
        </header>
        <div className="vue-autre">
          {estImage(chemin) ? (
            <img className="apercu" src={urlBrut(chemin)} alt={nom} />
          ) : (
            <p>{t('fichier.typeNonAffiche')}</p>
          )}
          <p>
            <a className="bouton-lien" href={urlBrut(chemin)} target="_blank" rel="noopener noreferrer">
              {t('fichier.ouvrir')}
            </a>
          </p>
        </div>
      </article>
    )
  }
  return <VueNote {...p} titre={titre} />
}

// --- Mode Édition / Lecture mémorisé par note ---------------------------------------------

function lireModes(cle: string = CLE_MODES): string[] {
  try {
    const v: unknown = JSON.parse(localStorage.getItem(cle) ?? '[]')
    return Array.isArray(v) ? v.filter((x): x is string => typeof x === 'string') : []
  } catch {
    return []
  }
}

export function modeLectureMemorise(chemin: string): boolean {
  return lireModes().includes(chemin)
}

/**
 * Renommage ou déplacement (fichier ou dossier `de` → `vers`) : le mode Lecture
 * mémorisé et la position de lecture suivent la note, comme les récents.
 */
export function deplacerMemoiresNotes(de: string, vers: string) {
  for (const cle of [CLE_MODES, CLE_SOURCE]) {
    try {
      const modes = lireModes(cle)
      const suivis = modes.map((c) => remplacerPrefixe(c, de, vers) ?? c)
      if (suivis.some((c, i) => c !== modes[i])) localStorage.setItem(cle, JSON.stringify([...new Set(suivis)]))
    } catch {
      // Stockage indisponible : sans gravité.
    }
  }
  for (const [c, p] of [...positionsNotes]) {
    const n = remplacerPrefixe(c, de, vers)
    if (n !== null) {
      positionsNotes.delete(c)
      positionsNotes.set(n, p)
    }
  }
}

// --- Position (curseur, défilement) par note, le temps de la session de la page ------------
// Retour d'un dessin ou d'un diagramme, rechargement silencieux : on retrouve l'endroit
// où l'on était. Gardée en mémoire seulement (jamais dans le stockage du navigateur).

interface PositionNote {
  editeur?: PositionEditeur
  lecture?: number
}
const positionsNotes = new Map<string, PositionNote>()

function noterPosition(chemin: string, p: PositionNote) {
  const avant = positionsNotes.get(chemin)
  positionsNotes.delete(chemin)
  positionsNotes.set(chemin, { ...avant, ...p })
  // Les 200 dernières notes suffisent.
  if (positionsNotes.size > 200) positionsNotes.delete(positionsNotes.keys().next().value!)
}

/** Position mémorisée d'une note (tests, retour d'un dessin). */
export const positionNote = (chemin: string): PositionNote | undefined => positionsNotes.get(chemin)

/** Mode source « Markdown » mémorisé pour la note (cet appareil, comme le mode Lecture). */
export function modeSourceMemorise(chemin: string): boolean {
  return lireModes(CLE_SOURCE).includes(chemin)
}

export function memoriserSource(chemin: string, source: boolean) {
  memoriserMode(chemin, source, CLE_SOURCE)
}

export function memoriserMode(chemin: string, lecture: boolean, cle: string = CLE_MODES) {
  try {
    const liste = lireModes(cle).filter((c) => c !== chemin)
    if (lecture) liste.push(chemin)
    // On ne garde que les 500 dernières notes passées dans ce mode.
    localStorage.setItem(cle, JSON.stringify(liste.slice(-500)))
  } catch {
    // Stockage indisponible : sans gravité.
  }
}

function VueNote(p: PropsVueFichier & { titre: string }) {
  const { chemin, generation, enregistreurRef, onArbreModifie, onAvis, titre } = p
  const [etat, setEtat] = useState<Etat>({ type: 'chargement' })
  const [info, setInfo] = useState<InfoEtat>({ etat: 'enregistre' })
  const [rechargement, setRechargement] = useState(0)
  const idVue = useRef(0)
  if (idVue.current === 0) idVue.current = ++compteurVues
  const [lecture, setLecture] = useState(() => modeLectureMemorise(chemin))
  /** Mode source « Markdown » (texte brut, sans aperçu en direct) ; mémorisé par note. */
  const [source, setSource] = useState(() => modeSourceMemorise(chemin))
  const texteRef = useRef('')
  const [texteLecture, setTexteLecture] = useState('')
  // Texte suivi pour le sommaire en édition (mis à jour peu après la frappe).
  const [texteSommaire, setTexteSommaire] = useState('')
  const minuteurSommaire = useRef<ReturnType<typeof setTimeout> | null>(null)
  const [dialogue, setDialogue] = useState<ReactNode>(null)
  // Envoi d'images en cours, ou dernier échec (affiché jusqu'à fermeture).
  const [envoi, setEnvoi] = useState<{ etat: 'encours' | 'erreur'; texte: string } | null>(null)
  // Impression en cours : texte rendu en vue lecture pour l'impression (numéro = clé de remontage).
  const [impression, setImpression] = useState<{ texte: string; numero: number } | null>(null)
  const controleEditeur = useRef<ControleEditeur | null>(null)
  // Ligne à afficher en haut de la lecture au passage depuis l'éditeur.
  const ligneVersLecture = useRef<number | undefined>(undefined)
  const contenuLecture = useRef<HTMLDivElement | null>(null)
  const caseEnCours = useRef(false)
  const rappels = useRef(p)
  rappels.current = p
  // Rechargement sans écran « Chargement… » en vue lecture (case cochée) : la position de lecture est gardée.
  const etatType = useRef(etat.type)
  etatType.current = etat.type
  const lectureRef = useRef(lecture)
  lectureRef.current = lecture
  const tr = useT()
  /**
   * Note qu'on vient de créer : focus à la première ouverture de l'éditeur seulement
   * (jamais lors d'un rechargement ou d'un retour de la vue lecture).
   */
  const focusAFaire = useRef(p.focusEditeur ?? false)
  useEffect(() => {
    // Après le montage de l'éditeur (les effets des enfants passent avant).
    if (etat.type === 'note' && !lecture) focusAFaire.current = false
  }, [etat, lecture])

  useEffect(
    () => () => {
      if (minuteurSommaire.current) clearTimeout(minuteurSommaire.current)
    },
    [],
  )

  // Enregistreur en service (remplacé lors d'un rechargement silencieux).
  const enrCourant = useRef<Enregistreur | null>(null)
  const numeroChargement = useRef(0)
  const monte = useRef(true)
  /** Dernière frappe dans l'éditeur (pas de rechargement pendant la saisie). */
  const derniereSaisie = useRef(0)

  /**
   * Installe le contenu lu sur le disque (chargement ou rechargement silencieux).
   * `enPlace` : le texte remplace celui de l'éditeur ouvert, sans le recréer (le
   * focus, la complétion et le curseur restent ; voir rechargerDepuis).
   */
  const installer = (f: Fichier, estAnnule: () => boolean, enPlace = false): boolean => {
    const format = detecterFormat(f.contenu)
    if (format.fin === 'melange') {
      setEtat({ type: 'lecture-seule', texte: versAffichageLectureSeule(f.contenu), version: f.version })
      return false
    }
    const ecrire = async (c: string, contenu: string, version: string) => {
      const v = await ecrireFichier(c, contenu, version)
      signalerEcriture(c, idVue.current)
      return v
    }
    const enr = new Enregistreur(chemin, f.contenu, f.version, format, ecrire, (i) => {
      if (!estAnnule() && enrCourant.current === enr) setInfo(i)
    })
    const ancien = enrCourant.current
    enrCourant.current = enr
    if (ancien && ancien !== enr) ancien.arreter()
    enregistreurRef.current = enr
    const texte = versAffichage(f.contenu, format)
    texteRef.current = texte
    setInfo({ etat: 'enregistre' })
    setTexteLecture(texte)
    setTexteSommaire(texte)
    const ctrl = enPlace ? controleEditeur.current : null
    if (ctrl) {
      ctrl.remplacer(texte)
      setEtat({ type: 'note', enr, texte, numero: numeroChargement.current })
    } else {
      setEtat({ type: 'note', enr, texte, numero: ++numeroChargement.current })
    }
    return true
  }

  /**
   * Rechargement silencieux (note modifiée ailleurs ou réécrite par l'application).
   * Ne remplace jamais le texte d'un éditeur qui a des frappes non enregistrées ou
   * une composition en cours : renvoie faux, il faut réessayer plus tard.
   */
  const rechargerDepuis = (f: Fichier): boolean => {
    const enr = enrCourant.current
    const ctrl = controleEditeur.current
    if (!enr || enr.nonEnregistre || enr.occupe) return false
    if (ctrl && !lectureRef.current) {
      // Vérification synchrone, juste avant de remplacer : rien n'a été tapé depuis la décision.
      if (ctrl.compositionEnCours() || ctrl.texte() !== texteRef.current) return false
      return installer(f, () => !monte.current, true)
    }
    return installer(f, () => !monte.current)
  }
  const rechargerDepuisRef = useRef(rechargerDepuis)
  rechargerDepuisRef.current = rechargerDepuis

  useEffect(() => {
    let annule = false
    const silencieux = lectureRef.current && etatType.current === 'note'
    if (!silencieux) setEtat({ type: 'chargement' })
    setInfo({ etat: 'enregistre' })
    lireFichier(chemin)
      .then((f) => {
        if (annule) return
        if (!f.modifiable) {
          setEtat({ type: 'non-utf8' })
          return
        }
        installer(f, () => annule)
      })
      .catch((e: unknown) => {
        if (annule) return
        const message =
          e instanceof ErreurApi && e.statut === 404
            ? tCourant('fichier.introuvable')
            : e instanceof Error
              ? e.message
              : String(e)
        setEtat({ type: 'erreur', message })
      })
    return () => {
      annule = true
      const enr = enrCourant.current
      if (enr) {
        // Les dernières frappes (après le dernier enregistrement) sont écrites, jamais jetées.
        void enr.fermer()
        enrCourant.current = null
        if (enregistreurRef.current === enr) enregistreurRef.current = null
      }
    }
    // installer ne dépend que de chemin et des setters.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [chemin, rechargement, enregistreurRef])

  // Note réécrite par l'application (liens mis à jour, case cochée depuis la liste des
  // tâches) : relue et installée dans l'éditeur ouvert, sans le recréer ; frappes en
  // attente = bandeau de conflit habituel, jamais de remplacement.
  const generationVue = useRef(generation)
  const verifierMaintenant = useRef<(() => void) | null>(null)
  useEffect(() => {
    if (generation === generationVue.current) return
    generationVue.current = generation
    if (etatType.current === 'note' && verifierMaintenant.current) verifierMaintenant.current()
    else setRechargement((r) => r + 1)
  }, [generation])

  useEffect(() => {
    monte.current = true
    return () => {
      monte.current = false
    }
  }, [])

  // Note modifiée ailleurs (connecteur IA, autre appareil) : vérification légère
  // au retour sur la fenêtre et toutes les 30 s quand l'onglet est visible. Aucune
  // écriture : rechargement silencieux s'il n'y a rien en attente ici, sinon
  // bandeau de conflit tout de suite.
  const enNote = etat.type === 'note'
  useEffect(() => {
    if (!enNote) return
    let enCours = false
    let derniere = 0
    let reprise: ReturnType<typeof setTimeout> | null = null
    let interne: ReturnType<typeof setTimeout> | null = null
    /** Vrai quand la vérification suit un enregistrement fait dans un autre onglet de l'application. */
    let depuisAutreVue = false
    /** Vérification demandée pendant une autre : refaite juste après (jamais perdue). */
    let aRefaire = false
    const verifier = async () => {
      const enr = enrCourant.current
      if (enCours) {
        if (depuisAutreVue) aRefaire = true
        return
      }
      if (!enr || document.visibilityState !== 'visible' || Date.now() - derniere < 2000) return
      enCours = true
      derniere = Date.now()
      try {
        const f = await lireFichier(chemin)
        if (!monte.current || enrCourant.current !== enr || !f.modifiable) return
        const decision = deciderVerification({
          versionDisque: f.version,
          versionConnue: enr.versionActuelle,
          nonEnregistre: enr.nonEnregistre,
          occupe: enr.occupe,
          saisieRecente: Date.now() - derniereSaisie.current < DELAI_APRES_SAISIE_MS,
          conflit: enr.etat.etat === 'conflit',
          composition: controleEditeur.current?.compositionEnCours() ?? false,
        })
        const plusTard = () => {
          if (reprise) clearTimeout(reprise)
          reprise = setTimeout(() => {
            derniere = 0
            void verifier()
          }, DELAI_APRES_SAISIE_MS)
        }
        if (decision === 'conflit') enr.signalerConflit()
        else if (decision === 'attendre') plusTard()
        else if (decision === 'recharger') {
          const ctrl = controleEditeur.current
          if (ctrl) {
            const p = ctrl.position()
            const ancien = ctrl.texte()
            const recale = (n: number) => recalerPosition(ancien, f.contenu, n)
            noterPosition(chemin, { editeur: { anchor: recale(p.anchor), head: recale(p.head), haut: recale(p.haut) } })
          }
          const discret = depuisAutreVue
          if (!rechargerDepuisRef.current(f)) plusTard()
          else if (!discret && etatType.current === 'note') rappels.current.onAvis(tCourant('fichier.miseAJourExterne'))
        }
      } catch {
        // Serveur injoignable, note déplacée… : rien à faire (le prochain enregistrement le dira).
      } finally {
        enCours = false
        depuisAutreVue = false
        if (aRefaire) {
          aRefaire = false
          derniere = 0
          depuisAutreVue = true
          void verifier()
        }
      }
    }
    verifierMaintenant.current = () => {
      derniere = 0
      depuisAutreVue = true
      void verifier()
    }
    // Enregistrement de la même note dans un autre onglet : vérification peu après
    // (regroupée pendant la frappe, pour ne pas recharger à chaque enregistrement).
    const surEcrit = (e: Event) => {
      const d = (e as CustomEvent<{ chemin: string; source: number }>).detail
      if (!d || d.chemin !== chemin || d.source === idVue.current) return
      if (interne) clearTimeout(interne)
      interne = setTimeout(() => {
        interne = null
        derniere = 0
        depuisAutreVue = true
        void verifier()
      }, 1200)
    }
    window.addEventListener(EVENEMENT_ECRIT, surEcrit)
    const surVisibilite = () => {
      if (document.visibilityState === 'visible') void verifier()
    }
    const surFocus = () => void verifier()
    window.addEventListener('focus', surFocus)
    document.addEventListener('visibilitychange', surVisibilite)
    const minuteur = setInterval(() => void verifier(), INTERVALLE_VERIFICATION_MS)
    return () => {
      window.removeEventListener('focus', surFocus)
      document.removeEventListener('visibilitychange', surVisibilite)
      clearInterval(minuteur)
      verifierMaintenant.current = null
      if (reprise) clearTimeout(reprise)
      if (interne) clearTimeout(interne)
      window.removeEventListener(EVENEMENT_ECRIT, surEcrit)
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [chemin, enNote])

  // Reconnexion après une expiration de session : une note restée en erreur se recharge.
  const enErreur = useRef(false)
  enErreur.current = etat.type === 'erreur'
  useEffect(
    () =>
      surReconnexion(() => {
        if (enErreur.current) setRechargement((r) => r + 1)
      }),
    [],
  )

  const actions = useMemo<ActionsEditeurCompletes>(() => {
    const avis = (m: string) => rappels.current.onAvis(m)
    /** Dessin ou diagramme créé : propose de l'ouvrir tout de suite (le lien est inséré entre-temps). */
    const proposerOuverture = (c: string, quoi: 'dessin' | 'diagramme') => {
      const fermer = () => setDialogue(null)
      const d = quoi === 'dessin'
      // Opération terminée après coup : si l'on écrit maintenant ailleurs (autre panneau,
      // recherche…), un dialogue prendrait le focus et les frappes : simple avis à la place.
      const ici = controleEditeur.current?.vue.contentDOM
      if (ici && !peutPrendreFocus(ici)) {
        avis(tCourant(d ? 'fichier.dessinCreeAvis' : 'fichier.diagrammeCreeAvis', { nom: nomDe(c) }))
        return
      }
      setDialogue(
        <DialogueConfirmer
          titre={tCourant(d ? 'fichier.dessinCree' : 'fichier.diagrammeCree')}
          bouton={tCourant(d ? 'fichier.ouvrirDessin' : 'fichier.ouvrirDiagramme')}
          annuler={tCourant('fichier.plusTard')}
          onFermer={fermer}
          onConfirmer={() => {
            fermer()
            rappels.current.onOuvrir(c)
          }}
        >
          <p>{tCourant(d ? 'fichier.dessinCreeTexte' : 'fichier.diagrammeCreeTexte', { nom: nomDe(c) })}</p>
        </DialogueConfirmer>,
      )
    }
    const lienPour = (c: string) => texteLien(c, [...rappels.current.fichiers(), c])
    /**
     * Envoie les fichiers un par un ; un échec n'empêche pas les suivants. Les
     * images sont d'abord réduites (si le réglage de l'appareil le permet) ;
     * `photo` : fichiers venant de l'appareil photo, nommés « Photo … ».
     */
    const televerserFichiers = async (fichiers: File[], photo = false) => {
      const max = rappels.current.infos?.televersementMaxMo
      const liens: string[] = []
      let echecs = 0
      let derniereErreur = ''
      const reduire = reductionActivee()
      for (const [i, f] of fichiers.entries()) {
        const date = new Date()
        let nom = photo ? nomPhoto(date, f.type) : nomFichierColle(f, date)
        const rang = fichiers.length > 1 ? ` (${i + 1}/${fichiers.length})` : ''
        let contenu: Blob = f
        if (reduire && estRetouchable(f.type)) {
          setEnvoi({ etat: 'encours', texte: tCourant('fichier.preparationImage', { nom }) + rang })
          const r = await preparerEnvoi(f, nom, reduire)
          contenu = r.fichier
          nom = r.nom
        }
        if (max && contenu.size > max * 1024 * 1024) {
          derniereErreur = tCourant('fichier.tropVolumineux', { nom, max })
          echecs++
          continue
        }
        setEnvoi({ etat: 'encours', texte: tCourant('fichier.envoi', { nom }) + rang })
        try {
          // Dossier par défaut du serveur (dossier des pièces jointes).
          const c = await televerser(contenu, nom)
          liens.push(lienPour(c))
        } catch (e) {
          echecs++
          const message =
            e instanceof ErreurApi && e.statut === 413 && max
              ? tCourant('fichier.tropVolumineux', { nom, max })
              : tCourant('fichier.echecEnvoi', { nom, message: e instanceof Error ? e.message : String(e) })
          derniereErreur = message
        }
      }
      // L'échec reste affiché jusqu'à ce que l'utilisateur le ferme.
      setEnvoi(echecs > 0 ? { etat: 'erreur', texte: derniereErreur } : null)
      if (liens.length > 0) {
        rappels.current.onArbreModifie()
        const ajoutes = tCourant('fichier.ajoutes', { n: liens.length })
        if (echecs === 0) avis(`${ajoutes}.`)
        else avis(tCourant('fichier.ajoutesEchecs', { ajoutes, n: echecs }))
      }
      return liens
    }
    /** Ouvre un sélecteur de fichier (ou l'appareil photo) ; renvoie les fichiers choisis. */
    const choisir = (accept: string, options: { multiple?: boolean; capture?: string }) =>
      new Promise<File[]>((resoudre) => {
        const champ = document.createElement('input')
        champ.type = 'file'
        champ.accept = accept
        champ.multiple = options.multiple ?? false
        if (options.capture) champ.setAttribute('capture', options.capture)
        champ.addEventListener('change', () => resoudre(Array.from(champ.files ?? [])))
        champ.addEventListener('cancel', () => resoudre([]))
        champ.click()
      })
    return {
      avis,
      televerserFichiers,
      vueCourante: () => controleEditeur.current?.vue ?? null,
      texteRiche: (view, de, a) => {
        // Sans sélection : le bloc sous le curseur (paragraphe, liste, citation, titre)
        // est repris dans la fenêtre et remplacé à l'insertion.
        const bloc = de === a ? blocAuCurseur(view.state, de) : null
        const from = bloc?.from ?? de
        const to = bloc?.to ?? a
        const md = view.state.sliceDoc(from, to)
        const html = md.trim() === '' ? '' : nettoyerHtmlColle(assainirHtml(rendreMarkdown(md).html))
        const fermer = () => {
          setDialogue(null)
          setTimeout(() => {
            if (view.dom.isConnected && peutPrendreFocus(view.contentDOM)) view.focus()
          }, 0)
        }
        setDialogue(
          <TexteRiche
            htmlInitial={html}
            remplace={from !== to}
            onFermer={fermer}
            onInserer={(markdown, inchange) => {
              fermer()
              // Rien changé dans la fenêtre : le fichier ne bouge pas d'un octet.
              if (inchange) return
              if (!view.dom.isConnected) {
                avis(tCourant('riche.noteFermee'))
                return
              }
              // Le texte repris a changé entre-temps (rechargement…) : on ne remplace rien.
              if (from !== to && view.state.sliceDoc(from, to) !== md) {
                avis(tCourant('riche.noteChangee'))
                return
              }
              if (from !== to && markdown === md) return
              const max = view.state.doc.length
              const debut = Math.min(from, max)
              const fin = Math.min(Math.max(to, debut), max)
              let texte = markdown
              // Plusieurs blocs insérés au milieu d'une ligne : séparés du texte voisin.
              if (texte.includes('\n') && from === to) {
                const ligne = view.state.doc.lineAt(debut)
                if (view.state.sliceDoc(ligne.from, debut).trim() !== '') texte = '\n\n' + texte
                if (view.state.sliceDoc(debut, ligne.to).trim() !== '') texte = texte + '\n\n'
              }
              if (texte === '' && debut === fin) return
              view.dispatch({
                changes: { from: debut, to: fin, insert: texte },
                selection: { anchor: debut + texte.length },
                scrollIntoView: true,
                userEvent: 'input',
              })
            }}
          />,
        )
      },
      nouveauDessin: async () => {
        const date = new Date()
        for (let rang = 1; rang <= 20; rang++) {
          const c = joindre(parentDe(chemin), nomNouveauDessin(date, rang))
          try {
            await ecrireFichier(c, dessinVide(), '')
          } catch (e) {
            if (e instanceof ErreurApi && e.statut === 409) continue
            throw e
          }
          rappels.current.onArbreModifie()
          proposerOuverture(c, 'dessin')
          return lienPour(c)
        }
        throw new Error(tCourant('fichier.pasDeNomDessin'))
      },
      nouveauDiagramme: async () => {
        const date = new Date()
        for (let rang = 1; rang <= 20; rang++) {
          const c = joindre(parentDe(chemin), nomNouveauDiagramme(horodatage(date), rang))
          try {
            await ecrireFichier(c, diagrammeVide(idAleatoire()), '')
          } catch (e) {
            if (e instanceof ErreurApi && e.statut === 409) continue
            throw e
          }
          rappels.current.onArbreModifie()
          proposerOuverture(c, 'diagramme')
          return lienPour(c)
        }
        throw new Error(tCourant('fichier.pasDeNomDiagramme'))
      },
      choisirImages: () =>
        choisir('image/png,image/jpeg,image/gif,image/webp,image/svg+xml', { multiple: true }).then((f) =>
          televerserFichiers(f),
        ),
      // Ouvre directement l'appareil photo arrière (téléphone, tablette).
      prendrePhoto: () =>
        choisir('image/*', { capture: 'environment' }).then((f) => {
          // « image/* » laisse passer d'autres formats (HEIC si non converti) : même tri que le collage.
          const { acceptes, ignores } = trierFichiersColles(f)
          if (ignores.length > 0) avis(tCourant('editeur.fichierIgnore', { nom: ignores[0]?.name ?? '' }))
          return televerserFichiers(acceptes, true)
        }),
      ouvrirLien: (lien: LienActive, nouvelOnglet?: boolean) => {
        const nouvel = nouvelOnglet === true && rappels.current.onglets === true
        if (lien.genre === 'wiki') {
          const { cible } = decouperLien(lien.interieur)
          if (cible !== '') rappels.current.onOuvrirCible(cible, chemin, nouvel)
          return
        }
        const url = lien.url.trim()
        if (estLienExterne(url)) {
          window.open(url, '_blank', 'noopener,noreferrer')
        } else if (!aUnSchema(url)) {
          let cible = url.split('#')[0] ?? ''
          try {
            cible = decodeURIComponent(cible)
          } catch {
            // gardé tel quel
          }
          if (cible !== '') rappels.current.onOuvrirCible(cible, chemin, nouvel)
        }
      },
    }
  }, [chemin])

  const recharger = () => setRechargement((r) => r + 1)
  const fermerDialogue = () => setDialogue(null)

  /** Case cochée en vue lecture : enregistre ce qui est en attente, coche sur le serveur, recharge. */
  const cocher = async (ligne: number, cochee: boolean) => {
    if (caseEnCours.current || etat.type !== 'note') return
    caseEnCours.current = true
    try {
      if (!(await etat.enr.vider())) {
        onAvis(tr('fichier.nonEnregistree'))
        return
      }
      const attendu = texteRef.current.split('\n')[ligne - 1]
      if (attendu === undefined) return
      await cocherCase(chemin, ligne, attendu, cochee)
      recharger()
    } catch (e) {
      if (e instanceof ErreurConflit) {
        onAvis(tr('fichier.changeeRechargee'))
        recharger()
      } else {
        onAvis(e instanceof Error ? e.message : String(e))
      }
    } finally {
      caseEnCours.current = false
    }
  }

  const titres = useMemo(
    () => (etat.type === 'lecture-seule' ? extraireTitres(etat.texte) : extraireTitres(lecture ? texteLecture : texteSommaire)),
    [etat, lecture, texteLecture, texteSommaire],
  )

  const allerAuTitre = (t: Titre, rang: number) => {
    fermerDialogue()
    // Après la fermeture du dialogue (qui rend le focus au bouton « Sommaire »).
    setTimeout(() => {
      if (lecture || etat.type === 'lecture-seule') {
        const el = contenuLecture.current
        if (!el) return
        const cible =
          el.querySelector<HTMLElement>(`:scope > [data-ligne="${t.ligne}"]`) ??
          el.querySelectorAll<HTMLElement>(':scope > h1, :scope > h2, :scope > h3, :scope > h4, :scope > h5, :scope > h6')[rang]
        cible?.scrollIntoView({ block: 'start' })
      } else {
        controleEditeur.current?.allerALigne(t.ligne)
      }
    }, 0)
  }

  const ouvrirSommaire = () =>
    setDialogue(<Sommaire titres={titres} onChoisir={allerAuTitre} onFermer={fermerDialogue} />)

  const ouvrirHistorique = () => {
    const courant = etat
    setDialogue(
      <Historique
        chemin={chemin}
        titre={titre}
        avant={async () => {
          if (courant.type === 'lecture-seule') return courant.version
          if (courant.type !== 'note') throw new Error(tCourant('fichier.nonChargee'))
          if (!(await courant.enr.vider())) {
            throw new Error(tCourant('espace.noteOuverteNonEnregistree'))
          }
          return courant.enr.versionActuelle
        }}
        onRestaure={() => {
          fermerDialogue()
          onAvis(tCourant('fichier.versionRestauree'))
          // Rechargement complet (l'éditeur repart du contenu restauré).
          etatType.current = 'chargement'
          recharger()
        }}
        onFermer={fermerDialogue}
      />,
    )
  }

  const imprimer = () => {
    const texte = etat.type === 'lecture-seule' ? etat.texte : etat.type === 'note' ? texteRef.current : null
    if (texte === null) return
    onAvis(tr('fichier.preparationImpression'))
    setImpression((i) => ({ texte, numero: (i?.numero ?? 0) + 1 }))
  }

  const zoneImpression = impression && (
    <ZoneImpression
      key={impression.numero}
      chemin={chemin}
      titre={titre}
      texte={impression.texte}
      onTermine={() => setImpression(null)}
    />
  )

  const boutonsEntete = (
    <>
      {titres.length > 0 && (
        <BoutonIcone icone="sommaire" libelle={tr('sommaire.titre')} className="bouton-entete" onClick={ouvrirSommaire} />
      )}
      <BoutonIcone icone="historique" libelle={tr('fichier.historiqueVersions')} className="bouton-entete" onClick={ouvrirHistorique} />
      <BoutonIcone icone="imprimante" libelle={tr('fichier.imprimerTitre')} className="bouton-entete" onClick={imprimer} />
    </>
  )

  /** Bouton « Markdown » (Alt+M) : texte brut ↔ aperçu en direct. Depuis la lecture : ouvre l'éditeur en mode source. */
  const basculerSource = () => {
    const s = lecture ? true : !source
    if (lecture) basculerMode()
    setSource(s)
    memoriserSource(chemin, s)
  }

  /** Bouton de l'en-tête : texte enrichi sur la sélection, sinon sur le bloc du curseur. */
  const ouvrirTexteRiche = () => {
    const c = controleEditeur.current
    if (!c || !actions.texteRiche) return
    const sel = c.vue.state.selection.main
    actions.texteRiche(c.vue, sel.from, sel.to)
  }

  const basculerMode = () => {
    const l = !lecture
    if (l) {
      setTexteLecture(texteRef.current)
      // Éditeur → lecture : la lecture s'ouvre sur la ligne affichée en haut de l'éditeur.
      const pos = controleEditeur.current?.position()
      if (pos) {
        noterPosition(chemin, { editeur: pos })
        ligneVersLecture.current = ligneDePosition(texteRef.current, pos.haut)
      }
    } else {
      // Lecture → éditeur : l'éditeur s'ouvre sur la ligne affichée en haut de la lecture
      // (position et curseur précédents gardés si l'on n'a pas défilé).
      const zone = contenuLecture.current?.parentElement
      const ligne = zone ? ligneVisibleLecture(zone) : null
      const avant = positionsNotes.get(chemin)?.editeur
      const ligneAvant = avant ? ligneDePosition(texteRef.current, avant.haut) : null
      if (zone && ligne !== null && !(ligneAvant !== null && memeEndroit(lignesReperes(zone), ligne, ligneAvant))) {
        const p = positionDeLigne(texteRef.current, ligne)
        noterPosition(chemin, { editeur: { anchor: p, head: p, haut: p } })
      }
      ligneVersLecture.current = undefined
    }
    setLecture(l)
    memoriserMode(chemin, l)
  }

  if (etat.type === 'chargement') {
    return (
      <article className="vue">
        <p className="discret marge">{tr('commun.chargement')}</p>
      </article>
    )
  }
  if (etat.type === 'erreur') {
    return (
      <article className="vue">
        <header className="entete-note">
          <h1>{titre}</h1>
        </header>
        <div className="marge">
          <p className="erreur" role="alert">
            {etat.message}
          </p>
          <button type="button" className="secondaire" onClick={recharger}>
            {tr('commun.reessayer')}
          </button>
        </div>
      </article>
    )
  }
  if (etat.type === 'non-utf8') {
    return (
      <article className="vue">
        <header className="entete-note">
          <h1>{titre}</h1>
        </header>
        <div className="marge">
          <p>{tr('fichier.nonUtf8')}</p>
          <a className="bouton-lien" href={urlBrut(chemin)} target="_blank" rel="noopener noreferrer">
            {tr('fichier.ouvrirBrut')}
          </a>
        </div>
      </article>
    )
  }
  if (etat.type === 'lecture-seule') {
    return (
      <article className="vue">
        <header className="entete-note">
          <h1>{titre}</h1>
          <span className="indicateur">{tr('fichier.lectureSeule')}</span>
          {boutonsEntete}
          <BoutonMenuFichier onMenu={p.onMenu} />
        </header>
        <p className="bandeau">{tr('fichier.finsMelangees')}</p>
        <VueLecture
          chemin={chemin}
          texte={etat.texte}
          onOuvrir={(c) => p.onOuvrir(c)}
          onOuvrirNouvelOnglet={p.onglets ? (c) => p.onOuvrir(c, true) : undefined}
          onLienAbsent={(c) => p.onOuvrirCible(c, chemin)}
          onEtiquette={p.onEtiquette}
          conteneurRef={contenuLecture}
        />
        {dialogue}
        {zoneImpression}
      </article>
    )
  }

  const enr = etat.enr
  return (
    <article
      className="vue"
      onKeyDown={(e) => {
        // Alt+M : mode source « Markdown » (comme Alt+N, Alt+J : touche physique, sans Ctrl).
        if (e.altKey && !e.ctrlKey && !e.metaKey && !e.shiftKey && e.code === 'KeyM' && !e.defaultPrevented) {
          e.preventDefault()
          basculerSource()
        }
      }}
    >
      <header className="entete-note">
        <h1>{titre}</h1>
        <Indicateur info={info} />
        {!lecture && (
          <BoutonIcone icone="texte-riche" libelle={tr('fichier.texteRicheBloc')} className="bouton-entete" onClick={ouvrirTexteRiche} />
        )}
        {boutonsEntete}
        <BoutonIcone
          icone={lecture ? 'crayon' : 'livre'}
          libelle={lecture ? tr('fichier.passerEdition') : tr('fichier.passerLecture')}
          className="bouton-entete bascule-mode"
          onClick={basculerMode}
          aria-pressed={lecture}
        />
        <BoutonIcone
          icone="markdown"
          libelle={source && !lecture ? tr('fichier.quitterSource') : tr('fichier.modeSource')}
          className="bouton-entete bascule-source"
          onClick={basculerSource}
          aria-pressed={source && !lecture}
        />
        <BoutonMenuFichier onMenu={p.onMenu} />
      </header>
      <BandeauxEnregistrement
        info={info}
        enr={enr}
        chemin={chemin}
        quoi="note"
        recharger={recharger}
        onArbreModifie={onArbreModifie}
        onAvis={onAvis}
      />
      {envoi && <BandeauEnvoi envoi={envoi} onFermer={() => setEnvoi(null)} />}
      {lecture ? (
        <VueLecture
          chemin={chemin}
          texte={texteLecture}
          onOuvrir={(c) => p.onOuvrir(c)}
          onOuvrirNouvelOnglet={p.onglets ? (c) => p.onOuvrir(c, true) : undefined}
          onLienAbsent={(c) => p.onOuvrirCible(c, chemin)}
          onCase={(l, c) => void cocher(l, c)}
          onEtiquette={p.onEtiquette}
          conteneurRef={contenuLecture}
          defilementInitial={positionsNotes.get(chemin)?.lecture}
          ligneInitiale={ligneVersLecture.current}
          onDefilement={(haut) => noterPosition(chemin, { lecture: haut })}
        />
      ) : (
        <Editeur
          key={etat.numero}
          texteInitial={texteRef.current}
          positionInitiale={positionsNotes.get(chemin)?.editeur}
          onPosition={(pos) => noterPosition(chemin, { editeur: pos })}
          onModifie={(t) => {
            texteRef.current = t
            derniereSaisie.current = Date.now()
            rappels.current.onModifiee?.()
            // Enregistreur en service à l'instant de la frappe (il change lors d'un rechargement en place).
            ;(enrCourant.current ?? enr).modifier(t)
            if (minuteurSommaire.current) clearTimeout(minuteurSommaire.current)
            minuteurSommaire.current = setTimeout(() => setTexteSommaire(texteRef.current), 600)
          }}
          controle={controleEditeur}
          actions={actions}
          fichiers={p.fichiers}
          etiquette={tr('fichier.contenuDe', { titre })}
          chemin={chemin}
          focusInitial={focusAFaire.current}
          source={source}
        />
      )}
      {dialogue}
      {zoneImpression}
    </article>
  )
}

/** Bandeau d'envoi d'images : « Envoi de … » pendant l'envoi, ou l'erreur du dernier échec. */
function BandeauEnvoi({ envoi, onFermer }: { envoi: { etat: 'encours' | 'erreur'; texte: string }; onFermer: () => void }) {
  const t = useT()
  if (envoi.etat === 'encours') {
    return (
      <p className="bandeau bandeau-envoi" role="status" aria-live="polite">
        <span className="roue-envoi" aria-hidden="true" />
        {envoi.texte}
      </p>
    )
  }
  return (
    <div className="bandeau bandeau-erreur" role="alert">
      <p>{envoi.texte}</p>
      <div className="actions-bandeau">
        <button type="button" className="secondaire" onClick={onFermer}>
          {t('commun.fermer')}
        </button>
      </div>
    </div>
  )
}
