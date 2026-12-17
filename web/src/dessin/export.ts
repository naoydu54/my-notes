// Export d'un dessin en image (PNG ou SVG), téléchargée par le navigateur.
//
// PNG : produit par Excalidraw (exportToBlob), polices déjà chargées par la page.
// SVG : produit par Excalidraw SANS ses polices (skipInliningFonts), car son
// intégration des polices passe par un module qui exige 'unsafe-eval' (refusé
// par la CSP). On intègre nous-mêmes les fichiers de police complets utilisés
// par le dessin (servis localement, quelques dizaines de Ko chacun) : le SVG
// s'affiche ensuite partout, hors ligne, avec l'écriture manuscrite d'Excalidraw.
// Ce module ne charge pas Excalidraw : les fonctions d'export lui sont passées.

import { t as trad } from '../i18n'

export interface PoliceExcalidraw {
  famille: string
  fichier: string
  plage?: string
  graisse?: string
}

/** Vrai si le caractère (code) est dans la plage CSS unicode-range (« U+20-7e, U+a0 »). */
export function dansPlage(plage: string, code: number): boolean {
  for (const morceau of plage.split(',')) {
    const m = /^\s*U\+([0-9a-f]+)(?:-([0-9a-f]+))?\s*$/i.exec(morceau)
    if (!m) continue
    const debut = parseInt(m[1]!, 16)
    const fin = m[2] ? parseInt(m[2], 16) : debut
    if (code >= debut && code <= fin) return true
  }
  return false
}

/** Famille principale d'un attribut font-family (« Excalifont, Xiaolai, … » → « Excalifont »). */
export function famillePrincipale(attribut: string): string {
  return (attribut.split(',')[0] ?? '').trim().replace(/^["']|["']$/g, '')
}

/**
 * Polices à intégrer : pour chaque famille utilisée, les fichiers dont la plage
 * couvre au moins un des caractères écrits avec cette famille.
 */
export function policesUtiles(textes: Map<string, string>, polices: readonly PoliceExcalidraw[]): PoliceExcalidraw[] {
  return polices.filter((p) => {
    const texte = textes.get(p.famille)
    if (texte === undefined) return false
    if (!p.plage) return true
    for (const c of texte) {
      if (dansPlage(p.plage, c.codePointAt(0) ?? 0)) return true
    }
    return false
  })
}

/** Règle @font-face d'une police intégrée (adresse data:). */
export function regleFontFace(p: PoliceExcalidraw, adresseData: string): string {
  const nom = p.famille.replace(/["\\]/g, '')
  return (
    `@font-face { font-family: "${nom}"; src: url(${adresseData}) format("woff2");` +
    (p.plage ? ` unicode-range: ${p.plage};` : '') +
    (p.graisse ? ` font-weight: ${p.graisse};` : '') +
    ' }'
  )
}

/** Textes du SVG regroupés par famille principale. */
export function textesParFamille(svg: Element): Map<string, string> {
  const res = new Map<string, string>()
  for (const t of Array.from(svg.querySelectorAll('text'))) {
    const famille = famillePrincipale(t.getAttribute('font-family') ?? '')
    if (famille === '') continue
    res.set(famille, (res.get(famille) ?? '') + (t.textContent ?? ''))
  }
  return res
}

const enDataUrl = (blob: Blob) =>
  new Promise<string>((resoudre, rejeter) => {
    const l = new FileReader()
    l.onload = () => resoudre(String(l.result))
    l.onerror = () => rejeter(new Error(trad('lecture.policeIllisible')))
    l.readAsDataURL(blob)
  })

/** Ajoute au SVG les polices utilisées (fichiers complets, lus sur le serveur de notes). */
export async function integrerPolices(
  svg: SVGSVGElement,
  polices: readonly PoliceExcalidraw[],
  base: string,
  lire: (adresse: string) => Promise<Blob> = async (a) => {
    const r = await fetch(a, { credentials: 'same-origin' })
    if (!r.ok) throw new Error(trad('lecture.policeIntrouvable', { statut: String(r.status) }))
    return r.blob()
  },
): Promise<void> {
  const utiles = policesUtiles(textesParFamille(svg), polices)
  if (utiles.length === 0) return
  const regles = await Promise.all(
    utiles.map(async (p) => {
      const blob = await lire(base + p.fichier)
      const data = await enDataUrl(new Blob([blob], { type: 'font/woff2' }))
      return regleFontFace(p, data)
    }),
  )
  const doc = svg.ownerDocument
  const ns = 'http://www.w3.org/2000/svg'
  let defs = svg.querySelector('defs')
  if (!defs) {
    defs = doc.createElementNS(ns, 'defs')
    svg.prepend(defs)
  }
  const style = doc.createElementNS(ns, 'style')
  style.setAttribute('class', 'style-fonts')
  style.textContent = regles.join('\n')
  defs.append(style)
}

/** Nom du fichier téléchargé : titre du dessin + extension, sans caractères interdits. */
export function nomExport(titre: string, extension: 'png' | 'svg'): string {
  const base = titre.replace(/\.excalidraw$/i, '').replace(/[\\/:*?"<>|]+/g, '-').trim() || 'dessin'
  return `${base}.${extension}`
}

/** Fait télécharger un fichier par le navigateur. */
export function telecharger(blob: Blob, nom: string) {
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = nom
  a.rel = 'noopener'
  document.body.append(a)
  a.click()
  a.remove()
  // Laisse au navigateur le temps de lancer le téléchargement.
  setTimeout(() => URL.revokeObjectURL(url), 60_000)
}
