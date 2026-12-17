import type { fr } from './fr'
import type { Message } from './types'

/** Clé d'un texte de l'interface (toutes les clés de fr.ts). */
export type Cle = keyof typeof fr

/**
 * Catalogue d'une autre langue : chaque clé de fr.ts est obligatoire (erreur de
 * compilation si une traduction manque), et aucune clé inconnue n'est admise.
 */
export type Catalogue = { readonly [K in Cle]: Message }
