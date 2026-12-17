// @vitest-environment jsdom
import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { afterEach, beforeEach, describe, expect, it } from 'vitest'
import { Reglages } from '../Reglages'
import {
  CATALOGUES,
  choisirLangue,
  choixLangue,
  CLE_LANGUE,
  fixerLangueCourante,
  formePlurielle,
  LANGUES,
  langueCourante,
  langueNavigateur,
  traduire,
  type Cle,
} from './index'
import { fr } from './fr'
import type { Message } from './types'

// React : rendu synchrone avec act() hors de React Testing Library.
;(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true

/** Variables `{x}` d'un texte ; les variables de modèle `{{x}}` (texte littéral) sont ignorées. */
function variables(m: Message): string[] {
  const textes = typeof m === 'string' ? [m] : [m.un, m.autre]
  const res = new Set<string>()
  for (const texte of textes) {
    for (const v of texte.matchAll(/(?<!\{)\{(\w+)\}(?!\})/g)) res.add(v[1] ?? '')
  }
  return [...res].sort()
}

const cles = Object.keys(fr) as Cle[]

describe('catalogues', () => {
  it('ont exactement les mêmes clés dans les quatre langues', () => {
    for (const l of LANGUES) expect(Object.keys(CATALOGUES[l]).sort()).toEqual([...cles].sort())
  })

  it('aucun texte vide', () => {
    for (const l of LANGUES) {
      for (const c of cles) {
        const m = CATALOGUES[l][c]
        const textes = typeof m === 'string' ? [m] : [m.un, m.autre]
        for (const t of textes) expect(t.trim(), `${l} ${c}`).not.toBe('')
      }
    }
  })

  it('mêmes variables {x} et même forme (simple ou plurielle) que le français', () => {
    for (const l of LANGUES) {
      for (const c of cles) {
        const ref = fr[c] as Message
        const m = CATALOGUES[l][c]
        expect(typeof m, `${l} ${c}`).toBe(typeof ref)
        expect(variables(m), `${l} ${c}`).toEqual(variables(ref))
      }
    }
  })

  it('un texte pluriel utilise {n}', () => {
    for (const c of cles) {
      const m = fr[c] as Message
      if (typeof m !== 'string') expect(variables(m), c).toContain('n')
    }
  })
})

describe('pluriels', () => {
  it('français : 0 et 1 au singulier', () => {
    expect(formePlurielle('fr', 0)).toBe('un')
    expect(formePlurielle('fr', 1)).toBe('un')
    expect(formePlurielle('fr', 2)).toBe('autre')
    expect(traduire('fr', 'dialogues.nNotes', { n: 0 })).toBe('0 note')
    expect(traduire('fr', 'dialogues.nNotes', { n: 1 })).toBe('1 note')
    expect(traduire('fr', 'dialogues.nNotes', { n: 3 })).toBe('3 notes')
  })

  it('anglais, espagnol, allemand : seul 1 est au singulier', () => {
    for (const l of ['en', 'es', 'de'] as const) {
      expect(formePlurielle(l, 0)).toBe('autre')
      expect(formePlurielle(l, 1)).toBe('un')
      expect(formePlurielle(l, 2)).toBe('autre')
    }
    expect(traduire('en', 'dialogues.nNotes', { n: 0 })).toBe('0 notes')
    expect(traduire('en', 'dialogues.nNotes', { n: 1 })).toBe('1 note')
    expect(traduire('es', 'dialogues.nNotes', { n: 0 })).toBe('0 notas')
    expect(traduire('es', 'dialogues.nNotes', { n: 1 })).toBe('1 nota')
    expect(traduire('de', 'dialogues.nNotes', { n: 1 })).toBe('1 Notiz')
    expect(traduire('de', 'dialogues.nNotes', { n: 2 })).toBe('2 Notizen')
  })

  it('remplace les variables et met les nombres en forme selon la langue', () => {
    expect(traduire('fr', 'dialogues.renommerNom', { nom: 'Été' })).toBe('Renommer « Été »')
    expect(traduire('en', 'dialogues.renommerNom', { nom: 'Été' })).toBe('Rename “Été”')
    expect(traduire('en', 'taches.tronque', { n: 3000 })).toContain('3,000')
    expect(traduire('de', 'taches.tronque', { n: 3000 })).toContain('3.000')
    // Variable absente : laissée telle quelle (visible plutôt que silencieuse).
    expect(traduire('fr', 'commun.introuvable')).toBe('Introuvable : {cible}')
  })
})

describe('langue automatique', () => {
  it('première langue du navigateur reconnue, sinon anglais', () => {
    expect(langueNavigateur(['fr-FR'])).toBe('fr')
    expect(langueNavigateur(['fr-CA', 'en'])).toBe('fr')
    expect(langueNavigateur(['de-AT'])).toBe('de')
    expect(langueNavigateur(['es-MX'])).toBe('es')
    expect(langueNavigateur(['nl-NL', 'es'])).toBe('es')
    expect(langueNavigateur(['ja-JP'])).toBe('en')
    expect(langueNavigateur(['frisian'])).toBe('en')
    expect(langueNavigateur([])).toBe('en')
  })
})

describe('choix de la langue', () => {
  beforeEach(() => localStorage.clear())
  afterEach(() => {
    localStorage.clear()
    fixerLangueCourante('fr')
  })

  it('enregistré sur l’appareil, appliqué à <html lang>, « auto » efface la clé', () => {
    choisirLangue('de')
    expect(localStorage.getItem(CLE_LANGUE)).toBe('de')
    expect(choixLangue()).toBe('de')
    expect(langueCourante()).toBe('de')
    expect(document.documentElement.lang).toBe('de')
    choisirLangue('auto')
    expect(localStorage.getItem(CLE_LANGUE)).toBeNull()
    expect(choixLangue()).toBe('auto')
    expect(langueCourante()).toBe(langueNavigateur())
  })

  it('valeur inconnue dans le stockage : automatique', () => {
    localStorage.setItem(CLE_LANGUE, 'klingon')
    expect(choixLangue()).toBe('auto')
  })
})

describe('changement à chaud', () => {
  let conteneur: HTMLDivElement
  beforeEach(() => {
    localStorage.clear()
    fixerLangueCourante('fr')
    conteneur = document.createElement('div')
    document.body.append(conteneur)
  })
  afterEach(() => {
    localStorage.clear()
    fixerLangueCourante('fr')
    document.body.replaceChildren()
  })

  it('les Réglages passent en anglais puis en allemand sans rechargement', () => {
    const racine = createRoot(conteneur)
    act(() => {
      racine.render(
        <Reglages prefs={{ ordre: {}, favoris: [] }} dossiers={[]} notes={[]} onEnregistrer={() => {}} onFermer={() => {}} />,
      )
    })
    const titre = () => document.getElementById('titre-dialogue')?.textContent
    const bouton = (texte: string) =>
      Array.from(document.querySelectorAll<HTMLButtonElement>('button[role="radio"]')).find((b) => b.textContent === texte)!
    const onglet = (id: string) => document.getElementById(`onglet-reglages-${id}`)!
    expect(titre()).toBe('Réglages')
    // Réglages en onglets : la langue a le sien.
    act(() => onglet('langue').click())
    expect(onglet('langue').getAttribute('aria-selected')).toBe('true')
    act(() => bouton('English').click())
    expect(titre()).toBe('Settings')
    expect(document.documentElement.lang).toBe('en')
    expect(bouton('English').getAttribute('aria-checked')).toBe('true')
    expect(onglet('journal').textContent).toContain('Journal and templates')
    act(() => onglet('journal').click())
    expect(document.body.textContent).toContain('Daily note')
    act(() => onglet('langue').click())
    act(() => bouton('Deutsch').click())
    expect(titre()).toBe('Einstellungen')
    act(() => racine.unmount())
  })
})
