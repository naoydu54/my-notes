// Logique d'affichage de la sécurité du compte (sans React) : appareil,
// dates relatives, méthode de connexion, politique des sessions, bandeau
// affiché après une connexion.
import type { Echecs, MethodeConnexion, ResultatConnexion } from './api'
import { formaterDate, localeIntl, traduire, type Cle, type Langue } from './i18n'

/** « iPhone · Safari » ; parties inconnues omises ; rien de connu : « Appareil inconnu ». */
export function libelleAppareil(systeme: string | undefined, navigateur: string | undefined, langue: Langue): string {
  const parties = [systeme ?? '', navigateur ?? ''].map((p) => p.trim()).filter((p) => p !== '')
  return parties.length > 0 ? parties.join(' · ') : traduire(langue, 'securite.appareilInconnu')
}

/** Adresse IP masquée, ou « inconnue ». */
export function libelleIP(ip: string | undefined, langue: Langue): string {
  return ip && ip.trim() !== '' ? ip : traduire(langue, 'securite.ipInconnue')
}

const METHODES: Readonly<Record<Exclude<MethodeConnexion, ''>, Cle>> = {
  'mot-de-passe': 'securite.methodeMotDePasse',
  'mot-de-passe+code': 'securite.methodeMotDePasseCode',
  'cle-acces': 'securite.methodeCleAcces',
  recuperation: 'securite.methodeRecuperation',
}

/** Libellé de la méthode de connexion. */
export function libelleMethode(m: MethodeConnexion | undefined, langue: Langue): string {
  const cle = m ? METHODES[m] : undefined
  return traduire(langue, cle ?? 'securite.methodeInconnue')
}

const valide = (d: Date) => !Number.isNaN(d.getTime()) && d.getTime() > 0

/**
 * Date relative (« il y a 5 minutes », « hier », « 5 minutes ago »…) dans la
 * langue donnée. Date absente ou invalide : texte « inconnue ».
 */
export function dateRelative(date: string | Date | undefined, maintenant: Date, langue: Langue): string {
  const d = date instanceof Date ? date : new Date(date ?? '')
  if (!date || !valide(d)) return traduire(langue, 'securite.dateInconnue')
  const rtf = new Intl.RelativeTimeFormat(localeIntl(langue), { numeric: 'auto' })
  const s = (d.getTime() - maintenant.getTime()) / 1000
  const a = Math.abs(s)
  if (a < 60) return rtf.format(0, 'second')
  if (a < 3600) return rtf.format(Math.round(s / 60), 'minute')
  if (a < 86400) return rtf.format(Math.round(s / 3600), 'hour')
  if (a < 7 * 86400) return rtf.format(Math.round(s / 86400), 'day')
  if (a < 30 * 86400) return rtf.format(Math.round(s / (7 * 86400)), 'week')
  if (a < 365 * 86400) return rtf.format(Math.round(s / (30 * 86400)), 'month')
  return rtf.format(Math.round(s / (365 * 86400)), 'year')
}

/** Date et heure complètes (infobulle, historique). */
export function dateComplete(date: string | undefined, langue: Langue): string {
  const d = new Date(date ?? '')
  if (!date || !valide(d)) return traduire(langue, 'securite.dateInconnue')
  return formaterDate(d, { dateStyle: 'medium', timeStyle: 'short' }, langue)
}

/** Durée lisible : « 30 jours », « 12 heures », « 1 minute ». */
export function dureeLisible(secondes: number, langue: Langue): string {
  const unite = (n: number, u: 'day' | 'hour' | 'minute') =>
    new Intl.NumberFormat(localeIntl(langue), { style: 'unit', unit: u, unitDisplay: 'long' }).format(n)
  if (secondes >= 86400 && secondes % 86400 === 0) return unite(secondes / 86400, 'day')
  if (secondes >= 3600 && secondes % 3600 === 0) return unite(secondes / 3600, 'hour')
  return unite(Math.max(1, Math.round(secondes / 60)), 'minute')
}

/** Politique en vigueur : deux phrases. */
export function textesPolitique(p: { dureeMaxSecondes: number; inactiviteSecondes: number }, langue: Langue): string[] {
  return [
    traduire(langue, 'securite.politiqueDureeMax', { duree: dureeLisible(p.dureeMaxSecondes, langue) }),
    p.inactiviteSecondes > 0
      ? traduire(langue, 'securite.politiqueInactivite', { duree: dureeLisible(p.inactiviteSecondes, langue) })
      : traduire(langue, 'securite.politiqueSansInactivite'),
  ]
}

/** Texte des échecs : « 3 tentatives échouées depuis votre dernière connexion (dernière : …) ». */
export function texteEchecs(e: Echecs | null | undefined, langue: Langue): string | null {
  if (!e || e.nombre <= 0) return null
  return traduire(langue, 'bandeau.echecs', { n: e.nombre, date: dateComplete(e.dernier, langue) })
}

export interface ContenuBandeau {
  /** « Dernière connexion : il y a 2 jours, iPhone · Safari » ; null : première connexion. */
  derniere: string | null
  /** Échecs (à mettre en évidence) ; null : aucun. */
  echecs: string | null
}

/** Contenu du bandeau affiché après une connexion réussie ; null : rien à montrer. */
export function contenuBandeau(r: ResultatConnexion | null | undefined, maintenant: Date, langue: Langue): ContenuBandeau | null {
  if (!r) return null
  const p = r.precedente
  const derniere = p
    ? traduire(langue, 'bandeau.derniereConnexion', {
        quand: dateRelative(p.date, maintenant, langue),
        appareil: libelleAppareil(p.systeme, p.navigateur, langue),
      })
    : null
  const echecs = texteEchecs(r.echecs, langue)
  return derniere || echecs ? { derniere, echecs } : null
}
