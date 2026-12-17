// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ErreurConflit } from '../api'
import type { Ecrire } from '../enregistreur'
import { EnregistreurDiagramme } from './enregistreurDiagramme'
import {
  adresseDrawio,
  BAC_A_SABLE,
  decoderSvg,
  diagrammeVide,
  estDiagramme,
  nomNouveauDiagramme,
  PontDrawio,
  type FenetreCadre,
} from './protocole'

const ORIGINE = 'null' // cadre isolé : origine opaque
const APPLI = 'https://notes.exemple.fr'
const DISQUE =
  '<svg xmlns="http://www.w3.org/2000/svg" content="&lt;mxfile&gt;&lt;diagram id=&quot;a&quot;&gt;x&lt;/diagram&gt;&lt;/mxfile&gt;"><g/></svg>'
const XML_REF = '<mxfile><diagram id="a">REF</diagram></mxfile>'
const XML_MODIFIE = '<mxfile><diagram id="a">MODIFIE</diagram></mxfile>'

/** SVG renvoyé par draw.io pour un XML donné (adresse data: en base64, UTF-8). */
function svgPour(xml: string): string {
  return `<svg xmlns="http://www.w3.org/2000/svg" content="${xml.replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;')}"><text>é ✓</text></svg>`
}
function dataUri(svg: string): string {
  const octets = new TextEncoder().encode(svg)
  return 'data:image/svg+xml;base64,' + btoa(String.fromCharCode(...octets))
}

function preparer(contenu = DISQUE, ecrire?: Ecrire) {
  const envoyes: Record<string, unknown>[] = []
  const cadre: FenetreCadre = {
    postMessage: (m, origine) => {
      expect(origine).toBe('*')
      envoyes.push(JSON.parse(m) as Record<string, unknown>)
    },
  }
  const appels: { contenu: string; version: string }[] = []
  let n = 0
  const ecrireParDefaut: Ecrire = async (_c, texte, version) => {
    appels.push({ contenu: texte, version })
    return `v${++n}`
  }
  const enr = new EnregistreurDiagramme('D/schéma.drawio.svg', contenu, 'v0', ecrire ?? ecrireParDefaut)
  const quitter = vi.fn()
  const erreurs: string[] = []
  const pont = new PontDrawio({
    cadre: () => cadre,
    contenu,
    surContenu: (svg) => enr.contenuRecu(svg),
    surQuitter: quitter,
    surErreur: (m) => erreurs.push(m),
  })
  enr.avantVider = () => pont.vider()
  enr.enAttente = () => pont.enAttente
  /** Message venant du cadre de draw.io. */
  const recu = (m: unknown, origin = ORIGINE, source: unknown = cadre) =>
    pont.recevoir({ origin, source, data: typeof m === 'string' ? m : JSON.stringify(m) })
  /** Répond à la dernière demande d'export SVG comme le ferait draw.io. */
  const repondreSvg = (xml: string) => {
    const demande = [...envoyes].reverse().find((e) => e.action === 'export' && e.format === 'xmlsvg')
    recu({ event: 'export', format: 'svg', message: demande, data: dataUri(svgPour(xml)), xml })
  }
  /** Ouverture complète : init → load → référence. */
  const ouvrir = () => {
    recu({ event: 'init' })
    recu({ event: 'load', xml: contenu })
    const demande = envoyes.find((e) => e.action === 'export' && e.format === 'xml')
    recu({ event: 'export', format: 'xml', message: demande, xml: XML_REF })
  }
  return { pont, enr, envoyes, appels, recu, repondreSvg, ouvrir, quitter, erreurs, cadre }
}

beforeEach(() => {
  vi.useFakeTimers()
})
afterEach(() => {
  vi.useRealTimers()
})

describe('PontDrawio : origine et source des messages', () => {
  it('ignore les messages d’une autre origine', () => {
    const { recu, envoyes } = preparer()
    recu({ event: 'init' }, 'https://pirate.exemple')
    expect(envoyes).toEqual([])
  })

  it('ignore les messages d’une autre fenêtre, même d’origine opaque', () => {
    const { recu, envoyes } = preparer()
    recu({ event: 'init' }, ORIGINE, {})
    recu({ event: 'init' }, 'null', null)
    expect(envoyes).toEqual([])
  })

  it('ignore les messages du cadre s’il n’est pas isolé (origine de l’application)', () => {
    const { recu, envoyes } = preparer()
    recu({ event: 'init' }, APPLI)
    recu({ event: 'init' }, '')
    expect(envoyes).toEqual([])
  })

  it('accepte l’origine opaque venant du bon cadre', () => {
    const { recu, envoyes } = preparer()
    recu({ event: 'init' }, 'null')
    expect(envoyes).toHaveLength(1)
  })

  it('ignore les messages illisibles ou non textuels', () => {
    const { pont, envoyes, cadre } = preparer()
    pont.recevoir({ origin: ORIGINE, source: cadre, data: 'pas du json' })
    pont.recevoir({ origin: ORIGINE, source: cadre, data: { event: 'init' } })
    pont.recevoir({ origin: ORIGINE, source: cadre, data: 'null' })
    expect(envoyes).toEqual([])
  })

  it('un export SVG d’une autre origine n’est jamais écrit', async () => {
    const { recu, ouvrir, envoyes, appels, enr } = preparer()
    ouvrir()
    recu({ event: 'autosave', xml: XML_MODIFIE })
    await vi.advanceTimersByTimeAsync(1000)
    const demande = envoyes.find((e) => e.format === 'xmlsvg')
    recu({ event: 'export', message: demande, data: dataUri(svgPour('<pirate/>')) }, 'https://pirate.exemple')
    await vi.advanceTimersByTimeAsync(10_000)
    expect(appels).toEqual([])
    expect(enr.nonEnregistre).toBe(true)
  })
})

