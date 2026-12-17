// @vitest-environment jsdom
import { beforeEach, describe, expect, it } from 'vitest'
import { CLES_PERSONNELLES, effacerDonneesPersonnelles } from './donneesLocales'

const PREFERENCES_APPAREIL = {
  'notes.theme': 'sombre',
  'notes.largeurListe': '320',
  'notes.listeMasquee': '1',
  'notes.liensEntrantsOuvert': '1',
  'notes.favorisReplies': '0',
  'notes.recentsReplies': '1',
  'notes.tachesToutes': '1',
  'notes.reduirePhotos': '0',
  'notes.ongletsMultiples': '0',
}

describe('effacerDonneesPersonnelles', () => {
  beforeEach(() => localStorage.clear())

  it('efface les clés contenant des chemins de notes', () => {
    localStorage.setItem('notes.recents', JSON.stringify(['Perso/Journal intime.md']))
    localStorage.setItem('notes.dossiersDeplies', JSON.stringify(['Perso', 'Santé']))
    localStorage.setItem('notes.modesLecture', JSON.stringify(['Perso/Journal intime.md']))
    localStorage.setItem('notes.onglets', JSON.stringify({ panneaux: [{ onglets: [{ chemin: 'Perso/Journal intime.md' }], actif: 0 }] }))
    effacerDonneesPersonnelles()
    for (const cle of ['notes.recents', 'notes.dossiersDeplies', 'notes.modesLecture', 'notes.onglets']) {
      expect(localStorage.getItem(cle)).toBeNull()
    }
    expect(CLES_PERSONNELLES).toHaveLength(5)
  })

  it('garde les préférences d’appareil et les clés étrangères à l’application', () => {
    for (const [c, v] of Object.entries(PREFERENCES_APPAREIL)) localStorage.setItem(c, v)
    localStorage.setItem('autre.application', 'x')
    localStorage.setItem('notes.recents', '[]')
    effacerDonneesPersonnelles()
    for (const [c, v] of Object.entries(PREFERENCES_APPAREIL)) expect(localStorage.getItem(c)).toBe(v)
    expect(localStorage.getItem('autre.application')).toBe('x')
  })

  it('stockage indisponible : aucune erreur', () => {
    expect(() => effacerDonneesPersonnelles(null)).not.toThrow()
    expect(() =>
      effacerDonneesPersonnelles({
        removeItem: () => {
          throw new Error('refusé')
        },
      }),
    ).not.toThrow()
  })
})
