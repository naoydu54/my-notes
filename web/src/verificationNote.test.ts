import { describe, expect, it } from 'vitest'
import { deciderVerification, recalerPosition, type EtatVerification } from './verificationNote'

const base: EtatVerification = {
  versionDisque: 'v2',
  versionConnue: 'v1',
  nonEnregistre: false,
  occupe: false,
  saisieRecente: false,
  conflit: false,
}

describe('note modifiée ailleurs : décision après vérification', () => {
  it('même version : rien', () => {
    expect(deciderVerification({ ...base, versionDisque: 'v1' })).toBe('rien')
  })
  it('changée, rien en attente ici : rechargement silencieux', () => {
    expect(deciderVerification(base)).toBe('recharger')
  })
  it('changée avec des modifications locales : conflit tout de suite', () => {
    expect(deciderVerification({ ...base, nonEnregistre: true })).toBe('conflit')
  })
  it('pendant la saisie ou une écriture : on attend (jamais de rechargement pendant la frappe)', () => {
    expect(deciderVerification({ ...base, saisieRecente: true })).toBe('attendre')
    expect(deciderVerification({ ...base, occupe: true, nonEnregistre: true })).toBe('attendre')
  })
  it('déjà en conflit : rien de plus', () => {
    expect(deciderVerification({ ...base, conflit: true, nonEnregistre: true })).toBe('rien')
  })
})

describe('recalerPosition', () => {
  const ancien = 'Intro.\nmilieu\nfin du texte'
  const nouveau = 'Intro. AJOUT\nmilieu\nfin du texte'
  it('garde une position située avant la modification', () => {
    expect(recalerPosition(ancien, nouveau, 3)).toBe(3)
  })
  it('décale une position située après la modification', () => {
    const pos = ancien.indexOf('fin')
    expect(recalerPosition(ancien, nouveau, pos)).toBe(nouveau.indexOf('fin'))
  })
  it('ramène au début de la modification une position qui était dedans', () => {
    expect(recalerPosition('abcXYZdef', 'abcdef', 5)).toBe(3)
  })
  it('reste dans les bornes', () => {
    expect(recalerPosition('abcdef', 'ab', 6)).toBe(2)
    expect(recalerPosition('', 'abc', 0)).toBe(0)
  })
})
