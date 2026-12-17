import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ErreurApi, ErreurConflit } from '../api'
import type { Ecrire } from '../enregistreur'
import { EnregistreurDessin } from './enregistreurDessin'
import { avecSource, classerLienElement, dessinNonVide, dessinVide, formeComparable, lireDessin, nomNouveauDessin } from './scene'

const DISQUE = '{\n  "type": "excalidraw",\n  "version": 2,\n  "source": "obsidian",\n  "elements": []\n}'

function preparer(contenu = DISQUE, ecrire?: Ecrire) {
  const appels: { contenu: string; version: string }[] = []
  let n = 0
  const ecrireParDefaut: Ecrire = async (_c, texte, version) => {
    appels.push({ contenu: texte, version })
    return `v${++n}`
  }
  const enr = new EnregistreurDessin('D/plan.excalidraw', contenu, 'v0', lireDessin(contenu).format, ecrire ?? ecrireParDefaut)
  return { enr, appels }
}

beforeEach(() => {
  vi.useFakeTimers()
})
afterEach(() => {
  vi.useRealTimers()
})

describe('EnregistreurDessin : aucune écriture sans modification', () => {
  it('les changements signalés par Excalidraw au montage sont ignorés', async () => {
    const { enr, appels } = preparer()
    // Excalidraw appelle onChange dès le montage, puis au chargement des polices…
    enr.changement('1|#fff', () => 'normalisé 1')
    enr.changement('2|#fff', () => 'normalisé 2')
    await vi.advanceTimersByTimeAsync(10_000)
    expect(await enr.vider()).toBe(true)
    expect(appels).toEqual([])
    expect(enr.nonEnregistre).toBe(false)
  })

  it('après une interaction sans modification (sélection, zoom), rien n’est écrit', async () => {
    const { enr, appels } = preparer()
    enr.changement('1', () => 'scène')
    enr.interaction(() => 'scène')
    enr.changement('1', () => 'scène') // même signature : ignoré
    enr.changement('2', () => 'scène') // signature différente mais JSON identique
    await vi.advanceTimersByTimeAsync(10_000)
    expect(await enr.vider()).toBe(true)
    expect(appels).toEqual([])
  })

  it('revenir à l’état initial n’écrit rien', async () => {
    const { enr, appels } = preparer()
    enr.interaction(() => 'scène A')
    enr.changement('2', () => 'scène B')
    enr.changement('3', () => 'scène A')
    await vi.advanceTimersByTimeAsync(10_000)
    expect(appels).toEqual([])
  })
})

describe('EnregistreurDessin : enregistrement automatique', () => {
  it('écrit après le délai, avec la version chargée', async () => {
    const { enr, appels } = preparer()
    enr.interaction(() => 'scène A')
    enr.changement('2', () => 'scène B')
    expect(enr.nonEnregistre).toBe(true)
    await vi.advanceTimersByTimeAsync(1500)
    expect(appels).toEqual([])
    await vi.advanceTimersByTimeAsync(1000)
    expect(appels).toEqual([{ contenu: 'scène B', version: 'v0' }])
    expect(enr.etat.etat).toBe('enregistre')
  })

  it('sérialise une seule fois pendant une série de changements', async () => {
    const { enr, appels } = preparer()
    const serialiser = vi.fn(() => 'scène finale')
    enr.interaction(() => 'scène A')
    for (let i = 0; i < 50; i++) enr.changement(String(i), serialiser)
    await vi.advanceTimersByTimeAsync(5000)
    expect(serialiser).toHaveBeenCalledTimes(1)
    expect(appels).toHaveLength(1)
  })

  it('vider() écrit immédiatement ce qui est en attente (quitter le dessin)', async () => {
    const { enr, appels } = preparer()
    enr.interaction(() => 'scène A')
    enr.changement('2', () => 'scène B')
    expect(await enr.vider()).toBe(true)
    expect(appels).toEqual([{ contenu: 'scène B', version: 'v0' }])
  })

  it('conserve la fin de ligne CRLF et le BOM du fichier', async () => {
    const crlf = '﻿{\r\n"type": "excalidraw"\r\n}'
    const { enr, appels } = preparer(crlf)
    enr.interaction(() => 'avant')
    enr.changement('2', () => '{\n"a": 1\n}')
    await enr.vider()
    expect(appels[0]?.contenu).toBe('﻿{\r\n"a": 1\r\n}')
  })

  it('conflit : plus aucune écriture', async () => {
    const ecrire = vi.fn<Ecrire>(async () => {
      throw new ErreurConflit('modifié ailleurs', 'v9')
    })
    const { enr } = preparer(DISQUE, ecrire)
    enr.interaction(() => 'A')
    enr.changement('2', () => 'B')
    expect(await enr.vider()).toBe(false)
    expect(enr.etat.etat).toBe('conflit')
    enr.changement('3', () => 'C')
    await vi.advanceTimersByTimeAsync(10_000)
    expect(ecrire).toHaveBeenCalledTimes(1)
  })

  it('arreter() annule ce qui est en attente', async () => {
    const { enr, appels } = preparer()
    enr.interaction(() => 'A')
    enr.changement('2', () => 'B')
    enr.arreter()
    await vi.advanceTimersByTimeAsync(10_000)
    expect(appels).toEqual([])
  })
})

