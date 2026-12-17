// Accès à l'API du serveur de notes (contrat : docs/plan-etape-2.md).
import { langueCourante, t } from './i18n'

export interface EtatSession {
  connecte: boolean
  utilisateur?: string
  totp: boolean
  /**
   * Clés d'accès utilisables avec l'adresse du serveur : l'écran de connexion
   * propose le bouton si le navigateur les prend en charge. Ne dit pas s'il
   * existe des clés enregistrées (rien n'est révélé à un visiteur anonyme).
   */
  clesAcces?: boolean
  /** Première installation : aucun compte n'existe encore (écran « Créer votre compte »). */
  installation?: boolean
  /**
   * Compte créé depuis l'interface (compte.json) : mot de passe modifiable,
   * « Mot de passe oublié ? » proposé. Faux : compte défini par la configuration.
   */
  compteModifiable?: boolean
}

/** Méthode d'une connexion réussie. */
export type MethodeConnexion = 'mot-de-passe' | 'mot-de-passe+code' | 'cle-acces' | 'recuperation' | ''

/** Une connexion réussie (historique). Système, navigateur et IP : "" si inconnus. */
export interface Connexion {
  date: string
  systeme: string
  navigateur: string
  /** Adresse masquée (203.0.113.x, 2001:db8:1::/48). */
  ip: string
  methode: MethodeConnexion
}

/** Tentatives échouées depuis la dernière connexion réussie. */
export interface Echecs {
  nombre: number
  dernier?: string
  ip?: string
}

/** Réponse d'une connexion réussie : de quoi afficher le bandeau. */
export interface ResultatConnexion extends EtatSession {
  precedente?: Connexion | null
  echecs?: Echecs | null
  /** Nouvelle clé de récupération (installation, récupération par clé) : affichée une seule fois. */
  cleRecuperation?: string
}

export class ErreurApi extends Error {
  constructor(
    message: string,
    readonly statut: number,
    /** Corps JSON de la réponse d'erreur, s'il y en a un. */
    readonly donnees: unknown = null,
  ) {
    super(message)
    this.name = 'ErreurApi'
  }
}

/** Conflit d'écriture : le fichier a changé sur le disque depuis son chargement. */
export class ErreurConflit extends ErreurApi {
  constructor(
    message: string,
    readonly versionActuelle: string,
    donnees: unknown = null,
  ) {
    super(message, 409, donnees)
    this.name = 'ErreurConflit'
  }
}

/**
 * Code d'erreur du serveur : mot de passe redemandé exact, mais code de double
 * authentification déjà utilisé (par exemple pour la connexion qui vient
 * d'avoir lieu) : il faut attendre le code suivant.
 */
export const CODE_DEJA_UTILISE = 'code-deja-utilise'

/** Message lisible d'une erreur (codes d'erreur connus traduits dans la langue choisie). */
export function messageErreur(e: unknown): string {
  if (e instanceof ErreurApi && e.donnees && typeof e.donnees === 'object' && (e.donnees as Record<string, unknown>).code === CODE_DEJA_UTILISE) {
    return t('connecteur.codeDejaUtilise')
  }
  return e instanceof Error ? e.message : String(e)
}

// Fonction appelée quand une requête reçoit 401 (session expirée).
let surSessionExpiree: (() => void) | null = null

/** Enregistre la fonction à appeler quand la session a expiré (réponse 401). */
export function definirSurSessionExpiree(f: (() => void) | null) {
  surSessionExpiree = f
}

// Abonnés prévenus après une reconnexion (session expirée puis rétablie) :
// les vues restées sur « Connexion requise » réessaient d'elles-mêmes.
const abonnesReconnexion = new Set<() => void>()

/** S'abonne aux reconnexions ; renvoie la fonction de désabonnement. */
export function surReconnexion(f: () => void): () => void {
  abonnesReconnexion.add(f)
  return () => abonnesReconnexion.delete(f)
}

/** À appeler quand la connexion a été rétablie après une expiration. */
export function signalerReconnexion() {
  for (const f of [...abonnesReconnexion]) {
    try {
      f()
    } catch {
      // Un abonné en échec n'empêche pas les autres.
    }
  }
}

// Routes pour lesquelles un 401 n'est pas une expiration de session.
const ROUTES_CONNEXION = new Set([
  '/api/connexion',
  '/api/session',
  '/api/deconnexion',
  '/api/connexion/cle-acces/debut',
  '/api/connexion/cle-acces/fin',
  '/api/installation',
  '/api/recuperation/cle',
  '/api/recuperation/email',
  '/api/recuperation/lien',
])

