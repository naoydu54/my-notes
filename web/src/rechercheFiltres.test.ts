import { describe, expect, it } from 'vitest'
import {
  dateRelative,
  effacerFiltre,
  estTri,
  FILTRES_VIDES,
  filtresActifs,
  parametresRecherche,
  rechercheLancable,
  trierParNom,
} from './rechercheFiltres'

describe('parametresRecherche', () => {
  it.each([
    ['  réunion ', FILTRES_VIDES, { q: 'réunion' }],
    ['abc', { dossier: 'Été/Projets', etiquette: '', tri: 'pertinence' as const }, { q: 'abc', dossier: 'Été/Projets' }],
    ['', { dossier: '', etiquette: 'projet/x', tri: 'date' as const }, { q: '', etiquette: 'projet/x', tri: 'date' }],
    ['ab', { dossier: 'A', etiquette: 'b', tri: 'nom' as const }, { q: 'ab', dossier: 'A', etiquette: 'b', tri: 'nom' }],
  ])('%s %o', (q, f, attendu) => {
    expect(parametresRecherche(q, f)).toEqual(attendu)
  })
})

describe('rechercheLancable', () => {
  it.each([
    ['', FILTRES_VIDES, false],
    ['a', FILTRES_VIDES, false],
    [' ab ', FILTRES_VIDES, true],
    ['', { ...FILTRES_VIDES, etiquette: 'x' }, true],
    ['  ', { ...FILTRES_VIDES, etiquette: 'x' }, true],
    ['a', { ...FILTRES_VIDES, etiquette: 'x' }, false],
    ['', { ...FILTRES_VIDES, dossier: 'A' }, false],
  ])('%j %o → %s', (q, f, attendu) => {
    expect(rechercheLancable(q, f)).toBe(attendu)
  })
})

describe('filtres actifs', () => {
  it('liste et efface', () => {
    const f = { dossier: 'Été', etiquette: 'projet', tri: 'date' as const }
    expect(filtresActifs(f).map((x) => x.libelle)).toEqual(['Dans : Été', '#projet', 'Tri : plus récentes'])
    expect(filtresActifs(FILTRES_VIDES)).toEqual([])
    expect(effacerFiltre(f, 'etiquette')).toEqual({ dossier: 'Été', etiquette: '', tri: 'date' })
    expect(effacerFiltre(f, 'tri')).toEqual({ dossier: 'Été', etiquette: 'projet', tri: 'pertinence' })
  })
  it('estTri', () => {
    expect(['pertinence', 'date', 'nom', 'taille', ''].map(estTri)).toEqual([true, true, true, false, false])
  })
})

describe('dateRelative', () => {
  const maintenant = new Date(2026, 11, 15, 14, 30, 0)
  const il = (ms: number) => new Date(maintenant.getTime() - ms).toISOString()
  it.each([
    [il(10_000), "à l'instant"],
    [il(-30_000), "à l'instant"],
    [il(5 * 60_000), 'il y a 5 min'],
    [il(3 * 3_600_000), 'il y a 3 h'],
    [new Date(2026, 11, 14, 9, 0).toISOString(), 'hier'],
    [new Date(2026, 11, 12, 9, 0).toISOString(), 'il y a 3 jours'],
    ['', ''],
    ['pas une date', ''],
  ])('%s → %s', (iso, attendu) => {
    expect(dateRelative(iso, maintenant)).toBe(attendu)
  })
  it('au-delà d’une semaine : date courte', () => {
    expect(dateRelative(new Date(2026, 10, 2, 9, 0).toISOString(), maintenant)).toMatch(/^2 nov/)
    expect(dateRelative(new Date(2025, 0, 5, 9, 0).toISOString(), maintenant)).toMatch(/2025$/)
  })
})

describe('tri « Nom » des résultats', () => {
  const r = (chemin: string) => ({ chemin, nom: chemin.split('/').pop()! })
  const noms = (l: { nom: string }[]) => l.map((x) => x.nom)
  it('sans l’extension : « Test éditeur » avant « Test éditeur (conflit…) »', () => {
    const l = [r('Test éditeur (conflit 2026-12-15 10.00).md'), r('Test éditeur.md')]
    expect(noms(trierParNom(l, 'fr'))).toEqual(['Test éditeur.md', 'Test éditeur (conflit 2026-12-15 10.00).md'])
  })
  it('ordre naturel, sans casse ni accents', () => {
    const l = [r('note 10.md'), r('Note 2.md'), r('école.md'), r('Ecole b.md'), r('zèbre.md'), r('Arbre.md')]
    expect(noms(trierParNom(l, 'fr'))).toEqual(['Arbre.md', 'école.md', 'Ecole b.md', 'Note 2.md', 'note 10.md', 'zèbre.md'])
  })
  it('selon la langue choisie (allemand : ä comme a)', () => {
    const l = [r('Zug.md'), r('Äpfel.md'), r('Birne.md')]
    expect(noms(trierParNom(l, 'de'))).toEqual(['Äpfel.md', 'Birne.md', 'Zug.md'])
  })
  it('à égalité de nom, le chemin départage ; la liste d’origine n’est pas modifiée', () => {
    const l = [r('B/Note.md'), r('A/Note.md')]
    expect(trierParNom(l, 'en').map((x) => x.chemin)).toEqual(['A/Note.md', 'B/Note.md'])
    expect(l[0]!.chemin).toBe('B/Note.md')
  })
})
