// @vitest-environment jsdom
import { describe, expect, it } from 'vitest'
import { rendreMarkdown } from './rendu'
import { defilementPourLigne, ligneDePosition, ligneVisibleLecture, memeEndroit, positionDeLigne } from './positionLecture'

describe('position éditeur ↔ lecture', () => {
  it('lignes et positions', () => {
    const t = 'a\nbb\n\nccc'
    expect(ligneDePosition(t, 0)).toBe(1)
    expect(ligneDePosition(t, 2)).toBe(2)
    expect(ligneDePosition(t, t.length)).toBe(4)
    expect(positionDeLigne(t, 1)).toBe(0)
    expect(positionDeLigne(t, 4)).toBe(t.indexOf('ccc'))
    expect(positionDeLigne(t, 99)).toBe(t.indexOf('ccc'))
  })

  it('repères de lignes source sur les blocs (frontmatter compris)', () => {
    const html = rendreMarkdown('---\na: 1\n---\n# T\n\npara\n\n- x\n- y\n\n```\ncode\n```', new Map(), { lignesSource: true }).html
    const lignes = [...html.matchAll(/data-source-ligne="(\d+)"/g)].map((m) => Number(m[1]))
    expect(lignes).toEqual(expect.arrayContaining([4, 6, 8, 9, 11]))
    expect(rendreMarkdown('para').html).not.toContain('data-source-ligne')
  })

  /** Zone de lecture factice : blocs de 100 px de haut, défilée de `defile`. */
  function zone(lignes: number[], defile: number) {
    const d = document.createElement('div')
    d.scrollTop = defile
    Object.defineProperty(d, 'scrollTop', { value: defile, writable: true })
    d.getBoundingClientRect = () => ({ top: 0, bottom: 500 }) as DOMRect
    lignes.forEach((l, i) => {
      const p = document.createElement('p')
      p.setAttribute('data-source-ligne', String(l))
      p.getBoundingClientRect = () => ({ top: i * 100 - defile, bottom: (i + 1) * 100 - defile }) as DOMRect
      d.append(p)
    })
    return d
  }

  it('ligne visible en haut de la lecture, et défilement pour une ligne', () => {
    const d = zone([1, 3, 7, 12], 150)
    expect(ligneVisibleLecture(d)).toBe(3)
    expect(defilementPourLigne(d, 8)).toBe(200) // bloc de la ligne 7
    expect(defilementPourLigne(d, 1)).toBe(0)
  })

  it('retour à l’éditeur sans avoir défilé : position de l’éditeur gardée', () => {
    expect(memeEndroit([1, 3, 7, 12], 3, 5)).toBe(true)
    expect(memeEndroit([1, 3, 7, 12], 3, 7)).toBe(false)
    expect(memeEndroit([1, 3, 7, 12], 7, 5)).toBe(false)
    expect(memeEndroit([1, 3], 3, 40)).toBe(true)
  })
})
