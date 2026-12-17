// Logique pure du connecteur IA : textes et exemples de configuration des clients MCP.
import type { Connecteur, DroitsConnecteur } from './api'
import { verifierCheminReglage } from './modeles'
import { formaterDate, t, type Cle } from './i18n'

/** Longueur maximale du nom d'une clé (comme le serveur). */
export const LONGUEUR_MAX_NOM = 80

/** Clés des libellés des droits d'une clé. */
export const LIBELLES_DROITS: Record<DroitsConnecteur, Cle> = {
  lecture: 'connecteur.droitsLecture',
  ecriture: 'connecteur.droitsEcriture',
}

/** Vérifie le nom d'une clé ; renvoie un message d'erreur, ou '' s'il convient. */
export function verifierNomConnecteur(nom: string): string {
  const n = nom.trim()
  if (n === '') return t('connecteur.nomManquant')
  if ([...n].length > LONGUEUR_MAX_NOM) return t('connecteur.nomTropLong', { max: LONGUEUR_MAX_NOM })
  // eslint-disable-next-line no-control-regex
  if (/[\u0000-\u001f\u007f-\u009f]/.test(n)) return t('connecteur.nomInvisible')
  return ''
}

/** Nettoie le dossier facultatif d'une clé (espaces et « / » final retirés). */
export const nettoyerDossierConnecteur = (d: string) => d.trim().replace(/\/+$/, '')

/** Vérifie le dossier facultatif d'une clé ; renvoie un message d'erreur, ou '' s'il convient. */
export function verifierDossierConnecteur(d: string): string {
  return verifierCheminReglage(nettoyerDossierConnecteur(d), false)
}

/** Adresse avec la clé dans le chemin (pour les clients qui ne permettent pas d'ajouter un en-tête). */
export const urlAvecCle = (url: string, cle: string) => `${url.replace(/\/+$/, '')}/${encodeURIComponent(cle)}`

/** Configuration JSON type « mcpServers » (Claude Desktop, Claude Code, Cursor…). */
export function configurationJSON(url: string, cle: string): string {
  return JSON.stringify(
    { mcpServers: { notes: { type: 'http', url, headers: { Authorization: `Bearer ${cle}` } } } },
    null,
    2,
  )
}

/** Commande d'ajout pour Claude Code. */
export const commandeClaudeCode = (url: string, cle: string) =>
  `claude mcp add --transport http notes ${url} --header "Authorization: Bearer ${cle}"`

const dateCourte = (iso: string) => {
  const d = new Date(iso)
  return Number.isNaN(d.getTime()) ? iso : formaterDate(d, { dateStyle: 'medium', timeStyle: 'short' })
}

/** « Lecture seule · créée le … · utilisée le … » */
export function descriptionConnecteur(c: Connecteur): string {
  const utilisation = c.derniereUtilisation
    ? t('connecteur.derniereUtilisation', { date: dateCourte(c.derniereUtilisation) })
    : t('connecteur.jamaisUtilisee')
  const libelle = LIBELLES_DROITS[c.droits] as Cle | undefined
  const droits =
    c.droits === 'ecriture' && c.dossier
      ? t('connecteur.ecritureDossier', { droits: t(LIBELLES_DROITS.ecriture), dossier: c.dossier })
      : libelle
        ? t(libelle)
        : c.droits
  return `${droits} · ${t('connecteur.creeeLe', { date: dateCourte(c.cree) })} · ${utilisation}`
}