/** Envoie une requête JSON et renvoie la réponse décodée, ou lève une ErreurApi lisible. */
export async function appeler<T>(
  chemin: string,
  options: { methode?: string; corps?: unknown; signal?: AbortSignal } = {},
  f: typeof fetch = fetch,
): Promise<T> {
  let rep: Response
  try {
    rep = await f(chemin, {
      method: options.methode ?? 'GET',
      credentials: 'same-origin',
      // X-Langue : langue des messages d'erreur renvoyés par le serveur.
      headers:
        options.corps === undefined
          ? { 'X-Langue': langueCourante() }
          : { 'Content-Type': 'application/json', 'X-Langue': langueCourante() },
      body: options.corps === undefined ? undefined : JSON.stringify(options.corps),
      signal: options.signal,
    })
  } catch (e) {
    // Requête annulée volontairement : l'erreur d'annulation est transmise telle quelle.
    if (options.signal?.aborted) throw e
    throw new ErreurApi(t('commun.serveurInjoignable'), 0)
  }
  let donnees: unknown = null
  try {
    donnees = await rep.json()
  } catch {
    // Réponse non JSON (ex. page d'erreur du proxy).
  }
  if (!rep.ok) {
    const objet = donnees && typeof donnees === 'object' ? (donnees as Record<string, unknown>) : null
    const message = typeof objet?.erreur === 'string' ? objet.erreur : t('commun.erreurStatut', { statut: String(rep.status) })
    if (rep.status === 401 && !ROUTES_CONNEXION.has(chemin.split('?')[0] ?? '') && !chemin.startsWith('/api/public/')) {
      surSessionExpiree?.()
    }
    if (rep.status === 409 && objet?.conflit === true) {
      throw new ErreurConflit(message, typeof objet.versionActuelle === 'string' ? objet.versionActuelle : '', donnees)
    }
    throw new ErreurApi(message, rep.status, donnees)
  }
  return donnees as T
}

const avecParametres = (route: string, p: Record<string, string>) => `${route}?${new URLSearchParams(p).toString()}`

// --- Session -----------------------------------------------------------------

export const lireSession = (f?: typeof fetch) => appeler<EtatSession>('/api/session', {}, f)

export const seConnecter = (identifiant: string, motDePasse: string, code: string) =>
  appeler<ResultatConnexion>('/api/connexion', { methode: 'POST', corps: { identifiant, motDePasse, code } })

export const seDeconnecter = () => appeler<EtatSession>('/api/deconnexion', { methode: 'POST' })

// --- Compte : installation, mot de passe, récupération ---------------------------

/** Première installation : crée le compte avec le code affiché dans le journal, puis connecte. */
export const installer = (code: string, identifiant: string, motDePasse: string) =>
  appeler<ResultatConnexion>('/api/installation', { methode: 'POST', corps: { code, identifiant, motDePasse } })

/** Mot de passe oublié : clé de récupération + nouveau mot de passe ; une nouvelle clé est renvoyée. */
export const recupererParCle = (cle: string, nouveau: string) =>
  appeler<ResultatConnexion>('/api/recuperation/cle', { methode: 'POST', corps: { cle, nouveau } })

/** Mot de passe oublié : demande un lien par e-mail (même réponse que l'e-mail soit configuré ou non). */
export const demanderLienRecuperation = () => appeler<{ ok: boolean }>('/api/recuperation/email', { methode: 'POST', corps: {} })

/** Lien reçu par e-mail : nouveau mot de passe. */
export const recupererParLien = (jeton: string, nouveau: string) =>
  appeler<ResultatConnexion>('/api/recuperation/lien', { methode: 'POST', corps: { jeton, nouveau } })

/** Envoi d'e-mails : source « variables » (lecture seule), « interface », ou "" (aucun). */
export interface ConfigEmail {
  source: '' | 'variables' | 'interface'
  serveur?: string
  port?: number
  securite?: 'tls' | 'starttls' | 'aucune'
  utilisateur?: string
  motDePasseDefini?: boolean
  expediteur?: string
  adresse?: string
}

export interface EtatCompte {
  /** Compte créé depuis l'interface (sinon : défini par la configuration du serveur). */
  modifiable: boolean
  totp: boolean
  recuperation?: { creee: string } | null
  email?: ConfigEmail
}

