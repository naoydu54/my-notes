import { useEffect, useRef } from 'react'
import { createPortal } from 'react-dom'
import { VueLecture } from './lecture/VueLecture'

// Impression d'une note (et « Enregistrer en PDF » dans la fenêtre
// d'impression du navigateur). La vue lecture est rendue dans une zone posée
// directement sous <body>, invisible à l'écran ; pendant l'impression, la
// classe « impression-note » sur <html> fait masquer tout le reste par la
// feuille @media print de style.css.

/** Classe posée sur <html> tant qu'une impression de note est en cours. */
export const CLASSE_IMPRESSION = 'impression-note'

/** Délai maximal d'attente des images avant d'imprimer quand même. */
export const ATTENTE_IMAGES_MS = 15000

/**
 * Charge toutes les images de racine sans attendre qu'elles soient visibles
 * (les images intégrées sont en chargement différé) et attend qu'elles soient
 * chargées ou en échec, au plus delaiMs.
 */
export function attendreImages(racine: ParentNode, delaiMs = ATTENTE_IMAGES_MS): Promise<void> {
  const images = Array.from(racine.querySelectorAll('img'))
  const attentes = images.map((img) => {
    img.loading = 'eager'
    if (img.complete) return Promise.resolve()
    return new Promise<void>((fini) => {
      img.addEventListener('load', () => fini(), { once: true })
      img.addEventListener('error', () => fini(), { once: true })
    })
  })
  if (attentes.length === 0) return Promise.resolve()
  return new Promise<void>((fini) => {
    const minuteur = setTimeout(fini, delaiMs)
    void Promise.all(attentes).then(() => {
      clearTimeout(minuteur)
      fini()
    })
  })
}

interface Props {
  chemin: string
  titre: string
  texte: string
  /** Appelé après l'impression (ou son annulation). */
  onTermine: () => void
}

/** Rend la note pour l'impression, attend les images, puis ouvre la fenêtre d'impression. */
export function ZoneImpression({ chemin, titre, texte, onTermine }: Props) {
  const zone = useRef<HTMLDivElement>(null)
  const lance = useRef(false)
  const rappel = useRef(onTermine)
  rappel.current = onTermine

  useEffect(() => {
    const racine = document.documentElement
    const apres = () => rappel.current()
    window.addEventListener('afterprint', apres)
    return () => {
      window.removeEventListener('afterprint', apres)
      racine.classList.remove(CLASSE_IMPRESSION)
    }
  }, [])

  const pret = () => {
    if (lance.current || !zone.current) return
    lance.current = true
    const el = zone.current
    // Encadrés repliés : imprimés dépliés (rien de la note n'est caché sur le papier).
    for (const d of Array.from(el.querySelectorAll('details'))) d.open = true
    void attendreImages(el).then(() => {
      if (!el.isConnected) return
      document.documentElement.classList.add(CLASSE_IMPRESSION)
      // Laisse le navigateur appliquer la classe avant d'ouvrir la fenêtre.
      requestAnimationFrame(() => window.print())
    })
  }

  return createPortal(
    <div className="zone-impression" ref={zone}>
      <h1 className="titre-impression">{titre}</h1>
      <VueLecture chemin={chemin} texte={texte} onOuvrir={() => {}} onLienAbsent={() => {}} onRendu={pret} clair />
    </div>,
    document.body,
  )
}
