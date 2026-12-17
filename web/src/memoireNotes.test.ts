// @vitest-environment jsdom
import { afterEach, describe, expect, it } from 'vitest'
import { CLE_MODES } from './donneesLocales'
import { deplacerMemoiresNotes, memoriserMode, modeLectureMemorise } from './VueFichier'

afterEach(() => localStorage.clear())

describe('mode Lecture mémorisé : suit le renommage et le déplacement', () => {
  it('renommage d’une note', () => {
    memoriserMode('A/Note.md', true)
    deplacerMemoiresNotes('A/Note.md', 'A/Nouveau nom.md')
    expect(modeLectureMemorise('A/Nouveau nom.md')).toBe(true)
    expect(modeLectureMemorise('A/Note.md')).toBe(false)
  })
  it('déplacement d’un dossier : les notes qu’il contient suivent, pas les voisines', () => {
    memoriserMode('A/x.md', true)
    memoriserMode('A/B/y.md', true)
    memoriserMode('AB/z.md', true)
    deplacerMemoiresNotes('A', 'C/A')
    expect(JSON.parse(localStorage.getItem(CLE_MODES)!)).toEqual(['C/A/x.md', 'C/A/B/y.md', 'AB/z.md'])
  })
  it('rien à déplacer : stockage inchangé', () => {
    memoriserMode('X.md', true)
    const avant = localStorage.getItem(CLE_MODES)
    deplacerMemoiresNotes('Y.md', 'Z.md')
    expect(localStorage.getItem(CLE_MODES)).toBe(avant)
  })
})
