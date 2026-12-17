// Adresse de la page publique d'une note partagée : /partage/<jeton>.

/** Jeton contenu dans l'adresse `/partage/<jeton>`, ou null si ce n'est pas une page publique. */
export function jetonPartage(chemin: string): string | null {
  const m = /^\/partage\/([A-Za-z0-9_-]{16,128})\/?$/.exec(chemin)
  return m ? m[1]! : null
}

/**
 * Adresse sous /partage/ : c'est toujours une page publique, même si le jeton est
 * mal formé (elle dit alors « lien invalide » au lieu d'afficher l'application).
 */
export function estAdressePartage(chemin: string): boolean {
  return chemin.startsWith('/partage/')
}
