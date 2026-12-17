import { describe, expect, it } from 'vitest'
import { cheminNouvelleNote } from './chemins'
import { decouperLien, genreIntegration, largeurDemandee, texteLien } from './liens'

describe('decouperLien', () => {
  it.each([
    ['Note', { cible: 'Note', sousPartie: '', alias: null }],
    ['Dossier/Note#Titre|Alias', { cible: 'Dossier/Note', sousPartie: 'Titre', alias: 'Alias' }],
    ['#Titre', { cible: '', sousPartie: 'Titre', alias: null }],
    ['img.png|300', { cible: 'img.png', sousPartie: '', alias: '300' }],
    ['Note#^bloc', { cible: 'Note', sousPartie: '^bloc', alias: null }],
  ])('%s', (interieur, attendu) => {
    expect(decouperLien(interieur)).toEqual(attendu)
  })
})

describe('largeurDemandee', () => {
  it('nombre ou dimensions, sinon null', () => {
    expect(largeurDemandee('300')).toBe(300)
    expect(largeurDemandee('300x200')).toBe(300)
    expect(largeurDemandee('légende')).toBeNull()
    expect(largeurDemandee(null)).toBeNull()
    expect(largeurDemandee('0')).toBeNull()
  })
})

describe('texteLien : chemin le plus court non ambigu', () => {
  const fichiers = ['Accueil.md', 'A/Note.md', 'B/Note.md', 'images/photo.png', 'Unique/Été.md', 'D/x.excalidraw']
  it('nom seul s’il est unique', () => {
    expect(texteLien('Accueil.md', fichiers)).toBe('Accueil')
    expect(texteLien('images/photo.png', fichiers)).toBe('photo.png')
    expect(texteLien('Unique/Été.md', fichiers)).toBe('Été')
    expect(texteLien('D/x.excalidraw', fichiers)).toBe('x.excalidraw')
  })
  it('chemin complet en cas d’homonymes (casse et accents ignorés)', () => {
    expect(texteLien('A/Note.md', fichiers)).toBe('A/Note')
    expect(texteLien('Unique/Été.md', [...fichiers, 'Autre/été.md'])).toBe('Unique/Été')
    expect(texteLien('Unique/Été.md', [...fichiers, 'Autre/Été.md'])).toBe('Unique/Été')
  })
})

describe('genreIntegration', () => {
  it.each([
    ['a.png', 'image'],
    ['a.JPEG', 'image'],
    ['a.drawio.svg', 'drawio'],
    ['a.excalidraw', 'dessin'],
    ['a.pdf', 'pdf'],
    ['a.md', 'note'],
    ['a.zip', 'autre'],
  ])('%s → %s', (c, g) => {
    expect(genreIntegration(c)).toBe(g)
  })
})

describe('cheminNouvelleNote', () => {
  it.each([
    ['Idée', 'Dossier/Source.md', 'Dossier/Idée.md'],
    ['Idée', 'Source.md', 'Idée.md'],
    ['Projets/Idée', 'Dossier/Source.md', 'Projets/Idée.md'],
    ['/Projets/Idée', 'Dossier/Source.md', 'Projets/Idée.md'],
    ['./Idée', 'Dossier/Source.md', 'Dossier/Idée.md'],
    ['Version 1.2', 'S.md', 'Version 1.2.md'],
    ['Idée.md', 'S.md', 'Idée.md'],
  ])('%s depuis %s → %s', (cible, depuis, attendu) => {
    expect(cheminNouvelleNote(cible, depuis)).toBe(attendu)
  })
  it.each(['../Hors', 'a/../b', 'photo.png', '.cache', 'a|b'])('%s refusé', (cible) => {
    expect(cheminNouvelleNote(cible, 'D/S.md')).toBeNull()
  })
})