export const lireCompte = (f?: typeof fetch) => appeler<EtatCompte>('/api/compte', {}, f)

export const changerMotDePasse = (ancien: string, code: string, nouveau: string) =>
  appeler<{ ok: boolean; autresDeconnectes: number }>('/api/compte/mot-de-passe', { methode: 'POST', corps: { ancien, code, nouveau } })

export const regenererCleRecuperation = (motDePasse: string, code: string) =>
  appeler<{ cle: string }>('/api/compte/cle-recuperation', { methode: 'POST', corps: { motDePasse, code } })

/** Réglage de l'envoi d'e-mails (mot de passe du compte redemandé). */
export interface DemandeEmail {
  motDePasse: string
  code: string
  desactiver?: boolean
  serveur?: string
  port?: number
  securite?: string
  utilisateur?: string
  /** Mot de passe SMTP ; ignoré si motDePasseSmtpInchange. */
  motDePasseSmtp?: string
  motDePasseSmtpInchange?: boolean
  expediteur?: string
  adresse?: string
}

export const configurerEmail = (d: DemandeEmail) => appeler<{ ok: boolean }>('/api/compte/email', { methode: 'POST', corps: d })

export const testerEmail = () => appeler<{ ok: boolean; adresse: string }>('/api/compte/email/test', { methode: 'POST', corps: {} })

// --- Fichiers ----------------------------------------------------------------

export interface Noeud {
  nom: string
  chemin: string
  type: 'dossier' | 'fichier'
  enfants?: Noeud[]
}

export interface Fichier {
  chemin: string
  contenu: string
  version: string
  modifiable: boolean
}

export interface FichierModifie {
  chemin: string
  liens: number
}

export interface ResultatRecherche {
  chemin: string
  nom: string
  extraits: { ligne: number; texte: string }[]
  /** Date de modification (RFC 3339) ; "" si inconnue. */
  modifie: string
}

export const lireArbre = (f?: typeof fetch) =>
  appeler<{ racine: Noeud }>('/api/arbre', {}, f).then((r) => {
    if (!r || typeof r !== 'object' || !r.racine) throw new ErreurApi(t('commun.reponseInattendue'), 0)
    return r.racine
  })

export const lireFichier = (chemin: string, f?: typeof fetch) =>
  appeler<Fichier>(avecParametres('/api/fichier', { chemin }), {}, f)

/**
 * Écrit un fichier. `versionAttendue` = version chargée, ou "" pour une création.
 * Renvoie la nouvelle version. Lève ErreurConflit si le fichier a changé ailleurs.
 */
export const ecrireFichier = (chemin: string, contenu: string, versionAttendue: string, f?: typeof fetch) =>
  appeler<{ version: string }>('/api/fichier', { methode: 'PUT', corps: { chemin, contenu, versionAttendue } }, f).then(
    (r) => {
      noterModification(chemin, r.version)
      return r.version
    },
  )

export const creerDossier = (chemin: string, f?: typeof fetch) =>
  appeler<{ chemin: string }>('/api/dossier', { methode: 'POST', corps: { chemin } }, f).then((r) => r.chemin)

/** Effet (prévu en simulation, ou réel) d'un déplacement. */
export interface ResultatDeplacement {
  /** Notes dont les liens sont (ou seraient) mis à jour. */
  fichiersModifies: FichierModifie[]
  /** Notes ayant des liens concernés mais laissées intactes (mise à jour incertaine ou impossible). */
  echecs: string[]
  /** Notes non analysées (plus de 10 Mio, non UTF-8, illisibles) : leurs liens ne sont pas mis à jour. */
  nonAnalysees: string[]
}

export const deplacer = (
  p: { de: string; vers: string; majLiens: boolean; simulation: boolean },
  f?: typeof fetch,
): Promise<ResultatDeplacement> =>
  appeler<{
    fichiersModifies?: FichierModifie[] | null
    echecs?: string[] | null
    nonAnalysees?: string[] | null
  }>('/api/deplacer', { methode: 'POST', corps: p }, f).then((r) => ({
    fichiersModifies: r.fichiersModifies ?? [],
    echecs: r.echecs ?? [],
    nonAnalysees: r.nonAnalysees ?? [],
  }))

/** Met à la corbeille ; renvoie le chemin dans `.trash`. */
export const mettreALaCorbeille = (chemin: string, f?: typeof fetch) =>
  appeler<{ chemin: string }>('/api/corbeille', { methode: 'POST', corps: { chemin } }, f).then((r) => r.chemin)

