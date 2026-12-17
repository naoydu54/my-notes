import { describe, expect, it } from 'vitest'
import type { Noeud } from './api'
import { appliquerOrdre, deplacerDeplies, depotPossible, listeOrdre, placer, destinationsPossibles, listeDossiers, sansCaches, trouver } from './arbre'

const f = (chemin: string): Noeud => ({ nom: chemin.split('/').pop() ?? '', chemin, type: 'fichier' })
const d = (chemin: string, enfants: Noeud[]): Noeud => ({
  nom: chemin.split('/').pop() ?? '',
  chemin,
  type: 'dossier',
  enfants,
})

const racine = d('', [
  d('A', [d('A/B', [f('A/B/n.md')]), f('A/x.md')]),
  d('C', []),
  d('.trash', [f('.trash/vieux.md')]),
  f('racine.md'),
])

describe('arbre', () => {
  it('masque les éléments cachés', () => {
    expect(sansCaches(racine).enfants?.map((e) => e.nom)).toEqual(['A', 'C', 'racine.md'])
  })

  it('trouve un élément', () => {
    expect(trouver(racine, 'A/B/n.md')?.type).toBe('fichier')
    expect(trouver(racine, '')).toBe(racine)
    expect(trouver(racine, 'A/zz')).toBeNull()
  })

  it('liste les dossiers', () => {
    expect(listeDossiers(sansCaches(racine))).toEqual(['', 'A', 'A/B', 'C'])
  })

  it('destinations de déplacement', () => {
    const r = sansCaches(racine)
    // Un dossier ne peut aller ni en lui-même ni dans ses sous-dossiers ni rester où il est.
    expect(destinationsPossibles(r, 'A', '')).toEqual(['C'])
    expect(destinationsPossibles(r, 'A/x.md', 'A')).toEqual(['', 'A/B', 'C'])
  })

  it('suit les dossiers dépliés après un renommage', () => {
    expect([...deplacerDeplies(['A', 'A/B', 'C'], 'A', 'Z')]).toEqual(['Z', 'Z/B', 'C'])
  })
})

describe('depotPossible', () => {
  it('accepte un autre dossier ou la racine', () => {
    expect(depotPossible('A/note.md', 'B')).toBe(true)
    expect(depotPossible('A/note.md', '')).toBe(true)
    expect(depotPossible('A/B', 'C/D')).toBe(true)
    expect(depotPossible('Ab', 'A')).toBe(true)
  })
  it('refuse le dossier actuel', () => {
    expect(depotPossible('A/note.md', 'A')).toBe(false)
    expect(depotPossible('note.md', '')).toBe(false)
  })
  it("refuse de mettre un dossier dans lui-même ou dans un de ses sous-dossiers", () => {
    expect(depotPossible('A', 'A')).toBe(false)
    expect(depotPossible('A', 'A/B')).toBe(false)
    expect(depotPossible('A', 'A/B/C')).toBe(false)
    expect(depotPossible('A', 'AB')).toBe(true)
  })
})

describe('ordre manuel', () => {
  const dossier = (chemin: string, enfants: Noeud[]): Noeud => ({
    nom: chemin.split('/').pop() ?? '',
    chemin,
    type: 'dossier',
    enfants,
  })
  const racine = dossier('', [dossier('A', [f('A/x.md'), f('A/y.md'), f('A/z.md')]), f('b.md'), f('c.md')])
  const noms = (n: Noeud | null | undefined) => (n?.enfants ?? []).map((e) => e.nom)

  it("sans ordre, garde l'ordre du serveur", () => {
    expect(noms(appliquerOrdre(racine, {}))).toEqual(['A', 'b.md', 'c.md'])
  })
  it('met les éléments cités en premier, puis les autres', () => {
    const r = appliquerOrdre(racine, { '': ['c.md'], A: ['z.md', 'x.md'] })
    expect(noms(r)).toEqual(['c.md', 'A', 'b.md'])
    expect(noms(trouver(r, 'A'))).toEqual(['z.md', 'x.md', 'y.md'])
  })
  it('ignore les noms disparus et les doublons', () => {
    expect(noms(appliquerOrdre(racine, { '': ['fantome.md', 'b.md', 'b.md'] }))).toEqual(['b.md', 'A', 'c.md'])
  })
  it('ne lit pas de propriété héritée (dossier « constructor »)', () => {
    const r = dossier('', [dossier('constructor', [f('constructor/a.md')]), dossier('toString', [])])
    expect(noms(appliquerOrdre(r, {}))).toEqual(['constructor', 'toString'])
    expect(listeOrdre({}, 'constructor')).toBeUndefined()
    expect(listeOrdre({ constructor: ['a.md'] }, 'constructor')).toEqual(['a.md'])
  })
  it('place avant ou après une référence', () => {
    expect(placer(['a', 'b', 'c'], 'c', 'a', true)).toEqual(['c', 'a', 'b'])
    expect(placer(['a', 'b', 'c'], 'a', 'b', false)).toEqual(['b', 'a', 'c'])
    expect(placer(['a', 'b'], 'n', 'b', true)).toEqual(['a', 'n', 'b'])
    expect(placer(['a', 'b'], 'n', 'absent', true)).toEqual(['a', 'b', 'n'])
  })
})
