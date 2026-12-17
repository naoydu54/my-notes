// @vitest-environment jsdom
import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { MotDePasseOublie, PremiereInstallation } from './Compte'
import { fixerLangueCourante } from './i18n'

;(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true

function saisir(champ: HTMLInputElement, valeur: string) {
  const setter = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')?.set
  setter?.call(champ, valeur)
  champ.dispatchEvent(new Event('input', { bubbles: true }))
}

const attendre = () => act(async () => new Promise((r) => setTimeout(r, 0)))

describe('Compte', () => {
  afterEach(() => {
    document.body.innerHTML = ''
    vi.unstubAllGlobals()
    fixerLangueCourante('fr')
  })

  it('installation : vérifie la saisie, envoie, montre la clé une fois, puis termine', async () => {
    const appels: { url: string; corps: unknown }[] = []
    vi.stubGlobal('fetch', (url: string, init: RequestInit) => {
      appels.push({ url, corps: init.body ? JSON.parse(init.body as string) : null })
      return Promise.resolve(
        new Response(JSON.stringify({ connecte: true, utilisateur: 'moi', cleRecuperation: 'ABCD-EFGH-JKMN-PQRS-TUVW-XYZ2' }), { status: 200 }),
      )
    })
    const conteneur = document.createElement('div')
    document.body.appendChild(conteneur)
    let fin: unknown = null
    act(() => createRoot(conteneur).render(<PremiereInstallation totp={false} onTermine={(r) => (fin = r)} />))
    // Ni code d'installation ni texte propre à un NAS : identifiant + mot de passe + confirmation.
    expect(conteneur.textContent).not.toMatch(/Container Manager|DSM|code d'installation/i)
    const champs = [...conteneur.querySelectorAll('input')]
    expect(champs).toHaveLength(3)
    saisir(champs[0]!, 'moi')
    saisir(champs[1]!, 'phrase de passe solide')
    saisir(champs[2]!, 'phrase de passe autre')
    act(() => conteneur.querySelector('form')!.requestSubmit())
    expect(conteneur.textContent).toContain('différents')
    expect(appels).toHaveLength(0)
    saisir(champs[2]!, 'phrase de passe solide')
    act(() => conteneur.querySelector('form')!.requestSubmit())
    await attendre()
    expect(appels[0]).toEqual({ url: '/api/installation', corps: { identifiant: 'moi', motDePasse: 'phrase de passe solide' } })
    // Clé affichée ; « Continuer » attend la case « J'ai noté ma clé ».
    expect((conteneur.querySelector('.cle-recuperation input:not([type])') as HTMLInputElement).value).toBe('ABCD-EFGH-JKMN-PQRS-TUVW-XYZ2')
    const continuer = [...conteneur.querySelectorAll('button')].find((b) => b.textContent === 'Continuer')!
    expect(continuer.disabled).toBe(true)
    act(() => (conteneur.querySelector('input[type=checkbox]') as HTMLInputElement).click())
    act(() => continuer.click())
    // Étape e-mail facultative : « Plus tard ».
    act(() => [...conteneur.querySelectorAll('button')].find((b) => b.textContent === 'Plus tard')!.click())
    expect(fin).toMatchObject({ connecte: true, utilisateur: 'moi' })
    expect((fin as { cleRecuperation?: string }).cleRecuperation).toBeUndefined()
  })

  it('mot de passe oublié : demande de lien par e-mail', async () => {
    vi.stubGlobal('fetch', () => Promise.resolve(new Response('{"ok":true}', { status: 200 })))
    const conteneur = document.createElement('div')
    document.body.appendChild(conteneur)
    act(() => createRoot(conteneur).render(<MotDePasseOublie onConnecte={() => {}} onRetour={() => {}} />))
    act(() => [...conteneur.querySelectorAll('button')].find((b) => b.textContent === 'Recevoir un lien par e-mail')!.click())
    await attendre()
    expect(conteneur.textContent).toContain('15 minutes')
  })
})
