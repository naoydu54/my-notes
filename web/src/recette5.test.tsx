// @vitest-environment jsdom
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { fixerLangueCourante } from './i18n'
import { rendreMarkdown } from './lecture/rendu'
import { MenuUtilisateur } from './MenuUtilisateur'
import { Recherche } from './Recherche'

;(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true

let racine: Root | null = null
const monter = (element: React.ReactElement) => {
  const conteneur = document.createElement('div')
  document.body.appendChild(conteneur)
  racine = createRoot(conteneur)
  act(() => racine!.render(element))
  return conteneur
}

beforeEach(() => fixerLangueCourante('fr'))
afterEach(() => {
  act(() => racine?.unmount())
  racine = null
  document.body.innerHTML = ''
  vi.unstubAllGlobals()
})

describe('Recherche : la liste de résultats ne capture pas le clic suivant', () => {
  it('un clic ailleurs (ex. « Aujourd’hui ») ferme la liste ET atteint sa cible du premier coup', () => {
    // La recherche ne répond jamais : seul l'affichage de la liste compte ici.
    vi.stubGlobal('fetch', () => new Promise(() => {}))
    let clics = 0
    const conteneur = monter(
      <div>
        <Recherche onOuvrir={() => {}} dossiers={[]} />
        <button type="button" id="aujourdhui" onClick={() => clics++}>
          Aujourd'hui
        </button>
      </div>,
    )
    const champ = conteneur.querySelector<HTMLInputElement>('#champ-recherche')!
    act(() => {
      const fixer = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!
      fixer.call(champ, 'essai')
      champ.dispatchEvent(new Event('input', { bubbles: true }))
    })
    expect(conteneur.querySelector('.resultats')).not.toBeNull()
    const bouton = conteneur.querySelector<HTMLButtonElement>('#aujourdhui')!
    act(() => {
      bouton.dispatchEvent(new PointerEvent('pointerdown', { bubbles: true }))
      bouton.click()
    })
    expect(clics).toBe(1)
    expect(conteneur.querySelector('.resultats')).toBeNull()
  })
})

describe('Menu du compte : navigation au clavier', () => {
  it('flèches haut/bas, Début/Fin d’un élément à l’autre', () => {
    const conteneur = monter(
      <MenuUtilisateur utilisateur="moi" onDeconnecter={() => {}} onRaccourcis={() => {}} onReglages={() => {}} onPartages={() => {}} />,
    )
    act(() => conteneur.querySelector<HTMLButtonElement>('.bouton-utilisateur')!.click())
    const elements = [...conteneur.querySelectorAll<HTMLButtonElement>('[role="menuitem"]')]
    expect(elements.length).toBeGreaterThan(2)
    const menu = conteneur.querySelector<HTMLElement>('[role="menu"]')!
    const touche = (key: string) => act(() => void document.activeElement!.dispatchEvent(new KeyboardEvent('keydown', { key, bubbles: true })))
    elements[0]!.focus()
    touche('ArrowDown')
    expect(document.activeElement).toBe(elements[1])
    touche('ArrowUp')
    touche('ArrowUp')
    expect(document.activeElement).toBe(elements[elements.length - 1])
    touche('Home')
    expect(document.activeElement).toBe(elements[0])
    touche('End')
    expect(document.activeElement).toBe(elements[elements.length - 1])
    expect(menu.contains(document.activeElement)).toBe(true)
  })
})

describe('Lecture : retours à la ligne simples comme Obsidian', () => {
  it('une ligne simple reste une ligne (pas de fusion dans le paragraphe)', () => {
    const { html } = rendreMarkdown('ligne un\nligne deux')
    expect(html).toMatch(/ligne un<br\s*\/?>\s*ligne deux/)
  })
})
