// Aperçu d'un dessin `.excalidraw` pour la vue lecture.
//
// Image PNG produite par Excalidraw (exportToBlob) et affichée dans une balise
// <img> via une adresse blob: : aucun script possible, aucune requête externe.
// Pourquoi pas exportToSvg : pour intégrer les polices dans un SVG, Excalidraw
// les « allège » avec un module qui exige 'unsafe-eval' (refusé par la CSP) ;
// l'image PNG utilise directement les polices déjà chargées par la page.

import { ErreurDessinVide, lireDessin } from './scene'
import { t as trad } from '../i18n'

/** Taille maximale (pixels) de l'image d'aperçu. */
const TAILLE_MAX = 2400

/** Crée l'aperçu ; renvoie une adresse blob: à libérer avec URL.revokeObjectURL. */
export async function creerApercu(contenu: string, sombre = false): Promise<{ url: string; largeur: number }> {
  const { donnees } = lireDessin(contenu)
  const ex = await import('./moduleExcalidraw')
  // restore() complète les éléments venus d'autres versions (Obsidian…).
  const scene = ex.restore(
    {
      elements: (donnees.elements ?? []) as never,
      appState: (donnees.appState ?? {}) as never,
      files: (donnees.files ?? {}) as never,
    },
    null,
    null,
  )
  const elements = scene.elements.filter((e) => !e.isDeleted)
  if (elements.length === 0) throw new ErreurDessinVide(trad('lecture.dessinVide'))
  let largeurCss = 0
  const blob = await ex.exportToBlob({
    elements,
    appState: { ...scene.appState, exportBackground: true, exportWithDarkMode: sombre, exportEmbedScene: false },
    files: scene.files,
    exportPadding: 10,
    mimeType: 'image/png',
    // Rendu en double résolution (écrans haute densité), borné.
    getDimensions: (l: number, h: number) => {
      largeurCss = l
      const echelle = Math.min(2, TAILLE_MAX / Math.max(l, h, 1))
      return { width: Math.round(l * echelle), height: Math.round(h * echelle), scale: echelle }
    },
  } as Parameters<typeof ex.exportToBlob>[0])
  return { url: URL.createObjectURL(blob), largeur: largeurCss }
}
