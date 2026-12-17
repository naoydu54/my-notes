import { describe, expect, it } from 'vitest'
import { resoudreTheme, THEMES } from './apparence'

describe('resoudreTheme', () => {
  it('« auto » suit l’appareil', () => {
    expect(resoudreTheme('auto', false).id).toBe('clair')
    expect(resoudreTheme('auto', true).id).toBe('sombre')
  })
  it('un thème choisi ne dépend pas de l’appareil', () => {
    expect(resoudreTheme('sepia', true).id).toBe('sepia')
    expect(resoudreTheme('noir', false).sombre).toBe(true)
  })
  it('valeur inconnue : comme « auto »', () => {
    expect(resoudreTheme('rose-fluo', true).id).toBe('sombre')
  })
  it('chaque thème a un nom', () => {
    for (const t of THEMES) expect(t.nom.length).toBeGreaterThan(0)
  })
})
