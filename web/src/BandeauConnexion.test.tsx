// @vitest-environment jsdom
import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { afterEach, describe, expect, it } from 'vitest'
import { BandeauConnexion } from './BandeauConnexion'
import { fixerLangueCourante } from './i18n'

;(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true

describe('BandeauConnexion', () => {
  afterEach(() => {
    document.body.innerHTML = ''
    fixerLangueCourante('fr')
  })

  const afficher = (resultat: Parameters<typeof BandeauConnexion>[0]['resultat'], onFermer = () => {}) => {
    const conteneur = document.createElement('div')
    document.body.appendChild(conteneur)
    const racine = createRoot(conteneur)
    act(() => racine.render(<BandeauConnexion resultat={resultat} onFermer={onFermer} />))
    return { conteneur, racine }
  }

  it('affiche la dernière connexion et les échecs en évidence ; se referme', () => {
    fixerLangueCourante('fr')
    let ferme = false
    const il = new Date(Date.now() - 3 * 86400_000).toISOString()
    const { conteneur, racine } = afficher(
      {
        connecte: true,
        totp: false,
        precedente: { date: il, systeme: 'iPhone', navigateur: 'Safari', ip: '203.0.113.x', methode: 'cle-acces' },
        echecs: { nombre: 4, dernier: new Date().toISOString(), ip: '192.0.2.x' },
      },
      () => {
        ferme = true
      },
    )
    const texte = conteneur.textContent ?? ''
    expect(texte).toContain('Dernière connexion : il y a 3 jours, iPhone · Safari')
    expect(conteneur.querySelector('.avec-echecs strong')?.textContent).toMatch(/^4 tentatives échouées/)
    act(() => conteneur.querySelector<HTMLButtonElement>('button')?.click())
    expect(ferme).toBe(true)
    act(() => racine.unmount())
  })

  it('en anglais, sans échec : pas de mise en évidence', () => {
    fixerLangueCourante('en')
    const { conteneur, racine } = afficher({
      connecte: true,
      totp: false,
      precedente: { date: new Date(Date.now() - 2 * 3600_000).toISOString(), systeme: 'Windows', navigateur: 'Chrome', ip: '', methode: 'mot-de-passe' },
      echecs: null,
    })
    expect(conteneur.textContent).toContain('Last sign-in: 2 hours ago, Windows · Chrome')
    expect(conteneur.querySelector('.avec-echecs')).toBeNull()
    act(() => racine.unmount())
  })

  it('rien à afficher : aucun élément', () => {
    const { conteneur, racine } = afficher({ connecte: true, totp: false, precedente: null, echecs: null })
    expect(conteneur.innerHTML).toBe('')
    act(() => racine.unmount())
  })
})
