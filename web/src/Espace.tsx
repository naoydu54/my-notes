import { useCallback, useEffect, useMemo, useRef, useState, type PointerEvent as ReactPointerEvent, type ReactNode } from 'react'
import {
  cocherCase,
  creerDossier,
  ecrireFichier,
  ErreurApi,
  lireArbre,
  lireFichier,
  lireInfos,
  surReconnexion,
  listerFichiers,
  mettreALaCorbeille,
  resoudreLien,
  seDeconnecter,
  type Infos,
  type Noeud,
  type ResultatDeplacement,
  type Tache,
} from './api'
import { Etiquettes } from './Etiquettes'
import {
  appliquerModele,
  cheminNoteDuJour,
  contenuJourParDefaut,
  dateIso,
  dossierJournal,
  dossierModeles,
} from './modeles'
import { DialoguePartage, NotesPartagees } from './Partage'
import { ConnecteurIA } from './ConnecteurIA'
import { Reglages } from './Reglages'
import { Taches } from './Taches'
import { appliquerOrdre, deplacerDeplies, listeDossiers, listeOrdre, placer, sansCaches, trouver } from './arbre'
import { Arborescence, type Position } from './Arborescence'
import { Corbeille } from './Corbeille'
import { LiensEntrants } from './LiensEntrants'
import { ajouterRecent, ecrireRecents, lireRecents, usePreferences } from './preferences'
import { SectionRaccourcis } from './Raccourcis'
import {
  ancetres,
  depuisAncre,
  estDans,
  existeSousAutreForme,
  messageDejaExistant,
  cheminNouvelleNote,
  estMarkdown,
  joindre,
  nomDe,
  parentDe,
  remplacerPrefixe,
  sansExtensionMd,
  versAncre,
} from './chemins'
import {
  AvertissementLiensCasses,
  AvertissementPartages,
  DialogueConfirmer,
  DialogueDeplacement,
  DialogueNom,
  libelleDossier,
  MenuActions,
  type ActionMenu,
  NotesNonMisesAJour,
} from './dialogues'
import { Dialogue } from './Dialogue'
import { CLE_DEPLIES, effacerDonneesPersonnelles } from './donneesLocales'
import { contenuNouveauFichier, typesNouveauFichier } from './nouveauFichier'
import type { Enregistreur } from './enregistreur'
import { MenuUtilisateur } from './MenuUtilisateur'
import { Recherche } from './Recherche'
import { deplacerMemoiresNotes, VueFichier } from './VueFichier'
import { useT } from './i18n'

const CLE_REPLIE = 'notes.listeMasquee'
/** Même seuil que la feuille de style : en dessous, la liste devient un tiroir. */
const PETIT_ECRAN = '(max-width: 799px)'

const CLE_LARGEUR = 'notes.largeurListe'
const LARGEUR_DEFAUT = 300
const LARGEUR_MIN = 200
const LARGEUR_MAX = 600
const bornerLargeur = (l: number) => Math.round(Math.min(LARGEUR_MAX, Math.max(LARGEUR_MIN, l)))

function lireLargeur(): number {
  try {
    const v = Number(localStorage.getItem(CLE_LARGEUR))
    return Number.isFinite(v) && v > 0 ? bornerLargeur(v) : LARGEUR_DEFAUT
  } catch {
    return LARGEUR_DEFAUT
  }
}

function lireReplie(): boolean {
  try {
    return localStorage.getItem(CLE_REPLIE) === '1'
  } catch {
    return false
  }
}

function lireDeplies(): Set<string> {
  try {
    const v: unknown = JSON.parse(localStorage.getItem(CLE_DEPLIES) ?? '[]')
    return new Set(Array.isArray(v) ? v.filter((x): x is string => typeof x === 'string') : [])
  } catch {
    return new Set()
  }
}

function ecrireDeplies(d: Set<string>) {
  try {
    localStorage.setItem(CLE_DEPLIES, JSON.stringify([...d]))
  } catch {
    // Stockage indisponible (navigation privée) : sans gravité.
  }
}

const message = (e: unknown) => (e instanceof Error ? e.message : String(e))
const adresseSansAncre = () => location.pathname + location.search

interface Props {
  utilisateur?: string
  onDeconnecte: () => void
  /** Bandeau affiché sous la barre du haut, dans le flux (ex. dernière connexion). */
  bandeau?: ReactNode
}