/**
 * Recherche ; `signal` permet d'annuler une recherche devenue inutile.
 * `parametres` : dossier, etiquette, tri (voir rechercheFiltres.ts) ; q peut
 * être vide si une étiquette est donnée.
 */
export const rechercher = (
  q: string,
  f?: typeof fetch,
  signal?: AbortSignal,
  parametres: Record<string, string> = { q },
) =>
  appeler<{ resultats: ResultatRecherche[] | null }>(avecParametres('/api/recherche', { ...parametres, q }), { signal }, f).then(
    (r) =>
      (r.resultats ?? []).map((x) => ({
        ...x,
        extraits: x.extraits ?? [],
        modifie: typeof x.modifie === 'string' ? x.modifie : '',
      })),
  )

export const resoudreLien = (cible: string, depuis: string, f?: typeof fetch) =>
  appeler<{ chemin: string | null }>(avecParametres('/api/liens/resoudre', { cible, depuis }), {}, f).then(
    (r) => r.chemin,
  )

// Version des fichiers modifiés depuis cette page (diagramme enregistré, image
// envoyée…) : ajoutée à leur adresse brute (« &v= »). Sans elle, le navigateur
// réafficherait l'image déjà décodée pour la même adresse (ancien diagramme
// après « Fermer »). Le serveur ignore ce paramètre.
const versionsBrut = new Map<string, string>()

/** Note qu'un fichier a changé (nouvelle version, ou date si inconnue) : son adresse brute change. */
export function noterModification(chemin: string, version = '') {
  if (versionsBrut.size > 2000) versionsBrut.clear()
  versionsBrut.set(chemin, (version || Date.now().toString(36)).slice(0, 16))
}

/** Adresse des octets bruts d'un fichier (aperçu d'image, ouverture d'un PDF…). */
export const urlBrut = (chemin: string) => {
  const v = versionsBrut.get(chemin)
  return avecParametres('/api/brut', v ? { chemin, v } : { chemin })
}

/** Résout plusieurs cibles de liens d'un coup ; renvoie cible → chemin (ou null si introuvable). */
export async function resoudreLiens(
  cibles: string[],
  depuis: string,
  f?: typeof fetch,
): Promise<Map<string, string | null>> {
  const uniques = [...new Set(cibles)]
  const res = new Map<string, string | null>()
  if (uniques.length === 0) return res
  if (uniques.length === 1) {
    const c = uniques[0] as string
    res.set(c, await resoudreLien(c, depuis, f))
    return res
  }
  // Par paquets, pour ne pas produire une adresse démesurée.
  for (let i = 0; i < uniques.length; i += 50) {
    const lot = uniques.slice(i, i + 50)
    const p = new URLSearchParams({ depuis })
    for (const c of lot) p.append('cible', c)
    const r = await appeler<{ resultats?: Record<string, string | null> | null }>(
      `/api/liens/resoudre?${p.toString()}`,
      {},
      f,
    )
    for (const c of lot) {
      const v = r.resultats?.[c]
      res.set(c, typeof v === 'string' ? v : null)
    }
  }
  return res
}

/** Liste plate de tous les fichiers (pour la complétion des liens), triée pour l'affichage. */
export const listerFichiers = (f?: typeof fetch) =>
  appeler<{ fichiers: string[] | null }>('/api/fichiers', {}, f).then((r) =>
    (r.fichiers ?? []).filter((x) => typeof x === 'string').sort((a, b) => a.localeCompare(b, 'fr')),
  )

export interface Infos {
  televersementMaxMo?: number
  dossierPiecesJointes?: string
  /** Partage de notes activé sur le serveur (absent = non). */
  partage?: boolean
  /** Connecteur IA (serveur MCP) activé sur le serveur (absent = non). */
  connecteurIA?: boolean
  /** Version de l'éditeur draw.io servi par le serveur ("" ou absent : non installé). */
  drawio?: string
}

export const lireInfos = (f?: typeof fetch) => appeler<Infos>('/api/infos', {}, f)

/**
 * Téléverse un fichier (octets bruts). `dossier` absent = dossier des pièces
 * jointes du serveur. Renvoie le chemin réellement créé (suffixe « (2) »… si le nom était pris).
 */
