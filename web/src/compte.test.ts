import { describe, expect, it } from 'vitest'
import { identifiantValide, jetonDuFragment, portParDefaut, problemeNouveauMotDePasse } from './compte'

describe('compte', () => {
  it('vérifie un nouveau mot de passe', () => {
    expect(problemeNouveauMotDePasse('court', 'court')).toBe('compte.motDePasseCourt')
    expect(problemeNouveauMotDePasse('phrase de passe', 'phrase de pass')).toBe('compte.confirmationDifferente')
    expect(problemeNouveauMotDePasse('phrase de passe', 'phrase de passe')).toBeNull()
    // Caractères (pas unités UTF-16) : 12 émojis suffisent.
    expect(problemeNouveauMotDePasse('🙂'.repeat(12), '🙂'.repeat(12))).toBeNull()
  })

  it('vérifie un identifiant', () => {
    expect(identifiantValide('moi')).toBe(true)
    expect(identifiantValide('  moi  ')).toBe(true)
    expect(identifiantValide('')).toBe(false)
    expect(identifiantValide('moi toi')).toBe(false)
    expect(identifiantValide('a'.repeat(65))).toBe(false)
  })

  it('lit le jeton du lien de récupération', () => {
    const j = 'A'.repeat(43)
    expect(jetonDuFragment('#recuperation=' + j)).toBe(j)
    expect(jetonDuFragment('#recuperation=court')).toBeNull()
    expect(jetonDuFragment('#autre=' + j)).toBeNull()
    expect(jetonDuFragment('')).toBeNull()
    expect(jetonDuFragment('#recuperation=' + j + '&x=1')).toBeNull()
  })

  it('propose le port selon la sécurité', () => {
    expect(portParDefaut('tls')).toBe(465)
    expect(portParDefaut('starttls')).toBe(587)
    expect(portParDefaut('aucune')).toBe(25)
  })
})
