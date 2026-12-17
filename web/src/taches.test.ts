import { describe, expect, it } from 'vitest'
import { grouperTaches, ligneBasculee, texteTache } from './taches'

describe('tâches', () => {
  it('texte affiché sans puce ni case', () => {
    expect(texteTache('  - [ ] Acheter du pain')).toBe('Acheter du pain')
    expect(texteTache('1. [x] Fait')).toBe('Fait')
    expect(texteTache('- [ ]')).toBe('(tâche sans texte)')
  })
  it('seul le caractère de la case change', () => {
    expect(ligneBasculee('\t* [ ]  a [ ] b', true)).toBe('\t* [x]  a [ ] b')
    expect(ligneBasculee('2) [X] fini', false)).toBe('2) [ ] fini')
    expect(ligneBasculee('pas une tâche', true)).toBe('pas une tâche')
  })
  it('groupe par note et filtre les tâches faites', () => {
    const t = [
      { chemin: 'b.md', ligne: 3, texte: '- [ ] b3', cochee: false },
      { chemin: 'a.md', ligne: 9, texte: '- [x] a9', cochee: true },
      { chemin: 'b.md', ligne: 1, texte: '- [ ] b1', cochee: false },
      { chemin: 'a.md', ligne: 2, texte: '- [ ] a2', cochee: false },
    ]
    expect(grouperTaches(t, false).map(([c, l]) => [c, l.map((x) => x.ligne)])).toEqual([
      ['a.md', [2]],
      ['b.md', [1, 3]],
    ])
    expect(grouperTaches(t, true)[0]?.[1].map((x) => x.ligne)).toEqual([2, 9])
  })
})