export async function televerser(
  contenu: Blob,
  nom: string,
  dossier?: string,
  f: typeof fetch = fetch,
): Promise<string> {
  const entetes: Record<string, string> = {
    'X-Nom-Fichier': encodeURIComponent(nom),
    'Content-Type': contenu.type || 'application/octet-stream',
    'X-Langue': langueCourante(),
  }
  if (dossier !== undefined) entetes['X-Dossier'] = encodeURIComponent(dossier)
  let rep: Response
  try {
    rep = await f('/api/televerser', { method: 'POST', credentials: 'same-origin', headers: entetes, body: contenu })
  } catch {
    throw new ErreurApi(t('commun.serveurInjoignable'), 0)
  }
  let donnees: unknown = null
  try {
    donnees = await rep.json()
  } catch {
    // Réponse non JSON.
  }
  const objet = donnees && typeof donnees === 'object' ? (donnees as Record<string, unknown>) : null
  if (!rep.ok) {
    if (rep.status === 401) surSessionExpiree?.()
    let message = typeof objet?.erreur === 'string' ? objet.erreur : t('commun.erreurStatut', { statut: String(rep.status) })
    if (rep.status === 413 && typeof objet?.erreur !== 'string') message = t('commun.fichierTropVolumineux')
    throw new ErreurApi(message, rep.status, donnees)
  }
  if (typeof objet?.chemin !== 'string') throw new ErreurApi(t('commun.reponseInattendue'), 0)
  noterModification(objet.chemin)
  return objet.chemin
}

// --- Liens entrants, corbeille, préférences ------------------------------------

export interface LienEntrant {
  chemin: string
  liens: number
}

/** Notes qui contiennent un lien ou une intégration vers `chemin`. */
export const lireLiensEntrants = (chemin: string, f?: typeof fetch) =>
  appeler<LienEntrant[] | null>(avecParametres('/api/liens/entrants', { chemin }), {}, f).then((r) => r ?? [])

export interface ElementCorbeille {
  /** Chemin dans la corbeille (commence par « .trash/ »). */
  chemin: string
  /** Chemin d'origine, où l'élément sera restauré. */
  origine: string
  type: 'fichier' | 'dossier'
  taille: number
  modifie: string
  /** Date de mise à la corbeille, si le serveur l'a notée. */
  supprime?: string
  /** Dossier listé en entier : nombre de ses fichiers. */
  contenu?: number
}

export const listerCorbeille = (f?: typeof fetch) =>
  appeler<ElementCorbeille[] | null>('/api/corbeille', {}, f).then((r) => r ?? [])

/** Restaure un élément de la corbeille ; renvoie le chemin restauré. */
export const restaurer = (chemin: string, f?: typeof fetch) =>
  appeler<{ chemin: string }>('/api/corbeille/restaurer', { methode: 'POST', corps: { chemin } }, f).then((r) => {
    noterModification(r.chemin)
    return r.chemin
  })

export interface ReglagesJournal {
  /** Dossier des notes du jour ("" = valeur par défaut « Journal »). */
  dossier: string
  /** Modèle des notes du jour (chemin d'une note .md), facultatif. */
  modele?: string
}

export interface Preferences {
  /** Ordre manuel par dossier (clé "" = racine) : noms des éléments, dans l'ordre voulu. */
  ordre: Record<string, string[]>
  favoris: string[]
  journal?: ReglagesJournal
  modeles?: { dossier: string }
}

export interface PreferencesVersionnees {
  preferences: Preferences
  version: string
}

const chaine = (v: unknown) => (typeof v === 'string' ? v : '')

/** Préférences reçues du serveur, champs vérifiés (les champs absents restent absents). */
export function preferencesSures(p: Partial<Preferences> | null | undefined): Preferences {
  const res: Preferences = {
    ordre: p?.ordre && typeof p.ordre === 'object' ? p.ordre : {},
    favoris: Array.isArray(p?.favoris) ? p.favoris : [],
  }
  const j = p?.journal as Partial<ReglagesJournal> | null | undefined
  if (j && typeof j === 'object') {
    res.journal = { dossier: chaine(j.dossier) }
    if (typeof j.modele === 'string') res.journal.modele = j.modele
  }
  const m = p?.modeles as { dossier?: unknown } | null | undefined
  if (m && typeof m === 'object') res.modeles = { dossier: chaine(m.dossier) }
  return res
}

export const lirePreferences = (f?: typeof fetch) =>
  appeler<{ preferences: Partial<Preferences> | null; version: string }>('/api/preferences', {}, f).then((r) => ({
    preferences: preferencesSures(r.preferences),
    version: r.version ?? '',
  }))

