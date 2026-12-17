// Logique du compte (sans React) : vérification d'un nouveau mot de passe,
// lecture du lien de récupération reçu par e-mail.
import type { Cle } from './i18n'

/** Longueur minimale d'un mot de passe (comme le serveur et « notes hash-password »). */
export const LONGUEUR_MIN_MOT_DE_PASSE = 12

/** Problème d'un nouveau mot de passe (clé du message), ou null s'il convient. */
export function problemeNouveauMotDePasse(motDePasse: string, confirmation: string): Cle | null {
  if ([...motDePasse].length < LONGUEUR_MIN_MOT_DE_PASSE) return 'compte.motDePasseCourt'
  if (motDePasse !== confirmation) return 'compte.confirmationDifferente'
  return null
}

/** Identifiant acceptable : non vide, sans espace (comme le serveur). */
export function identifiantValide(id: string): boolean {
  const v = id.trim()
  return v !== '' && [...v].length <= 64 && !/\s/.test(v)
}

/**
 * Jeton d'un lien de récupération (« #recuperation=… ») dans le fragment de
 * l'adresse ; null s'il n'y en a pas. Le fragment n'est jamais envoyé au serveur.
 */
export function jetonDuFragment(fragment: string): string | null {
  const m = /^#recuperation=([A-Za-z0-9_-]{20,100})$/.exec(fragment)
  return m ? (m[1] ?? null) : null
}

/** Port par défaut selon la sécurité SMTP. */
export function portParDefaut(securite: string): number {
  return securite === 'tls' ? 465 : securite === 'aucune' ? 25 : 587
}