describe('Cadre isolé de draw.io', () => {
  it('n’a ni la même origine que l’application ni la navigation de la page', () => {
    const droits = BAC_A_SABLE.split(' ')
    expect(droits).toContain('allow-scripts')
    expect(droits).not.toContain('allow-same-origin')
    expect(droits.some((d) => d.startsWith('allow-top-navigation'))).toBe(false)
    expect(droits).not.toContain('allow-popups-to-escape-sandbox')
    expect(droits).not.toContain('allow-forms')
  })
})

describe('PontDrawio : ouverture', () => {
  it('envoie le contenu du fichier à « init », puis demande la référence', () => {
    const { recu, envoyes } = preparer()
    recu({ event: 'init' })
    expect(envoyes[0]).toMatchObject({ action: 'load', xml: DISQUE, autosave: 1, noSaveBtn: '1', noExitBtn: '1' })
    recu({ event: 'load' })
    expect(envoyes[1]).toMatchObject({ action: 'export', format: 'xml' })
  })

  it('ouvrir puis fermer n’écrit rien', async () => {
    const { ouvrir, enr, appels } = preparer()
    ouvrir()
    await vi.advanceTimersByTimeAsync(10_000)
    expect(await enr.vider()).toBe(true)
    expect(appels).toEqual([])
    expect(enr.nonEnregistre).toBe(false)
  })
})