/** Enregistre ; en cas de conflit (autre appareil), l'erreur 409 porte le contenu actuel dans `donnees`. */
export const ecrirePreferences = (preferences: Preferences, version: string, f?: typeof fetch) =>
  appeler<{ version: string }>('/api/preferences', { methode: 'PUT', corps: { preferences, version } }, f).then(
    (r) => r.version,
  )

// --- Erreur 409 sans « conflit: true » (ex. case à cocher) ------------------------------

/** Transforme toute réponse 409 en ErreurConflit (même sans le champ « conflit »). */
function conflit409(e: unknown): never {
  if (e instanceof ErreurApi && e.statut === 409 && !(e instanceof ErreurConflit)) {
    const d = e.donnees && typeof e.donnees === 'object' ? (e.donnees as Record<string, unknown>) : null
    throw new ErreurConflit(e.message, typeof d?.versionActuelle === 'string' ? d.versionActuelle : '', e.donnees)
  }
  throw e
}

// --- Historique des versions ------------------------------------------------------------

export interface VersionHistorique {
  /** Identifiant « AAAAMMJJ-HHMMSS-nnn » (heure UTC). */
  id: string
  /** Date RFC 3339. */
  date: string
  /** Taille en octets. */
  taille: number
}

/** Versions conservées d'une note, la plus récente d'abord. */
export const listerVersions = (chemin: string, f?: typeof fetch) =>
  appeler<{ versions: VersionHistorique[] | null }>(avecParametres('/api/historique', { chemin }), {}, f).then((r) =>
    (r.versions ?? []).filter((v) => v && typeof v.id === 'string'),
  )

export const lireVersion = (chemin: string, id: string, f?: typeof fetch) =>
  appeler<{ contenu: string }>(avecParametres('/api/historique/version', { chemin, id }), {}, f).then((r) =>
    typeof r.contenu === 'string' ? r.contenu : '',
  )

/** Restaure une version ; lève ErreurConflit si la note a changé depuis `versionAttendue`. */
export const restaurerVersion = (chemin: string, id: string, versionAttendue: string, f?: typeof fetch) =>
  appeler<{ version: string }>(
    '/api/historique/restaurer',
    { methode: 'POST', corps: { chemin, id, versionAttendue } },
    f,
  )
    .then((r) => {
      noterModification(chemin, r.version)
      return r.version
    })
    .catch(conflit409)

// --- Cases à cocher ----------------------------------------------------------------------

/**
 * Coche ou décoche la case de la ligne `ligne` (1 = première ligne du fichier).
 * `attendu` = texte exact de la ligne, sans fin de ligne. Lève ErreurConflit si la note a changé.
 */
export const cocherCase = (chemin: string, ligne: number, attendu: string, cochee: boolean, f?: typeof fetch) =>
  appeler<{ version: string }>('/api/fichier/case', { methode: 'POST', corps: { chemin, ligne, attendu, cochee } }, f)
    .then((r) => r.version)
    .catch(conflit409)

// --- Étiquettes et tâches ----------------------------------------------------------------

export interface Etiquette {
  nom: string
  nombre: number
}

export const listerEtiquettes = (f?: typeof fetch) =>
  appeler<{ etiquettes: Etiquette[] | null }>('/api/etiquettes', {}, f).then((r) => r.etiquettes ?? [])

export const notesEtiquette = (nom: string, f?: typeof fetch) =>
  appeler<{ notes: { chemin: string; nom: string }[] | null }>(avecParametres('/api/etiquettes/notes', { nom }), {}, f).then(
    (r) => r.notes ?? [],
  )

export interface Tache {
  chemin: string
  /** 1 = première ligne du fichier. */
  ligne: number
  /** Ligne complète, sans fin de ligne. */
  texte: string
  cochee: boolean
}

export const listerTaches = (f?: typeof fetch) =>
  appeler<{ taches: Tache[] | null; tronque?: boolean }>('/api/taches', {}, f).then((r) => ({
    taches: r.taches ?? [],
    tronque: r.tronque === true,
  }))

// --- Partage en lecture seule --------------------------------------------------------------

