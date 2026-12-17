// @vitest-environment jsdom
import { describe, expect, it } from 'vitest'
import { dansPlage, famillePrincipale, integrerPolices, nomExport, policesUtiles, regleFontFace, type PoliceExcalidraw } from './export'
import { contenuNouveauFichier, typesNouveauFichier } from '../nouveauFichier'
import { lireDessin } from './scene'

const POLICES: PoliceExcalidraw[] = [
  { famille: 'Excalifont', fichier: 'fonts/Excalifont/latin.woff2', plage: 'U+20-7e,U+a0-ff' },
  { famille: 'Excalifont', fichier: 'fonts/Excalifont/cyrillique.woff2', plage: 'U+400-45f' },
  { famille: 'Virgil', fichier: 'fonts/Virgil/Virgil-Regular.woff2' },
  { famille: 'Nunito', fichier: 'fonts/Nunito/n.woff2', plage: 'U+0000-00FF', graisse: '500' },
]

describe('export SVG : polices intégrées', () => {
  it('plages unicode-range', () => {
    expect(dansPlage('U+20-7e,U+a0-ff', 'é'.codePointAt(0)!)).toBe(true)
    expect(dansPlage('U+20-7e, U+a0-ff', 'Ж'.codePointAt(0)!)).toBe(false)
    expect(dansPlage('U+3bb', 0x3bb)).toBe(true)
  })
  it('famille principale', () => {
    expect(famillePrincipale('Excalifont, Xiaolai, Segoe UI Emoji')).toBe('Excalifont')
    expect(famillePrincipale('"Lilita One", sans-serif')).toBe('Lilita One')
  })
  it('seuls les fichiers couvrant les caractères écrits sont retenus', () => {
    const r = policesUtiles(new Map([['Excalifont', 'Été'], ['Virgil', 'x']]), POLICES)
    expect(r.map((p) => p.fichier)).toEqual(['fonts/Excalifont/latin.woff2', 'fonts/Virgil/Virgil-Regular.woff2'])
  })
  it('règle @font-face', () => {
    expect(regleFontFace(POLICES[3]!, 'data:font/woff2;base64,AA')).toBe(
      '@font-face { font-family: "Nunito"; src: url(data:font/woff2;base64,AA) format("woff2"); unicode-range: U+0000-00FF; font-weight: 500; }',
    )
  })
  it('intègre les polices utilisées dans le SVG, sans aucune adresse externe', async () => {
    const ns = 'http://www.w3.org/2000/svg'
    const svg = document.createElementNS(ns, 'svg')
    const t = document.createElementNS(ns, 'text')
    t.setAttribute('font-family', 'Excalifont, Xiaolai, Segoe UI Emoji')
    t.textContent = 'Bonjour'
    svg.append(t)
    const lues: string[] = []
    await integrerPolices(svg, POLICES, '/assets/excalidraw/', async (a) => {
      lues.push(a)
      return new Blob([new Uint8Array([1, 2, 3])])
    })
    expect(lues).toEqual(['/assets/excalidraw/fonts/Excalifont/latin.woff2'])
    const style = svg.querySelector('defs > style.style-fonts')
    expect(style?.textContent).toContain('font-family: "Excalifont"; src: url(data:font/woff2;base64,AQID)')
    expect(svg.outerHTML).not.toMatch(/https?:/)
  })
  it('table des polices lue dans Excalidraw (vite.config.ts) : complète et locale', () => {
    const familles = new Set(__POLICES_EXCALIDRAW__.map((p) => p.famille))
    for (const f of ['Excalifont', 'Virgil', 'Nunito', 'Lilita One', 'Comic Shanns', 'Liberation Sans', 'Cascadia']) {
      expect(familles.has(f)).toBe(true)
    }
    expect(familles.has('Xiaolai')).toBe(false)
    for (const p of __POLICES_EXCALIDRAW__) expect(p.fichier).toMatch(/^fonts\/[^/]+\/[^/]+\.woff2$/)
  })
  it('nom du fichier exporté', () => {
    expect(nomExport('Plan: jardin/2026', 'png')).toBe('Plan- jardin-2026.png')
    expect(nomExport('', 'svg')).toBe('dessin.svg')
  })
})

describe('Nouvelle note : types proposés', () => {
  it('note, dessin, et diagramme seulement si draw.io est installé', () => {
    expect(typesNouveauFichier(true).map((t) => t.suffixe)).toEqual(['.md', '.excalidraw', '.drawio.svg'])
    expect(typesNouveauFichier(false).map((t) => t.id)).toEqual(['note', 'dessin'])
  })
  it('contenu initial', () => {
    expect(contenuNouveauFichier('note')).toBe('')
    expect(lireDessin(contenuNouveauFichier('dessin')).donnees.type).toBe('excalidraw')
    expect(contenuNouveauFichier('diagramme')).toMatch(/<svg/)
  })
})