describe('PontDrawio : enregistrement', () => {
  it('autosave → export xmlsvg → écriture du SVG avec la version attendue', async () => {
    const { ouvrir, recu, envoyes, repondreSvg, appels, enr } = preparer()
    ouvrir()
    recu({ event: 'autosave', xml: XML_MODIFIE })
    expect(enr.nonEnregistre).toBe(true)
    // Export demandé après un court délai (changements regroupés).
    expect(envoyes.some((e) => e.format === 'xmlsvg')).toBe(false)
    await vi.advanceTimersByTimeAsync(800)
    const demande = envoyes.find((e) => e.format === 'xmlsvg')
    expect(demande).toMatchObject({ action: 'export', format: 'xmlsvg', theme: 'light' })
    repondreSvg(XML_MODIFIE)
    await vi.advanceTimersByTimeAsync(1000)
    expect(appels).toEqual([{ contenu: svgPour(XML_MODIFIE), version: 'v0' }])
    expect(enr.nonEnregistre).toBe(false)
  })

  it('un changement annulé (retour à la référence) n’écrit rien', async () => {
    const { ouvrir, recu, appels, enr } = preparer()
    ouvrir()
    recu({ event: 'autosave', xml: XML_MODIFIE })
    recu({ event: 'autosave', xml: XML_REF })
    await vi.advanceTimersByTimeAsync(10_000)
    expect(appels).toEqual([])
    expect(await enr.vider()).toBe(true)
  })

  it('une réponse d’export périmée est ignorée', async () => {
    const { ouvrir, recu, envoyes, appels } = preparer()
    ouvrir()
    recu({ event: 'autosave', xml: XML_MODIFIE })
    await vi.advanceTimersByTimeAsync(800)
    const ancienne = envoyes.find((e) => e.format === 'xmlsvg')
    recu({ event: 'autosave', xml: XML_REF })
    recu({ event: 'export', message: ancienne, data: dataUri(svgPour(XML_MODIFIE)) })
    await vi.advanceTimersByTimeAsync(10_000)
    expect(appels).toEqual([])
  })

  it('Ctrl+S (« save ») exporte sans attendre ; vider() attend le SVG', async () => {
    const { ouvrir, recu, envoyes, repondreSvg, appels, enr } = preparer()
    ouvrir()
    recu({ event: 'save', xml: XML_MODIFIE })
    expect(envoyes.some((e) => e.format === 'xmlsvg')).toBe(true)
    const fini = enr.vider()
    repondreSvg(XML_MODIFIE)
    expect(await fini).toBe(true)
    expect(appels).toHaveLength(1)
  })

  it('vider() force l’export d’un changement en attente', async () => {
    const { ouvrir, recu, envoyes, repondreSvg, appels, enr } = preparer()
    ouvrir()
    recu({ event: 'autosave', xml: XML_MODIFIE })
    const fini = enr.vider()
    expect(envoyes.some((e) => e.format === 'xmlsvg')).toBe(true)
    repondreSvg(XML_MODIFIE)
    expect(await fini).toBe(true)
    expect(appels.map((a) => a.contenu)).toEqual([svgPour(XML_MODIFIE)])
  })

  it('image illisible : rien n’est écrit, erreur signalée', async () => {
    const { ouvrir, recu, envoyes, appels, erreurs } = preparer()
    ouvrir()
    recu({ event: 'autosave', xml: XML_MODIFIE })
    await vi.advanceTimersByTimeAsync(800)
    const demande = envoyes.find((e) => e.format === 'xmlsvg')
    recu({ event: 'export', message: demande, data: 'data:image/svg+xml;base64,' + btoa('<html><script>x</script></html>') })
    await vi.advanceTimersByTimeAsync(10_000)
    expect(appels).toEqual([])
    expect(erreurs).toHaveLength(1)
  })

  it('conflit (fichier modifié ailleurs) : état « conflit », pas d’écrasement', async () => {
    const ecrire: Ecrire = async () => {
      throw new ErreurConflit('modifié', 'v9')
    }
    const { ouvrir, recu, repondreSvg, enr } = preparer(DISQUE, ecrire)
    ouvrir()
    recu({ event: 'autosave', xml: XML_MODIFIE })
    await vi.advanceTimersByTimeAsync(800)
    repondreSvg(XML_MODIFIE)
    await vi.advanceTimersByTimeAsync(1000)
    expect(enr.etat.etat).toBe('conflit')
    expect(await enr.vider()).toBe(false)
  })

  it('« exit » enregistre puis demande la fermeture', async () => {
    const { ouvrir, recu, repondreSvg, appels, quitter } = preparer()
    ouvrir()
    recu({ event: 'autosave', xml: XML_MODIFIE })
    recu({ event: 'exit' })
    repondreSvg(XML_MODIFIE)
    await vi.advanceTimersByTimeAsync(0)
    expect(quitter).toHaveBeenCalledOnce()
    await vi.advanceTimersByTimeAsync(1000)
    expect(appels).toHaveLength(1)
  })

  it('fichier aux fins de ligne CRLF avec BOM : revenir à l’état initial n’écrit rien', async () => {
    const disque = '﻿<svg content="x">\r\n<g/>\r\n</svg>\r\n'
    const { ouvrir, recu, appels, enr } = preparer(disque)
    ouvrir()
    recu({ event: 'autosave', xml: XML_MODIFIE })
    recu({ event: 'autosave', xml: XML_REF })
    await vi.advanceTimersByTimeAsync(10_000)
    expect(appels).toEqual([])
    expect(enr.contenuActuel()).toBe(disque)
  })
})

describe('fonctions des diagrammes', () => {
  it('decoderSvg : base64 UTF-8, texte, refus de ce qui n’est pas un SVG de diagramme', () => {
    const svg = svgPour('<mxfile/>')
    expect(decoderSvg(dataUri(svg))).toBe(svg)
    expect(decoderSvg('data:image/svg+xml;utf8,' + encodeURIComponent(svg))).toBe(svg)
    expect(decoderSvg('<svg><g/></svg>')).toBeNull()
    expect(decoderSvg('<html/>')).toBeNull()
    expect(decoderSvg(42)).toBeNull()
    expect(decoderSvg('data:image/svg+xml;base64,%%%')).toBeNull()
  })

  it('diagramme vide : SVG valide contenant un diagramme draw.io', () => {
    const svg = diagrammeVide('abc"<>')
    expect(svg.startsWith('<svg ')).toBe(true)
    const doc = new DOMParser().parseFromString(svg, 'image/svg+xml')
    expect(doc.getElementsByTagName('parsererror')).toHaveLength(0)
    const contenu = doc.documentElement.getAttribute('content') ?? ''
    expect(contenu).toContain('<mxfile><diagram id="abc" name="Page 1">')
    expect(decoderSvg(svg)).toBe(svg)
  })

  it('noms et adresses', () => {
    expect(nomNouveauDiagramme('2026-12-15 10h05')).toBe('Diagramme 2026-12-15 10h05.drawio.svg')
    expect(nomNouveauDiagramme('2026-12-15 10h05', 2)).toBe('Diagramme 2026-12-15 10h05 (2).drawio.svg')
    expect(estDiagramme('a/Schéma.DRAWIO.svg')).toBe(true)
    expect(estDiagramme('a/image.svg')).toBe(false)
    const a = adresseDrawio('32.8.8-abc', true)
    expect(a.startsWith('/drawio/32.8.8-abc/index.html?')).toBe(true)
    expect(a).toContain('embed=1')
    expect(a).toContain('proto=json')
    expect(a).toContain('dark=1')
  })
})