export interface Partage {
  id: string
  chemin: string
  cree: string
  /** Date d'expiration RFC 3339, ou null (illimité). */
  expire: string | null
  /**
   * actif : le lien fonctionne ; invalide : créé avec une autre clé de signature
   * (ne fonctionne plus) ; inconnu : créé par une version antérieure, non vérifiable ;
   * suspendu : la note est à la corbeille (le lien reviendra si elle est restaurée) ;
   * a-confirmer : la note a été remplacée hors de l'application (éditeur externe) :
   * le lien ne fonctionne pas tant que le partage n'est pas réactivé.
   */
  statut: 'actif' | 'invalide' | 'inconnu' | 'suspendu' | 'a-confirmer'
}

const STATUTS_PARTAGE: readonly string[] = ['invalide', 'inconnu', 'suspendu', 'a-confirmer']

export type DureePartage = '1j' | '7j' | '30j' | 'illimite'

export const listerPartages = (f?: typeof fetch) =>
  appeler<{ partages: (Omit<Partage, 'statut'> & { statut?: string })[] | null }>('/api/partages', {}, f).then((r) =>
    (r.partages ?? []).map((p): Partage => ({
      ...p,
      statut: p.statut !== undefined && STATUTS_PARTAGE.includes(p.statut) ? (p.statut as Partage['statut']) : 'actif',
    })),
  )

/** Supprime les partages créés avec une autre clé de signature ; renvoie leur nombre. */
export const supprimerPartagesInvalides = (f?: typeof fetch) =>
  appeler<{ supprimes: number }>('/api/partages/supprimer-invalides', { methode: 'POST' }, f).then((r) => r.supprimes)

/** Crée un lien de partage ; l'adresse complète n'est connue qu'à ce moment-là. */
export const creerPartage = (chemin: string, duree: DureePartage, f?: typeof fetch) =>
  appeler<{ id: string; url: string }>('/api/partages', { methode: 'POST', corps: { chemin, duree } }, f)

export const supprimerPartage = (id: string, f?: typeof fetch) =>
  appeler<unknown>('/api/partages/supprimer', { methode: 'POST', corps: { id } }, f).then(() => undefined)

/** Réactive un partage « à confirmer » : le lien montrera la note dans son état actuel. */
export const reactiverPartage = (id: string, f?: typeof fetch) =>
  appeler<unknown>('/api/partages/reactiver', { methode: 'POST', corps: { id } }, f).then(() => undefined)

/** Note partagée, lue sans session (page publique). */
export const lirePublic = (jeton: string, f?: typeof fetch) =>
  appeler<{ nom: string; contenu: string }>(`/api/public/${encodeURIComponent(jeton)}`, {}, f).then((r) => ({
    nom: typeof r.nom === 'string' ? r.nom : '',
    contenu: typeof r.contenu === 'string' ? r.contenu : '',
  }))

/** Adresse d'une pièce jointe (image, PDF) d'une note partagée. */
export const urlBrutPublic = (jeton: string, chemin: string) =>
  avecParametres(`/api/public/${encodeURIComponent(jeton)}/brut`, { chemin })

// --- Connecteur IA (clés d'accès pour un assistant IA externe) ------------------------

export type DroitsConnecteur = 'lecture' | 'ecriture'

export interface Connecteur {
  id: string
  nom: string
  droits: DroitsConnecteur
  /** Date de création (RFC 3339). */
  cree: string
  /** Dernière utilisation (RFC 3339, précision 10 min) ; null si jamais utilisée. */
  derniereUtilisation: string | null
  /** Clé en écriture : modifications limitées à ce dossier (absent = partout). */
  dossier?: string
  /**
   * actif ; invalide : créée avec une autre clé de signature (NOTES_CLE_SECRETE, mot de
   * passe ou TOTP changés) : elle ne fonctionne plus ; inconnu : créée par une version
   * antérieure, validité non vérifiable.
   */
  statut?: 'actif' | 'invalide' | 'inconnu'
}

export interface DemandeConnecteur {
  nom: string
  droits: DroitsConnecteur
  /** Facultatif, clé en écriture seulement. */
  dossier?: string
  /** Mot de passe du compte, redemandé pour créer une clé. */
  motDePasse: string
  /** Code TOTP, si la double authentification est activée. */
  code?: string
}

export const listerConnecteurs = (f?: typeof fetch) =>
  appeler<{ connecteurs: (Omit<Connecteur, 'statut'> & { statut?: string })[] | null }>('/api/connecteurs', {}, f).then((r) =>
    (r.connecteurs ?? []).map(
      (c): Connecteur => ({ ...c, statut: c.statut === 'invalide' || c.statut === 'inconnu' ? c.statut : 'actif' }),
    ),
  )