/** Scène sérialisée comme le fait Excalidraw (serializeAsJSON). */
function scene(elements: Record<string, unknown>[], files: Record<string, unknown> = {}) {
  return JSON.stringify({ type: 'excalidraw', version: 2, source: 'https://x', elements, appState: { viewBackgroundColor: '#ffffff' }, files }, null, 2)
}
const rect = (x: number, version: number) => ({ id: 'r1', type: 'rectangle', x, y: 0, version, versionNonce: version * 7, updated: version * 1000 })

describe('EnregistreurDessin : modification annulée (Ctrl+Z)', () => {
  it('déplacer puis annuler : rien n’est écrit malgré les compteurs de version', async () => {
    const { enr, appels } = preparer()
    enr.interaction(() => scene([rect(10, 1)]))
    enr.changement('a', () => scene([rect(50, 2)]))
    await vi.advanceTimersByTimeAsync(500)
    enr.changement('b', () => scene([rect(10, 3)]))
    await vi.advanceTimersByTimeAsync(10_000)
    expect(await enr.vider()).toBe(true)
    expect(appels).toEqual([])
    expect(enr.etat.etat).toBe('enregistre')
  })

  it('ajouter puis annuler un élément (retiré de la sérialisation) : rien n’est écrit', async () => {
    const { enr, appels } = preparer()
    enr.interaction(() => scene([rect(10, 1)]))
    enr.changement('a', () => scene([rect(10, 1), { id: 'e2', type: 'ellipse', version: 1 }]))
    await vi.advanceTimersByTimeAsync(1500)
    enr.changement('b', () => scene([rect(10, 1)]))
    await vi.advanceTimersByTimeAsync(10_000)
    expect(appels).toEqual([])
  })

  it('une vraie modification après une annulation est écrite une seule fois', async () => {
    const { enr, appels } = preparer()
    enr.interaction(() => scene([rect(10, 1)]))
    enr.changement('a', () => scene([rect(50, 2)]))
    enr.changement('b', () => scene([rect(10, 3)]))
    enr.changement('c', () => scene([rect(80, 4)]))
    await vi.advanceTimersByTimeAsync(10_000)
    expect(appels).toHaveLength(1)
    expect(appels[0]?.contenu).toContain('"x": 80')
  })

  it('après un enregistrement, déplacer puis annuler n’écrit rien de plus', async () => {
    const { enr, appels } = preparer()
    enr.interaction(() => scene([]))
    enr.changement('a', () => scene([rect(10, 1)]))
    await vi.advanceTimersByTimeAsync(5000)
    expect(appels).toHaveLength(1)
    enr.changement('b', () => scene([rect(50, 2)]))
    await vi.advanceTimersByTimeAsync(500)
    enr.changement('c', () => scene([rect(10, 3)]))
    await vi.advanceTimersByTimeAsync(10_000)
    expect(await enr.vider()).toBe(true)
    expect(appels).toHaveLength(1)
    expect(enr.etat.etat).toBe('enregistre')
  })

  it('forme comparable : ignore version, versionNonce, updated et source, garde le reste', () => {
    expect(formeComparable(scene([rect(10, 1)]))).toBe(formeComparable(scene([rect(10, 9)])))
    expect(formeComparable(scene([rect(10, 1)]))).not.toBe(formeComparable(scene([rect(11, 1)])))
    expect(formeComparable(scene([rect(10, 1)], { f: { dataURL: 'data:a' } }))).not.toBe(formeComparable(scene([rect(10, 1)])))
    expect(formeComparable('pas du json')).toBe('pas du json')
  })
})

