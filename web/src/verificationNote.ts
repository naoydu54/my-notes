// Vérification légère d'une note ouverte : a-t-elle changé sur le disque
// (connecteur IA, autre appareil) ? Logique pure, testée sans navigateur.
// Le mécanisme ne déclenche jamais d'écriture : au pire, il recharge la note
// (aucune modification locale) ou affiche le bandeau de conflit existant.

/** Intervalle des vérifications quand l'onglet est visible. */
export const INTERVALLE_VERIFICATION_MS = 30_000
/** Pas de rechargement si une frappe date de moins de ce délai. */
export const DELAI_APRES_SAISIE_MS = 4_000

export type DecisionVerification = 'rien' | 'attendre' | 'recharger' | 'conflit'

export interface EtatVerification {
  /** Version lue à l'instant sur le serveur. */
  versionDisque: string
  /** Version connue de la note affichée (chargée ou écrite par nous). */
  versionConnue: string
  /** Modifications locales pas encore écrites. */
  nonEnregistre: boolean
  /** Écriture en cours ou programmée (la version du disque peut être la nôtre). */
  occupe: boolean
  /** Frappe récente (moins de DELAI_APRES_SAISIE_MS). */
  saisieRecente: boolean
  /** Déjà en conflit (bandeau affiché). */
  conflit: boolean
  /** Composition en cours dans l'éditeur (IME, dictée, accent mort) : texte pas encore définitif. */
  composition?: boolean
}

/** Que faire après une vérification ? */
export function deciderVerification(e: EtatVerification): DecisionVerification {
  if (e.conflit || e.versionDisque === e.versionConnue) return 'rien'
  if (e.occupe) return 'attendre'
  if (e.nonEnregistre) return 'conflit'
  if (e.saisieRecente || e.composition) return 'attendre'
  return 'recharger'
}

/**
 * Recale une position (curseur, haut de l'écran) après remplacement du texte
 * `ancien` par `nouveau` : inchangée si elle est avant la partie modifiée,
 * décalée de la différence de longueur si elle est après ; dans la partie
 * modifiée, placée au début de celle-ci.
 */
export function recalerPosition(ancien: string, nouveau: string, pos: number): number {
  const min = Math.min(ancien.length, nouveau.length)
  let debut = 0
  while (debut < min && ancien.charCodeAt(debut) === nouveau.charCodeAt(debut)) debut++
  let fin = 0
  while (fin < min - debut && ancien.charCodeAt(ancien.length - 1 - fin) === nouveau.charCodeAt(nouveau.length - 1 - fin)) fin++
  if (pos <= debut) return Math.min(pos, nouveau.length)
  if (pos >= ancien.length - fin) return Math.max(0, Math.min(nouveau.length, pos + nouveau.length - ancien.length))
  return debut
}
