// Types proposés par « Nouvelle note » : note Markdown, dessin Excalidraw,
// diagramme draw.io (les mêmes que le menu « / » de l'éditeur).

import { dessinVide } from './dessin/scene'
import { diagrammeVide, idAleatoire } from './diagramme/protocole'
import { t } from './i18n'

export type TypeNouveauFichier = 'note' | 'dessin' | 'diagramme'

/** Choix du dialogue « Nouvelle note » ; draw.io seulement s'il est installé sur le serveur. */
export function typesNouveauFichier(drawio: boolean): { id: TypeNouveauFichier; libelle: string; suffixe: string }[] {
  return [
    { id: 'note', libelle: t('nouveau.note'), suffixe: '.md' },
    { id: 'dessin', libelle: t('nouveau.dessin'), suffixe: '.excalidraw' },
    ...(drawio ? [{ id: 'diagramme' as const, libelle: t('nouveau.diagramme'), suffixe: '.drawio.svg' }] : []),
  ]
}

/** Contenu initial d'un nouveau fichier du type choisi (note : vide). */
export function contenuNouveauFichier(type: string): string {
  if (type === 'dessin') return dessinVide()
  if (type === 'diagramme') return diagrammeVide(idAleatoire())
  return ''
}