describe('EnregistreurDessin : images intégrées et taille maximale', () => {
  it('les images collées sont écrites dans le champ files du fichier', async () => {
    const { enr, appels } = preparer()
    const image = { id: 'img', type: 'image', fileId: 'f1', status: 'saved', version: 1 }
    const fichiers = { f1: { mimeType: 'image/png', id: 'f1', dataURL: 'data:image/png;base64,iVBORw0KGgo=', created: 1 } }
    enr.interaction(() => scene([]))
    enr.changement('a', () => scene([image], fichiers))
    await vi.advanceTimersByTimeAsync(5000)
    expect(appels).toHaveLength(1)
    const ecrit = JSON.parse(appels[0]?.contenu ?? '{}') as { files: Record<string, { dataURL: string }> }
    expect(ecrit.files.f1?.dataURL).toBe('data:image/png;base64,iVBORw0KGgo=')
  })

  it('dessin trop volumineux : rien n’est envoyé, message clair, pas de nouvel essai', async () => {
    const appels: string[] = []
    const ecrire: Ecrire = async (_c, texte) => {
      appels.push(texte)
      return 'v1'
    }
    const enr = new EnregistreurDessin('D/plan.excalidraw', DISQUE, 'v0', lireDessin(DISQUE).format, ecrire, () => {}, 1000, 1000, 5000, undefined, 100)
    enr.interaction(() => 'petit')
    enr.changement('a', () => 'é'.repeat(80)) // 160 octets > 100
    await vi.advanceTimersByTimeAsync(30_000)
    expect(appels).toEqual([])
    expect(enr.etat).toMatchObject({ etat: 'erreur', definitif: true })
    expect(enr.etat.message).toMatch(/au-delà de la limite/)
    expect(await enr.vider()).toBe(false)
    // Le dessin redevient assez petit : il est enregistré.
    enr.changement('b', () => 'court')
    await vi.advanceTimersByTimeAsync(5000)
    expect(appels).toEqual(['court'])
    expect(enr.etat.etat).toBe('enregistre')
  })

  it('refus 413 du serveur : erreur sans nouvel essai en boucle', async () => {
    const ecrire = vi.fn<Ecrire>(async () => {
      throw new ErreurApi('Fichier trop volumineux (10 Mio au plus).', 413)
    })
    const { enr } = preparer(DISQUE, ecrire)
    enr.interaction(() => 'A')
    enr.changement('2', () => 'B')
    await vi.advanceTimersByTimeAsync(60_000)
    expect(ecrire).toHaveBeenCalledTimes(1)
    expect(enr.etat).toMatchObject({ etat: 'erreur', definitif: true })
  })

  it('erreur réseau : nouvel essai automatique', async () => {
    let n = 0
    const ecrire = vi.fn<Ecrire>(async () => {
      if (++n === 1) throw new Error('réseau indisponible')
      return 'v1'
    })
    const { enr } = preparer(DISQUE, ecrire)
    enr.interaction(() => 'A')
    enr.changement('2', () => 'B')
    await vi.advanceTimersByTimeAsync(3000)
    expect(enr.etat.etat).toBe('erreur')
    expect(enr.etat.definitif).toBeUndefined()
    await vi.advanceTimersByTimeAsync(6000)
    expect(ecrire).toHaveBeenCalledTimes(2)
    expect(enr.etat.etat).toBe('enregistre')
  })

  it('conflit 409 : état « conflit », la version de l’utilisateur reste disponible', async () => {
    const ecrire = vi.fn<Ecrire>(async () => {
      throw new ErreurConflit('modifié ailleurs', 'v9')
    })
    const { enr } = preparer(DISQUE, ecrire)
    enr.interaction(() => 'A')
    enr.changement('2', () => '{\n"ma": "version"\n}')
    await vi.advanceTimersByTimeAsync(5000)
    expect(enr.etat.etat).toBe('conflit')
    expect(enr.contenuActuel()).toBe('{\n"ma": "version"\n}')
  })
})