/**
 * Crée une clé (mot de passe, et code TOTP s'il est actif, redemandés) ; la clé n'est connue qu'à ce
 * moment-là. `url` : adresse du serveur MCP (sans la clé). Mot de passe ou code faux : ErreurApi 403.
 */
export const creerConnecteur = (d: DemandeConnecteur, f?: typeof fetch) =>
  appeler<{ id: string; cle: string; url: string }>('/api/connecteurs', { methode: 'POST', corps: d }, f)

export const supprimerConnecteur = (id: string, f?: typeof fetch) =>
  appeler<unknown>('/api/connecteurs/supprimer', { methode: 'POST', corps: { id } }, f).then(() => undefined)

// --- Sécurité : appareils connectés, historique, clés d'accès --------------------------

export interface SessionActive {
  /** Identifiant public (sans lien avec le cookie de session). */
  id: string
  systeme: string
  navigateur: string
  ip: string
  creee: string
  derniereActivite: string
  courante: boolean
}

/** Politique des sessions (réglée par variables d'environnement, lecture seule). */
export interface PolitiqueSessions {
  dureeMaxSecondes: number
  /** 0 : pas de déconnexion pour inactivité. */
  inactiviteSecondes: number
}

export const listerSessions = (f?: typeof fetch) =>
  appeler<{ sessions: SessionActive[] | null; politique: PolitiqueSessions }>('/api/sessions', {}, f).then((r) => ({
    sessions: r.sessions ?? [],
    politique: r.politique,
  }))

export const supprimerSession = (id: string, f?: typeof fetch) =>
  appeler<{ ok: boolean; courante: boolean }>('/api/sessions/supprimer', { methode: 'POST', corps: { id } }, f)

export const supprimerAutresSessions = (f?: typeof fetch) =>
  appeler<{ supprimees: number }>('/api/sessions/supprimer-autres', { methode: 'POST' }, f).then((r) => r.supprimees)

export const listerConnexions = (f?: typeof fetch) =>
  appeler<{ connexions: Connexion[] | null; echecs: Echecs }>('/api/connexions', {}, f).then((r) => ({
    connexions: r.connexions ?? [],
    echecs: r.echecs,
  }))

export interface CleAcces {
  id: string
  nom: string
  creee: string
  derniereUtilisation?: string
  /** Copiable entre appareils (trousseau iCloud, gestionnaire Google…). */
  synchronisee: boolean
  /** Compteur de signatures en régression déjà constaté (copie possible). */
  alerte: boolean
}

/** Options WebAuthn reçues du serveur (JSON, octets en base64url). */
export interface DebutCeremonie {
  ceremonie: string
  options: { publicKey: Record<string, unknown>; mediation?: string }
}

export const listerClesAcces = (f?: typeof fetch) =>
  appeler<{ disponible: boolean; cles: CleAcces[] | null }>('/api/cles-acces', {}, f).then((r) => ({
    disponible: r.disponible,
    cles: r.cles ?? [],
  }))

export const debutEnregistrementCle = (motDePasse: string, code: string, f?: typeof fetch) =>
  appeler<DebutCeremonie>(
    '/api/cles-acces/enregistrement/debut',
    { methode: 'POST', corps: code === '' ? { motDePasse } : { motDePasse, code } },
    f,
  )

export const finEnregistrementCle = (ceremonie: string, nom: string, reponse: unknown, f?: typeof fetch) =>
  appeler<{ cle: CleAcces }>('/api/cles-acces/enregistrement/fin', { methode: 'POST', corps: { ceremonie, nom, reponse } }, f)

export const renommerCleAcces = (id: string, nom: string, f?: typeof fetch) =>
  appeler<unknown>('/api/cles-acces/renommer', { methode: 'POST', corps: { id, nom } }, f).then(() => undefined)

export const supprimerCleAcces = (id: string, f?: typeof fetch) =>
  appeler<unknown>('/api/cles-acces/supprimer', { methode: 'POST', corps: { id } }, f).then(() => undefined)

export const debutConnexionCle = (f?: typeof fetch) =>
  appeler<DebutCeremonie>('/api/connexion/cle-acces/debut', { methode: 'POST' }, f)

export const finConnexionCle = (ceremonie: string, reponse: unknown, f?: typeof fetch) =>
  appeler<ResultatConnexion>('/api/connexion/cle-acces/fin', { methode: 'POST', corps: { ceremonie, reponse } }, f)
