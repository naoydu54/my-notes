/**
 * Un texte de l'interface : une chaîne, ou deux formes selon le nombre `{n}`
 * (`un` : singulier, `autre` : pluriel). Les variables s'écrivent `{nom}`.
 */
export type Message = string | { readonly un: string; readonly autre: string }

/** Langues de l'interface. Le français est la référence (fr.ts). */
export const LANGUES = ['fr', 'en', 'es', 'de'] as const
export type Langue = (typeof LANGUES)[number]
