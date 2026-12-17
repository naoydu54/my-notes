import { formaterDate, localeIntl, t, type Cle, type Langue } from './i18n'

// Logique pure des filtres de recherche (dossier, étiquette, tri).

export type TriRecherche = 'pertinence' | 'date' | 'nom'

export interface FiltresRecherche {
  /** Dossier (et ses sous-dossiers) ; "" = partout. */
  dossier: string
  /** Étiquette, sans « # » ; "" = aucune. */
  etiquette: string
  tri: TriRecherche
}

export const FILTRES_VIDES: FiltresRecherche = { dossier: '', etiquette: '', tri: 'pertinence' }

/** Clés des libellés des tris (options du menu). */
export const LIBELLES_TRI: Record<TriRecherche, Cle> = {
  pertinence: 'recherche.triPertinence',
  date: 'recherche.triDate',
  nom: 'recherche.triNom',
}

/** Clés des libellés des tris dans la puce du filtre actif. */
const PUCES_TRI: Record<TriRecherche, Cle> = {
  pertinence: 'recherche.puceTriPertinence',
  date: 'recherche.puceTriDate',
  nom: 'recherche.puceTriNom',
}

export const estTri = (v: string): v is TriRecherche => v === 'pertinence' || v === 'date' || v === 'nom'

/** Paramètres de GET /api/recherche (les filtres par défaut sont omis). */
export function parametresRecherche(q: string, f: FiltresRecherche): Record<string, string> {
  const p: Record<string, string> = { q: q.trim() }
  if (f.dossier !== '') p.dossier = f.dossier
  if (f.etiquette !== '') p.etiquette = f.etiquette
  if (f.tri !== 'pertinence') p.tri = f.tri
  return p
}

/** Une recherche peut-elle partir ? Au moins 2 caractères, ou texte vide avec une étiquette choisie. */
export function rechercheLancable(q: string, f: FiltresRecherche): boolean {
  const t = q.trim()
  return t.length >= 2 || (t === '' && f.etiquette !== '')
}

export type CleFiltre = 'dossier' | 'etiquette' | 'tri'

/** Filtres actifs à afficher (chacun effaçable). */
export function filtresActifs(f: FiltresRecherche): { cle: CleFiltre; libelle: string }[] {
  const res: { cle: CleFiltre; libelle: string }[] = []
  if (f.dossier !== '') res.push({ cle: 'dossier', libelle: t('espace.dans', { dossier: f.dossier }) })
  if (f.etiquette !== '') res.push({ cle: 'etiquette', libelle: `#${f.etiquette}` })
  if (f.tri !== 'pertinence') res.push({ cle: 'tri', libelle: t(PUCES_TRI[f.tri]) })
  return res
}

/** Retire un filtre (retour à sa valeur par défaut). */
export function effacerFiltre(f: FiltresRecherche, cle: CleFiltre): FiltresRecherche {
  return { ...f, [cle]: FILTRES_VIDES[cle] }
}

/**
 * Date relative dans la langue de l'interface (« à l'instant », « il y a 5 min »,
 * « hier », « il y a 3 jours », puis date courte). "" si la date est illisible.
 */
export function dateRelative(iso: string, maintenant: Date): string {
  const d = new Date(iso)
  if (iso === '' || Number.isNaN(d.getTime())) return ''
  const secondes = Math.round((maintenant.getTime() - d.getTime()) / 1000)
  if (secondes < 60) return t('date.instant') // y compris une date légèrement dans le futur
  const minutes = Math.floor(secondes / 60)
  if (minutes < 60) return t('date.minutes', { n: minutes })
  const heures = Math.floor(minutes / 60)
  if (heures < 24) return t('date.heures', { n: heures })
  // Jours calendaires (heure locale).
  const jour = (x: Date) => new Date(x.getFullYear(), x.getMonth(), x.getDate()).getTime()
  const jours = Math.round((jour(maintenant) - jour(d)) / 86_400_000)
  if (jours <= 1) return t('date.hier')
  if (jours < 7) return t('date.jours', { n: jours })
  const memeAnnee = d.getFullYear() === maintenant.getFullYear()
  return formaterDate(d, memeAnnee ? { day: 'numeric', month: 'short' } : { day: 'numeric', month: 'short', year: 'numeric' })
}

/** Nom affiché d'un résultat : sans l'extension « .md » (les autres fichiers gardent la leur). */
const nomSansMd = (nom: string) => nom.replace(/\.md$/i, '')

/**
 * Tri « Nom » : ordre naturel (« Note 2 » avant « Note 10 »), sans tenir compte
 * de la casse ni des accents, selon la langue choisie, sur le nom sans « .md »
 * (« Test éditeur » avant « Test éditeur (conflit…) »). À égalité, le chemin départage.
 */
export function trierParNom<T extends { nom: string; chemin: string }>(resultats: readonly T[], langue?: Langue): T[] {
  const ordre = new Intl.Collator(localeIntl(langue), { numeric: true, sensitivity: 'base' })
  return [...resultats].sort((a, b) => ordre.compare(nomSansMd(a.nom), nomSansMd(b.nom)) || ordre.compare(a.chemin, b.chemin))
}
