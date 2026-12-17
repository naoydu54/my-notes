// @vitest-environment jsdom
import { describe, expect, it } from 'vitest'
import { afficherNote } from './integrations'

const ctx = (options = {}) => ({
  depuis: 'n.md',
  profondeur: 0,
  ancetres: new Set(['n.md']),
  lire: async () => '- [ ] intégrée',
  resoudre: async (c: string[]) => new Map(c.map((x) => [x, x === 'Autre' ? 'Autre.md' : x])),
  estAnnule: () => false,
  nettoyages: [],
  options,
})

describe('cases et étiquettes après assainissement', () => {
  it('les attributs utiles survivent ; les cases des notes intégrées restent inertes', async () => {
    const el = document.createElement('div')
    await afficherNote(el, '---\na: 1\n---\n- [x] fait #tag\n\n![[Autre]]', ctx({ lignesSource: true }))
    const cases = el.querySelectorAll<HTMLElement>('.case-tache')
    expect(cases).toHaveLength(2)
    expect(cases[0]?.dataset.ligne).toBe('4')
    expect(cases[0]?.getAttribute('role')).toBe('checkbox')
    expect(cases[0]?.getAttribute('aria-checked')).toBe('true')
    expect(cases[1]?.dataset.ligne).toBeUndefined()
    expect(el.querySelector<HTMLElement>('.etiquette')?.dataset.etiquette).toBe('tag')
  })
  it('page publique : image via l’adresse publique', async () => {
    const el = document.createElement('div')
    await afficherNote(el, '![[a b.png]] [[Autre]]', {
      ...ctx({ public: true }),
      urlBrut: (c: string) => `/api/public/J/brut?chemin=${encodeURIComponent(c)}`,
    })
    expect(el.querySelector('img')?.getAttribute('src')).toBe('/api/public/J/brut?chemin=a%20b.png')
    expect(el.querySelector('a')).toBeNull()
    expect(el.textContent).toContain('Autre')
  })
})
