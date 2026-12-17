import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ErreurApi, ErreurConflit } from './api'
import { Enregistreur, type Ecrire, type InfoEtat } from './enregistreur'
import { detecterFormat, versAffichage } from './finsDeLigne'

interface Appel {
  chemin: string
  contenu: string
  version: string
}

function preparer(contenu: string, ecrire?: Ecrire) {
  const appels: Appel[] = []
  const etats: InfoEtat['etat'][] = []
  let n = 0
  const ecrireParDefaut: Ecrire = async (chemin, c, version) => {
    appels.push({ chemin, contenu: c, version })
    return `v${++n}`
  }
  const format = detecterFormat(contenu)
  const enr = new Enregistreur(
    'Dossier/Note.md',
    contenu,
    'v0',
    format,
    ecrire ?? ecrireParDefaut,
    (i) => etats.push(i.etat),
  )
  return { enr, appels, etats, affiche: versAffichage(contenu, format) }
}

beforeEach(() => {
  vi.useFakeTimers()
})
afterEach(() => {
  vi.useRealTimers()
})

describe('Enregistreur', () => {
  it('n’écrit rien si rien n’a changé', async () => {
    const { enr, appels, affiche } = preparer('a\r\nb\r\n')
    enr.modifier(affiche)
    await vi.advanceTimersByTimeAsync(5000)
    expect(await enr.vider()).toBe(true)
    expect(appels).toEqual([])
  })

  it('n’écrit rien si l’utilisateur revient au texte d’origine', async () => {
    const { enr, appels, affiche } = preparer('abc')
    enr.modifier(affiche + 'd')
    enr.modifier(affiche)
    await vi.advanceTimersByTimeAsync(5000)
    expect(appels).toEqual([])
    expect(enr.etat.etat).toBe('enregistre')
  })

  it('écrit 1 s après la dernière frappe, en conservant CRLF et BOM', async () => {
    const { enr, appels, affiche } = preparer('﻿a\r\nb\r\n')
    enr.modifier(affiche + 'c')
    await vi.advanceTimersByTimeAsync(500)
    enr.modifier(affiche + 'cd\n')
    await vi.advanceTimersByTimeAsync(900)
    expect(appels).toEqual([])
    await vi.advanceTimersByTimeAsync(200)
    expect(appels).toEqual([{ chemin: 'Dossier/Note.md', contenu: '﻿a\r\nb\r\ncd\r\n', version: 'v0' }])
    expect(enr.etat.etat).toBe('enregistre')
    expect(enr.versionActuelle).toBe('v1')
  })

  it('enchaîne les versions et n’envoie qu’une requête à la fois', async () => {
    let liberer: (v: string) => void = () => {}
    const appels: Appel[] = []
    const lent: Ecrire = (chemin, contenu, version) => {
      appels.push({ chemin, contenu, version })
      return new Promise((r) => (liberer = r))
    }
    const { enr } = preparer('', lent)
    enr.modifier('a')
    await vi.advanceTimersByTimeAsync(1000)
    expect(appels).toHaveLength(1)
    enr.modifier('ab')
    await vi.advanceTimersByTimeAsync(3000)
    expect(appels).toHaveLength(1) // la première écriture n'est pas finie
    liberer('v1')
    await vi.advanceTimersByTimeAsync(1000)
    expect(appels).toHaveLength(2)
    expect(appels[1]).toEqual({ chemin: 'Dossier/Note.md', contenu: 'ab', version: 'v1' })
    liberer('v2')
    await vi.advanceTimersByTimeAsync(0)
    expect(enr.etat.etat).toBe('enregistre')
  })

  it('vider() écrit immédiatement ce qui est en attente', async () => {
    const { enr, appels } = preparer('')
    enr.modifier('x')
    expect(await enr.vider()).toBe(true)
    expect(appels.map((a) => a.contenu)).toEqual(['x'])
    expect(enr.nonEnregistre).toBe(false)
  })

  it('passe en conflit sur un 409 et n’écrit plus', async () => {
    let n = 0
    const conflit: Ecrire = async () => {
      n++
      throw new ErreurConflit('Modifiée ailleurs', 'autre')
    }
    const { enr, etats } = preparer('a', conflit)
    enr.modifier('ab')
    await vi.advanceTimersByTimeAsync(1000)
    expect(enr.etat.etat).toBe('conflit')
    enr.modifier('abc')
    await vi.advanceTimersByTimeAsync(10000)
    expect(await enr.vider()).toBe(false)
    expect(n).toBe(1)
    expect(etats).toContain('conflit')
    expect(enr.contenuActuel()).toBe('abc')
  })

  it('signale un fichier disparu (404) comme un conflit', async () => {
    const { enr } = preparer('a', async () => {
      throw new ErreurApi('Introuvable', 404)
    })
    enr.modifier('ab')
    await vi.advanceTimersByTimeAsync(1000)
    expect(enr.etat).toMatchObject({ etat: 'conflit', disparu: true })
  })

  it('réessaie après une erreur réseau', async () => {
    let n = 0
    const instable: Ecrire = async () => {
      n++
      if (n === 1) throw new ErreurApi('Serveur injoignable', 0)
      return 'v9'
    }
    const { enr } = preparer('a', instable)
    enr.modifier('ab')
    await vi.advanceTimersByTimeAsync(1000)
    expect(enr.etat).toMatchObject({ etat: 'erreur', message: 'Serveur injoignable' })
    await vi.advanceTimersByTimeAsync(5000)
    expect(n).toBe(2)
    expect(enr.etat.etat).toBe('enregistre')
  })

  it('arreter() empêche toute écriture ultérieure', async () => {
    const { enr, appels } = preparer('a')
    enr.modifier('ab')
    enr.arreter()
    await vi.advanceTimersByTimeAsync(5000)
    expect(appels).toEqual([])
  })
})