export function Espace({ utilisateur, onDeconnecte, bandeau }: Props) {
  const [racine, setRacine] = useState<Noeud | null>(null)
  const [erreurArbre, setErreurArbre] = useState('')
  const [deplies, setDeplies] = useState<Set<string>>(lireDeplies)
  const [dossierSel, setDossierSel] = useState('')
  const [ouvert, setOuvertEtat] = useState<string | null>(() => depuisAncre(location.hash))
  const ouvertRef = useRef(ouvert)
  const [generation, setGeneration] = useState(0)
  const [tiroir, setTiroir] = useState(false)
  const [replie, setReplie] = useState(lireReplie)
  const [largeur, setLargeur] = useState(lireLargeur)
  const appliRef = useRef<HTMLDivElement>(null)
  const [dialogue, setDialogue] = useState<ReactNode>(null)
  const [avis, setAvis] = useState('')
  const enrRef = useRef<Enregistreur | null>(null)
  const fichiersRef = useRef<string[]>([])
  const [infos, setInfos] = useState<Infos | null>(null)
  /** Partage proposé sauf si le serveur l'a désactivé (NOTES_PARTAGE=0). */
  const partageActif = infos !== null && infos.partage !== false
  /** Connecteur IA proposé seulement si le serveur l'annonce (NOTES_CONNECTEUR_IA). */
  const connecteurActif = infos !== null && infos.connecteurIA === true
  const [tourArbre, setTourArbre] = useState(0)
  const { prefs, modifier: modifierPrefs, recharger: rechargerPrefs } = usePreferences(setAvis)
  const [recents, setRecents] = useState(lireRecents)
  const t = useT()

  const dossiersRecherche = useMemo(
    () => (racine ? listeDossiers(sansCaches(racine)).filter((d) => d !== '') : []),
    [racine],
  )
  const racineAffichee = useMemo(() => (racine ? appliquerOrdre(racine, prefs.ordre) : null), [racine, prefs.ordre])
  const existants = useMemo(() => {
    const res = new Set<string>()
    const parcourir = (n: Noeud) => {
      res.add(n.chemin)
      n.enfants?.forEach(parcourir)
    }
    if (racine) parcourir(racine)
    return res
  }, [racine])

  // Fichier ouvert avant le fichier courant (bouton « Fermer » d'un diagramme).
  const precedentRef = useRef<string | null>(null)
  const definirOuvert = (c: string | null) => {
    if (c !== ouvertRef.current) precedentRef.current = ouvertRef.current
    ouvertRef.current = c
    setOuvertEtat(c)
  }
  const fermerDialogue = () => setDialogue(null)

  const rechargerArbre = useCallback(() => {
    // Liste plate des fichiers, pour la complétion des liens (échec sans gravité).
    listerFichiers()
      .then((f) => {
        fichiersRef.current = f.filter((c) => !c.split('/').some((p) => p.startsWith('.')))
      })
      .catch(() => {})
    return lireArbre()
      .then((r) => {
        setRacine(sansCaches(r))
        setErreurArbre('')
        setTourArbre((t) => t + 1)
      })
      .catch((e: unknown) => setErreurArbre(message(e)))
  }, [])

  useEffect(() => {
    const lire = () =>
      lireInfos()
        .then(setInfos)
        .catch(() => {})
    void lire()
    // Après une reconnexion : informations (draw.io…) et arborescence relues si elles avaient échoué.
    return surReconnexion(() => {
      void lire()
      void rechargerArbre()
    })
  }, [rechargerArbre])

  useEffect(() => {
    void rechargerArbre()
  }, [rechargerArbre])

  useEffect(() => ecrireDeplies(deplies), [deplies])
  useEffect(() => ecrireRecents(recents), [recents])
  useEffect(() => {
    if (ouvert !== null) setRecents((r) => ajouterRecent(r, ouvert))
  }, [ouvert])

  useEffect(() => {
    try {
      localStorage.setItem(CLE_REPLIE, replie ? '1' : '0')
    } catch {
      // Stockage indisponible : sans gravité.
    }
  }, [replie])

  // Largeur de la liste : variable CSS posée en JS (la CSP interdit les styles en ligne dans le HTML).
  useEffect(() => {
    appliRef.current?.style.setProperty('--largeur-lateral', `${largeur}px`)
    try {
      localStorage.setItem(CLE_LARGEUR, String(largeur))
    } catch {
      // Stockage indisponible : sans gravité.
    }
  }, [largeur])

  const redimensionner = (e: ReactPointerEvent<HTMLDivElement>) => {
    if (e.button !== 0) return
    e.preventDefault()
    const poignee = e.currentTarget
    poignee.setPointerCapture(e.pointerId)
    const depart = e.clientX
    const initiale = largeur
    const bouger = (ev: PointerEvent) => setLargeur(bornerLargeur(initiale + ev.clientX - depart))
    const fin = () => {
      poignee.removeEventListener('pointermove', bouger)
      poignee.removeEventListener('pointerup', fin)
      poignee.removeEventListener('pointercancel', fin)
      document.body.classList.remove('redimensionnement')
    }
    document.body.classList.add('redimensionnement')
    poignee.addEventListener('pointermove', bouger)
    poignee.addEventListener('pointerup', fin)
    poignee.addEventListener('pointercancel', fin)
  }

  // Petit écran : le bouton ouvre le tiroir ; grand écran : il masque ou affiche la liste.
  const basculerListe = () => {
    if (window.matchMedia(PETIT_ECRAN).matches) setTiroir((t) => !t)
    else setReplie((r) => !r)
  }
  const listeVisible = window.matchMedia(PETIT_ECRAN).matches ? tiroir : !replie

  // Message temporaire.
  useEffect(() => {
    if (!avis) return
    const t = setTimeout(() => setAvis(''), 5000)
    return () => clearTimeout(t)
  }, [avis])

  // La note ouverte : ses dossiers parents sont dépliés et son dossier devient le dossier courant.
  useEffect(() => {
    if (ouvert === null) return
    setDossierSel(parentDe(ouvert))
    setDeplies((d) => {
      const manquants = ancetres(ouvert).filter((a) => !d.has(a))
      return manquants.length === 0 ? d : new Set([...d, ...manquants])
    })
  }, [ouvert])

  /**
   * Enregistre la note ouverte avant de la quitter. Si c'est impossible
   * (conflit, erreur réseau), demande à l'utilisateur. Renvoie vrai pour continuer.
   */
  const quitterNote = useCallback(async (): Promise<boolean> => {
    const enr = enrRef.current
    if (!enr || (await enr.vider())) return true
    return new Promise<boolean>((resoudre) => {
      setDialogue(
        <DialogueConfirmer
          titre={t('espace.nonEnregistreesTitre')}
          bouton={t('espace.quitterSansEnregistrer')}
          annuler={t('espace.resterSurNote')}
          danger
          onConfirmer={() => {
            setDialogue(null)
            resoudre(true)
          }}
          onFermer={() => {
            setDialogue(null)
            resoudre(false)
          }}
        >
          <p>{t('espace.nonEnregistreesTexte')}</p>
        </DialogueConfirmer>,
      )
    })
  }, [t])

  /** Note qu'on vient de créer : son éditeur prendra le focus (voir VueFichier). */
  const focusNouveau = useRef<string | null>(null)
  const ouvrir = useCallback(
    async (c: string) => {
      setTiroir(false)
      if (c !== focusNouveau.current) focusNouveau.current = null
      if (c === ouvertRef.current) return
      if (!(await quitterNote())) return
      definirOuvert(c)
      history.pushState(null, '', versAncre(c))
    },
    [quitterNote],
  )

  /** Ouvre la cible d'un lien ; si elle n'existe pas, propose de créer la note. */
  const ouvrirCible = useCallback(
    async (cible: string, depuis: string) => {
      let chemin: string | null
      try {
        chemin = await resoudreLien(cible, depuis)
      } catch (e) {
        setAvis(message(e))
        return
      }
      if (chemin) {
        await ouvrir(chemin)
        return
      }
      // Note absente : créée à côté de la note d'origine, ou depuis la racine
      // si la cible contient un dossier (même règle que la résolution).
      const nouveau = cheminNouvelleNote(cible, depuis)
      if (nouveau === null) {
        setAvis(t('commun.introuvable', { cible }))
        return
      }
      setDialogue(
        <DialogueConfirmer
          titre={t('espace.noteIntrouvable')}
          bouton={t('espace.creerLaNote')}
          onFermer={fermerDialogue}
          onConfirmer={async () => {
            try {
              await ecrireFichier(nouveau, '', '')
            } catch (e) {
              if (!(e instanceof ErreurApi && e.statut === 409)) throw e
            }
            fermerDialogue()
            void rechargerArbre()
            focusNouveau.current = nouveau
            await ouvrir(nouveau)
          }}
        >
          <p>{t('espace.noteAbsente', { cible, dossier: libelleDossier(parentDe(nouveau)) })}</p>
        </DialogueConfirmer>,
      )
    },
    [ouvrir, rechargerArbre, t],
  )

  const fermerNote = () => {
    definirOuvert(null)
    history.replaceState(null, '', adresseSansAncre())
  }

  // Bouton « précédent » du navigateur ou adresse modifiée à la main.
  useEffect(() => {
    const surNavigation = () => {
      const c = depuisAncre(location.hash)
      if (c === ouvertRef.current) return
      void quitterNote().then((ok) => {
        if (ok) definirOuvert(c)
        else history.replaceState(null, '', ouvertRef.current ? versAncre(ouvertRef.current) : adresseSansAncre())
      })
    }
    window.addEventListener('popstate', surNavigation)
    return () => window.removeEventListener('popstate', surNavigation)
  }, [quitterNote])

  // Quitter la page ou passer à une autre application (iPhone) : enregistrer tout de suite.
  useEffect(() => {
    const avantDeQuitter = (e: BeforeUnloadEvent) => {
      const enr = enrRef.current
      if (enr?.nonEnregistre) {
        void enr.vider()
        e.preventDefault()
      }
    }
    const visibilite = () => {
      if (document.visibilityState === 'hidden') void enrRef.current?.vider()
    }
    window.addEventListener('beforeunload', avantDeQuitter)
    document.addEventListener('visibilitychange', visibilite)
    return () => {
      window.removeEventListener('beforeunload', avantDeQuitter)
      document.removeEventListener('visibilitychange', visibilite)
    }
  }, [])

  /** À appeler avant une opération qui peut toucher la note ouverte. */
  const enregistrerNoteOuverte = async () => {
    const enr = enrRef.current
    if (enr && !(await enr.vider())) {
      throw new Error(t('espace.noteOuverteNonEnregistree'))
    }
  }

  const basculer = (c: string) => {
    setDossierSel(c)
    setDeplies((d) => {
      const n = new Set(d)
      if (n.has(c)) n.delete(c)
      else n.add(c)
      return n
    })
  }

  // --- Opérations ------------------------------------------------------------------

  /** Contenu d'une note créée à partir d'un modèle (variables remplacées, reste copié tel quel). */
  const depuisModele = async (modele: string, titre: string, date: Date) => {
    let f
    try {
      f = await lireFichier(modele)
    } catch (e) {
      throw new Error(t('espace.modeleIllisible', { modele, message: message(e) }))
    }
    if (!f.modifiable) throw new Error(t('espace.modeleNonUtf8', { modele }))
    return appliquerModele(f.contenu, { titre, date })
  }

  /** Modèles proposés à la création d'une note : notes .md du dossier des modèles. */
  const listeModeles = () => {
    const d = dossierModeles(prefs.modeles?.dossier)
    return fichiersRef.current.filter((c) => estMarkdown(c) && c !== d && estDans(c, d))
  }

  const nouvelleNote = () => {
    const dossier = dossierSel
    setDialogue(
      <DialogueNom
        titre={t('espace.nouvelleNote')}
        libelle={t('espace.nomDans', { dossier: libelleDossier(dossier) })}
        initial={t('espace.sansTitre')}
        suffixe=".md"
        bouton={t('commun.creer')}
        modeles={listeModeles()}
        types={typesNouveauFichier(Boolean(infos?.drawio))}
        onFermer={fermerDialogue}
        onValider={async (nom, modele, type) => {
          const c = joindre(dossier, nom)
          if (existeSousAutreForme(c, existants)) throw new Error(t('nom.formeUnicode'))
          const contenu = modele ? await depuisModele(modele, sansExtensionMd(nom), new Date()) : contenuNouveauFichier(type)
          try {
            await ecrireFichier(c, contenu, '')
          } catch (e) {
            if (e instanceof ErreurApi && e.statut === 409) throw new Error(messageDejaExistant(e.message, t('espace.fichierExiste')))
            throw e
          }
          fermerDialogue()
          void rechargerArbre()
          if (estMarkdown(c)) focusNouveau.current = c
          await ouvrir(c)
        }}
      />,
    )
  }

  /** Ouvre la note du jour (Journal/AAAA-MM-JJ.md, date locale) ; la crée si besoin. */
  const jourEnCours = useRef(false)
  const noteDuJour = async () => {
    if (jourEnCours.current) return
    jourEnCours.current = true
    try {
      const maintenant = new Date()
      const c = cheminNoteDuJour(dossierJournal(prefs.journal?.dossier), maintenant)
      if (!existants.has(c)) {
        for (const a of ancetres(c)) {
          if (existants.has(a)) continue
          try {
            await creerDossier(a)
          } catch (e) {
            if (!(e instanceof ErreurApi && e.statut === 409)) throw e
          }
        }
        let contenu = contenuJourParDefaut(maintenant)
        const modele = prefs.journal?.modele?.trim()
        if (modele) {
          try {
            contenu = await depuisModele(modele, dateIso(maintenant), maintenant)
          } catch (e) {
            setAvis(`${message(e)} ${t('espace.creeeSansModele')}`)
          }
        }
        try {
          await ecrireFichier(c, contenu, '')
        } catch (e) {
          // Déjà créée (autre appareil, liste pas encore à jour) : on l'ouvre telle quelle.
          if (!(e instanceof ErreurApi && e.statut === 409)) throw e
        }
        void rechargerArbre()
        focusNouveau.current = c
      }
      await ouvrir(c)
    } catch (e) {
      setAvis(message(e))
    } finally {
      jourEnCours.current = false
    }
  }

  /** Coche une tâche depuis la liste des tâches ; la note ouverte est enregistrée avant et rechargée après. */
  const cocherDepuisListe = async (t: Tache, cochee: boolean) => {
    const touche = ouvertRef.current === t.chemin
    if (touche) await enregistrerNoteOuverte()
    try {
      await cocherCase(t.chemin, t.ligne, t.texte, cochee)
    } finally {
      if (touche) setGeneration((g) => g + 1)
    }
  }

  const etiquettes = (initiale?: string) =>
    setDialogue(
      <Etiquettes
        key={initiale ?? ''}
        initiale={initiale}
        onFermer={fermerDialogue}
        onOuvrir={(c) => {
          fermerDialogue()
          void ouvrir(c)
        }}
      />,
    )

  const taches = () =>
    setDialogue(
      <Taches
        onFermer={fermerDialogue}
        onCocher={cocherDepuisListe}
        onOuvrir={(c) => {
          fermerDialogue()
          void ouvrir(c)
        }}
      />,
    )

  const reglages = () => {
    const dossiers: string[] = []
    const parcourir = (n: Noeud) => {
      if (n.type !== 'dossier') return
      if (n.chemin !== '') dossiers.push(n.chemin)
      n.enfants?.forEach(parcourir)
    }
    if (racine) parcourir(racine)
    setDialogue(
      <Reglages
        prefs={prefs}
        dossiers={dossiers.sort((a, b) => a.localeCompare(b, 'fr'))}
        notes={fichiersRef.current.filter(estMarkdown)}
        onFermer={fermerDialogue}
        onDeconnecte={() => {
          // Session courante fermée depuis la liste des appareils.
          fermerDialogue()
          effacerDonneesPersonnelles()
          onDeconnecte()
        }}
        onEnregistrer={(journal, modeles) => {
          fermerDialogue()
          modifierPrefs((p) => ({ ...p, journal, modeles }))
          setAvis(t('reglages.enregistres'))
        }}
      />,
    )
  }

  const notesPartagees = () =>
    setDialogue(
      <NotesPartagees
        onFermer={fermerDialogue}
        onOuvrir={(c) => {
          fermerDialogue()
          void ouvrir(c)
        }}
      />,
    )

  const connecteurIA = () => setDialogue(<ConnecteurIA onFermer={fermerDialogue} />)

  const nouveauDossier = () => {
    const dossier = dossierSel
    setDialogue(
      <DialogueNom
        titre={t('espace.nouveauDossier')}
        libelle={t('espace.nomDossierDans', { dossier: libelleDossier(dossier) })}
        bouton={t('commun.creer')}
        onFermer={fermerDialogue}
        onValider={async (nom) => {
          const c = joindre(dossier, nom)
          if (existeSousAutreForme(c, existants)) throw new Error(t('nom.formeUnicode'))
          try {
            await creerDossier(c)
          } catch (e) {
            if (e instanceof ErreurApi && e.statut === 409) throw new Error(messageDejaExistant(e.message, t('espace.elementExiste')))
            throw e
          }
          fermerDialogue()
          setDeplies((d) => new Set([...d, ...ancetres(c), c]))
          setDossierSel(c)
          await rechargerArbre()
        }}
      />,
    )
  }

  const apresDeplacement = (de: string, vers: string, resultat: ResultatDeplacement) => {
    const modifies = resultat.fichiersModifies
    fermerDialogue()
    setRecents((r) => r.map((c) => remplacerPrefixe(c, de, vers) ?? c))
    // Mode Lecture mémorisé et position de lecture : suivent aussi la note.
    deplacerMemoiresNotes(de, vers)
    // Le serveur a mis à jour favoris et ordre : on relit.
    void rechargerPrefs()
    setDeplies((d) => deplacerDeplies(d, de, vers))
    setDossierSel((s) => remplacerPrefixe(s, de, vers) ?? s)
    const o = ouvertRef.current
    if (o !== null) {
      const nouveau = remplacerPrefixe(o, de, vers)
      if (nouveau !== null) {
        definirOuvert(nouveau)
        history.replaceState(null, '', versAncre(nouveau))
        setGeneration((g) => g + 1)
      } else if (modifies.some((f) => f.chemin === o)) {
        // Les liens de la note ouverte ont été réécrits : on recharge sa nouvelle version.
        setGeneration((g) => g + 1)
      }
    }
    const n = modifies.length
    setAvis(n > 0 ? t('espace.termineLiens', { n }) : t('espace.termine'))
    if (resultat.echecs.length > 0 || resultat.nonAnalysees.length > 0) {
      // Message persistant : ces notes demandent une vérification à la main.
      setDialogue(
        <Dialogue
          titre={t('espace.deplacementEffectue')}
          onFermer={fermerDialogue}
          actions={
            <button type="button" className="principal" onClick={fermerDialogue}>
              {t('commun.fermer')}
            </button>
          }
        >
          <p>{n > 0 ? t('espace.liensMisAJour', { n }) : t('espace.aucunLienMisAJour')}</p>
          <NotesNonMisesAJour echecs={resultat.echecs} nonAnalysees={resultat.nonAnalysees} />
        </Dialogue>,
      )
    }
    void rechargerArbre()
  }

  const corbeille = (n: Noeud) => {
    const nom = n.type === 'fichier' && estMarkdown(n.chemin) ? sansExtensionMd(n.nom) : n.nom
    setDialogue(
      <DialogueConfirmer
        titre={t('dialogues.mettreCorbeille')}
        bouton={t('dialogues.mettreCorbeille')}
        danger
        onFermer={fermerDialogue}
        onConfirmer={async () => {
          const touche = ouvertRef.current !== null && estDans(ouvertRef.current, n.chemin)
          if (touche) await enregistrerNoteOuverte()
          const dest = await mettreALaCorbeille(n.chemin)
          fermerDialogue()
          if (touche) fermerNote()
          // Le dossier courant (« Dans : … ») ne peut pas rester un dossier parti à la corbeille.
          setDossierSel((s) => (s !== '' && estDans(s, n.chemin) ? parentDe(n.chemin) : s))
          setRecents((r) => r.filter((c) => !estDans(c, n.chemin)))
          void rechargerPrefs()
          setAvis(t('espace.misCorbeille', { nom, dest }))
          void rechargerArbre()
        }}
      >
        <p>{n.type === 'dossier' ? t('espace.dossierVersCorbeille', { nom }) : t('espace.versCorbeille', { nom })}</p>
        <AvertissementLiensCasses chemin={n.chemin} />
        {partageActif && (n.type === 'dossier' || estMarkdown(n.chemin)) && (
          <AvertissementPartages chemin={n.chemin} dossier={n.type === 'dossier'} />
        )}
        <p className="discret">{t('espace.rienSupprime')}</p>
      </DialogueConfirmer>,
    )
  }

  const menu = (n: Noeud) => {
    if (!racine) return
    const favori = prefs.favoris.includes(n.chemin)
    setDialogue(
      <MenuActions
        noeud={n}
        favori={favori}
        ordreManuel={n.type === 'dossier' && (listeOrdre(prefs.ordre, n.chemin)?.length ?? 0) > 0}
        partage={partageActif}
        onFermer={fermerDialogue}
        onChoix={(a: ActionMenu) => {
          if (a === 'favori') {
            fermerDialogue()
            modifierPrefs((p) => ({
              ...p,
              favoris: p.favoris.includes(n.chemin) ? p.favoris.filter((c) => c !== n.chemin) : [...p.favoris, n.chemin],
            }))
            return
          }
          if (a === 'alphabetique') {
            fermerDialogue()
            modifierPrefs((p) => {
              const ordre = { ...p.ordre }
              delete ordre[n.chemin]
              return { ...p, ordre }
            })
            return
          }
          if (a === 'corbeille') {
            corbeille(n)
            return
          }
          if (a === 'partager') {
            setDialogue(<DialoguePartage chemin={n.chemin} onFermer={fermerDialogue} />)
            return
          }
          setDialogue(
            <DialogueDeplacement
              mode={a}
              noeud={n}
              racine={racine}
              avant={enregistrerNoteOuverte}
              onFait={apresDeplacement}
              onFermer={fermerDialogue}
            />,
          )
        }}
      />,
    )
  }

  /** Glisser-déposer dans l'arborescence : même déroulé que « Déplacer », sans choisir le dossier. */
  const deposer = (source: string, dossier: string, position?: Position) => {
    if (!racine || !racineAffichee) return
    const n = trouver(racine, source)
    if (!n) return
    /** Range `nom` à la position voulue dans `dossier` (ordre manuel partagé). */
    const ranger = (nom: string) => {
      if (!position) return
      const affiches = (trouver(racineAffichee, dossier)?.enfants ?? []).map((e) => e.nom)
      const reference = nomDe(position.reference)
      modifierPrefs((p) => ({ ...p, ordre: { ...p.ordre, [dossier]: placer(affiches, nom, reference, position.avant) } }))
    }
    // Même dossier : seulement un changement de place, aucun fichier ne bouge.
    if (dossier === parentDe(source)) {
      ranger(n.nom)
      return
    }
    setDialogue(
      <DialogueDeplacement
        key={`${source}>${dossier}`}
        mode="deplacer"
        noeud={n}
        racine={racine}
        destImmediate={dossier}
        avant={enregistrerNoteOuverte}
        onFait={(de, vers, resultat) => {
          apresDeplacement(de, vers, resultat)
          ranger(nomDe(vers))
        }}
        onFermer={fermerDialogue}
      />,
    )
  }

  const deconnecter = async () => {
    if (!(await quitterNote())) return
    try {
      await seDeconnecter()
      // Ne pas laisser de noms de notes dans ce navigateur après la déconnexion.
      effacerDonneesPersonnelles()
      onDeconnecte()
    } catch (e) {
      setAvis(message(e))
    }
  }

  // Raccourcis clavier globaux. Une référence garde les dernières versions des actions.
  const actions = useRef({ nouvelleNote, nouveauDossier, basculerListe, noteDuJour })
  actions.current = { nouvelleNote, nouveauDossier, basculerListe, noteDuJour }
  useEffect(() => {
    const touche = (e: KeyboardEvent) => {
      if (e.defaultPrevented || e.isComposing) return
      const mod = e.ctrlKey || e.metaKey
      if (mod && !e.altKey && !e.shiftKey && e.key.toLowerCase() === 'k') {
        e.preventDefault()
        if (window.matchMedia(PETIT_ECRAN).matches) setTiroir(false)
        const champ = document.getElementById('champ-recherche')
        if (champ instanceof HTMLInputElement) {
          champ.focus()
          champ.select()
        }
      } else if (mod && !e.altKey && !e.shiftKey && e.key === '\\') {
        e.preventDefault()
        actions.current.basculerListe()
      } else if (e.altKey && !mod && e.code === 'KeyN') {
        // Alt+N (Ctrl+N est réservé par le navigateur à l'ouverture d'une fenêtre).
        e.preventDefault()
        if (document.querySelector('[role="dialog"]')) return
        if (e.shiftKey) actions.current.nouveauDossier()
        else actions.current.nouvelleNote()
      } else if (e.altKey && !mod && !e.shiftKey && e.code === 'KeyJ') {
        // Alt+J : note du jour.
        e.preventDefault()
        if (document.querySelector('[role="dialog"]')) return
        void actions.current.noteDuJour()
      }
    }
    window.addEventListener('keydown', touche)
    return () => window.removeEventListener('keydown', touche)
  }, [])

  const raccourcis = () =>
    setDialogue(
      <Dialogue
        titre={t('menu.raccourcis')}
        onFermer={fermerDialogue}
        actions={
          <button type="button" className="principal" onClick={fermerDialogue}>
            {t('commun.fermer')}
          </button>
        }
      >
        <table className="table-raccourcis">
          <tbody>
            {[
              ['Ctrl + K', t('raccourcis.rechercher')],
              ['Alt + N', t('espace.nouvelleNote')],
              [t('raccourcis.altMajN'), t('espace.nouveauDossier')],
              ['Alt + J', t('raccourcis.noteDuJour')],
              ['Ctrl + \\', t('raccourcis.masquerListe')],
              [t('raccourcis.slash'), t('raccourcis.menuInsertion')],
              ['[[', t('raccourcis.lienNote')],
              [t('raccourcis.ctrlClic'), t('raccourcis.ouvrirLiee')],
              ['Ctrl + B / Ctrl + I', t('raccourcis.grasItalique')],
            ].map(([touche, d]) => (
              <tr key={touche}>
                <th>
                  <kbd>{touche}</kbd>
                </th>
                <td>{d}</td>
              </tr>
            ))}
          </tbody>
        </table>
        <p className="discret">{t('raccourcis.mac')}</p>
      </Dialogue>,
    )

  return (
    <div className="appli" ref={appliRef}>
      <header className="barre">
        <button
          type="button"
          className="icone bouton-tiroir"
          aria-label={listeVisible ? t('espace.masquerListe') : t('espace.afficherListe')}
          title={listeVisible ? t('espace.masquerListe') : t('espace.afficherListe')}
          aria-expanded={listeVisible}
          onClick={basculerListe}
        >
          ☰
        </button>
        <span className="titre">Notes</span>
        <Recherche onOuvrir={(c) => void ouvrir(c)} dossiers={dossiersRecherche} />
        <MenuUtilisateur
          utilisateur={utilisateur}
          onDeconnecter={() => void deconnecter()}
          onRaccourcis={raccourcis}
          onReglages={reglages}
          onPartages={partageActif ? notesPartagees : undefined}
          onConnecteurIA={connecteurActif ? connecteurIA : undefined}
        />
      </header>
      {bandeau}
      <div className="corps">
        <nav className={`lateral${tiroir ? ' ouvert' : ''}${replie ? ' replie' : ''}`} aria-label={t('espace.dossiersEtNotes')}>
          <div className="outils">
            <button type="button" className="secondaire" onClick={nouvelleNote}>
              {t('espace.nouvelleNote')}
            </button>
            <button type="button" className="secondaire" onClick={nouveauDossier}>
              {t('espace.nouveauDossier')}
            </button>
            <button
              type="button"
              className="secondaire"
              onClick={() => void noteDuJour()}
              title={t('espace.aujourdhuiTitre')}
            >
              {t('espace.aujourdhui')}
            </button>
          </div>
          <div className="dossier-courant discret">
            <span>{t('espace.dans', { dossier: libelleDossier(dossierSel) })}</span>
            {dossierSel !== '' && (
              <button type="button" className="lien" onClick={() => setDossierSel('')}>
                {t('espace.choisirRacine')}
              </button>
            )}
          </div>
          {erreurArbre ? (
            <div className="marge">
              <p className="erreur" role="alert">
                {erreurArbre}
              </p>
              <button type="button" className="secondaire" onClick={() => void rechargerArbre()}>
                {t('commun.reessayer')}
              </button>
            </div>
          ) : racineAffichee === null ? (
            <p className="discret marge">{t('commun.chargement')}</p>
          ) : (
            <>
            <SectionRaccourcis
              titre={t('espace.favoris')}
              cle="notes.favorisReplies"
              chemins={prefs.favoris}
              ouvert={ouvert}
              existe={(c) => existants.has(c)}
              onOuvrir={(c) => {
                const n = racine ? trouver(racine, c) : null
                if (n?.type === 'dossier') {
                  setDossierSel(c)
                  setDeplies((d) => new Set([...d, ...ancetres(c), c]))
                } else void ouvrir(c)
              }}
            />
            <SectionRaccourcis
              titre={t('espace.recents')}
              cle="notes.recentsReplies"
              chemins={recents.filter((c) => c !== ouvert).slice(0, 5)}
              ouvert={ouvert}
              existe={(c) => existants.has(c)}
              onOuvrir={(c) => void ouvrir(c)}
            />
            <Arborescence
              racine={racineAffichee}
              deplies={deplies}
              ouvert={ouvert}
              dossierSel={dossierSel}
              onBasculer={basculer}
              onDeplier={(c) => setDeplies((d) => (d.has(c) ? d : new Set([...d, c])))}
              onOuvrir={(c) => void ouvrir(c)}
              onMenu={menu}
              onDeposer={deposer}
            />
            </>
          )}
          <div className="pied-lateral">
            <button
              type="button"
              className="lien"
              onClick={() =>
                setDialogue(
                  <Corbeille
                    onFermer={fermerDialogue}
                    onRestaure={(c) => {
                      setAvis(t('espace.restaure', { nom: estMarkdown(c) ? sansExtensionMd(nomDe(c)) : nomDe(c) }))
                      setDeplies((d) => new Set([...d, ...ancetres(c)]))
                      void rechargerArbre()
                    }}
                  />,
                )
              }
            >
              🗑 {t('espace.corbeille')}
            </button>
            <button type="button" className="lien" onClick={() => etiquettes()}>
              # {t('espace.etiquettes')}
            </button>
            <button type="button" className="lien" onClick={taches}>
              ☑ {t('espace.taches')}
            </button>
          </div>
        </nav>
        {!replie && (
          <div
            className="poignee-lateral"
            role="separator"
            aria-orientation="vertical"
            aria-label={t('espace.largeurListe')}
            aria-valuemin={LARGEUR_MIN}
            aria-valuemax={LARGEUR_MAX}
            aria-valuenow={largeur}
            tabIndex={0}
            title={t('espace.glisserLargeur')}
            onPointerDown={redimensionner}
            onDoubleClick={() => setLargeur(LARGEUR_DEFAUT)}
            onKeyDown={(e) => {
              if (e.key === 'ArrowLeft' || e.key === 'ArrowRight') {
                e.preventDefault()
                setLargeur((l) => bornerLargeur(l + (e.key === 'ArrowLeft' ? -20 : 20)))
              }
            }}
          />
        )}
        {tiroir && <div className="voile" onClick={() => setTiroir(false)} />}
        <main className="zone">
          {ouvert === null ? (
            <div className="accueil">
              <p>{t('espace.accueil')}</p>
              <button
                type="button"
                className={`bouton-tiroir-accueil secondaire${replie ? ' visible' : ''}`}
                onClick={() => {
                  setTiroir(true)
                  setReplie(false)
                }}
              >
                {t('espace.afficherListe')}
              </button>
            </div>
          ) : (
            <VueFichier
              key={ouvert}
              chemin={ouvert}
              focusEditeur={focusNouveau.current === ouvert}
              generation={generation}
              enregistreurRef={enrRef}
              onArbreModifie={() => void rechargerArbre()}
              onAvis={setAvis}
              onOuvrir={(c) => void ouvrir(c)}
              onOuvrirCible={(c, d) => void ouvrirCible(c, d)}
              fichiers={() => fichiersRef.current}
              infos={infos}
              onEtiquette={(nom) => etiquettes(nom)}
              onFermer={() => {
                const p = precedentRef.current
                if (p !== null && p !== ouvert) void ouvrir(p)
                else void quitterNote().then((ok) => ok && fermerNote())
              }}
            />
          )}
          {ouvert !== null && estMarkdown(ouvert) && (
            <LiensEntrants chemin={ouvert} generation={tourArbre + generation} onOuvrir={(c) => void ouvrir(c)} />
          )}
        </main>
      </div>
      {dialogue}
      {avis && (
        <div className="avis" role="status">
          {avis}
        </div>
      )}
    </div>
  )
}