describe('fichiers .excalidraw', () => {
  it('lecture : JSON valide, avec BOM, mélange de fins de ligne', () => {
    expect(lireDessin(DISQUE).donnees.source).toBe('obsidian')
    expect(lireDessin('﻿{"type":"excalidraw"}').format.bom).toBe(true)
    expect(lireDessin('{\r\n"elements": []\n}').format.fin).toBe('lf')
  })
  it('lecture : erreurs lisibles', () => {
    expect(() => lireDessin('pas du json')).toThrow('JSON illisible')
    expect(() => lireDessin('[1]')).toThrow("n'est pas un fichier Excalidraw valide")
    expect(() => lireDessin('{"type":"autre"}')).toThrow('type « autre »')
    expect(() => lireDessin('{"elements":3}')).toThrow('éléments illisibles')
  })
  it('nouveau dessin vide : JSON Excalidraw standard', () => {
    const d = JSON.parse(dessinVide()) as Record<string, unknown>
    expect(d).toMatchObject({ type: 'excalidraw', version: 2, elements: [], files: {} })
    expect(nomNouveauDessin(new Date(2026, 11, 14, 9, 5))).toBe('Sans titre 2026-12-14 09h05.excalidraw')
    expect(nomNouveauDessin(new Date(2026, 11, 14, 9, 5), 2)).toBe('Sans titre 2026-12-14 09h05 (2).excalidraw')
  })
  it('la source d’origine est conservée (pas l’adresse du serveur)', () => {
    const json = JSON.stringify({ type: 'excalidraw', version: 2, source: 'https://notes.exemple.fr', elements: [] }, null, 2)
    const r = JSON.parse(avecSource(json, 'obsidian')) as Record<string, unknown>
    expect(Object.keys(r)).toEqual(['type', 'version', 'source', 'elements'])
    expect(r.source).toBe('obsidian')
    expect((JSON.parse(avecSource(json, undefined)) as Record<string, unknown>).source).toBe('notes-app')
  })
})

describe('dessin piégé : aucun HTML arbitraire transmis à Excalidraw', () => {
  const piege = JSON.stringify({
    type: 'excalidraw',
    version: 2,
    elements: [
      { id: 'a', type: 'rectangle', customData: { x: 1 } },
      { id: 'b', type: 'iframe', customData: { generationData: { status: 'done', html: '<script>alert(1)</script>' } } },
      { id: 'c', type: 'iframe', customData: { generationData: { status: 'error', message: '<img src=x onerror=alert(1)>' } } },
      { id: 'd', type: 'embeddable', link: 'https://evil.example' },
      { id: 'e', type: 'text', text: 'ok' },
    ],
  })
  it('éléments iframe/embeddable retirés, customData supprimé partout', () => {
    const { donnees } = lireDessin(piege)
    expect(donnees.elements).toEqual([
      { id: 'a', type: 'rectangle' },
      { id: 'e', type: 'text', text: 'ok' },
    ])
    expect(JSON.stringify(donnees)).not.toMatch(/script|onerror|evil|customData/)
  })
  it('le filtrage ne provoque aucune écriture à l’ouverture', async () => {
    const { enr, appels } = preparer(piege)
    enr.changement('1', () => 'scène filtrée')
    await vi.advanceTimersByTimeAsync(10_000)
    expect(await enr.vider()).toBe(true)
    expect(appels).toEqual([])
  })
})

describe('liens des éléments de dessin', () => {
  const o = 'https://notes.exemple.fr'
  const ancre = (a: string) => (a.startsWith('#/') ? decodeURIComponent(a.slice(2)) : null)
  it.each([
    ['https://notes.exemple.fr/#/Dossier/N%C3%A9.md', { genre: 'note', chemin: 'Dossier/Né.md' }],
    ['https://exemple.org/page', { genre: 'externe', url: 'https://exemple.org/page' }],
    ['https://pirate.example/?u=https://notes.exemple.fr', { genre: 'externe', url: 'https://pirate.example/?u=https://notes.exemple.fr' }],
    ['https://notes.exemple.fr.pirate.example/#/N.md', { genre: 'externe', url: 'https://notes.exemple.fr.pirate.example/#/N.md' }],
    ['javascript:alert(1)', null],
    ['data:text/html,x', null],
    ['?element=abc', null],
    ['https://notes.exemple.fr/#/', null],
  ])('%s', (lien, attendu) => {
    expect(classerLienElement(lien, o, ancre)).toEqual(attendu)
  })
})

describe('dessin vide (ouverture en mode dessin sur téléphone)', () => {
  it('vide si aucun élément ou seulement des éléments supprimés', () => {
    expect(dessinNonVide(undefined)).toBe(false)
    expect(dessinNonVide([])).toBe(false)
    expect(dessinNonVide([{ id: 'a', isDeleted: true }])).toBe(false)
    expect(dessinNonVide([{ id: 'a', isDeleted: true }, { id: 'b' }])).toBe(true)
  })
})
