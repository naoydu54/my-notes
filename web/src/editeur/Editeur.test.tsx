// @vitest-environment jsdom
import { EditorView } from '@codemirror/view'
import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { detecterFormat, versAffichage, versDisque } from '../finsDeLigne'
import { Editeur, type ActionsEditeurCompletes } from './Editeur'

;(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true

const actions: ActionsEditeurCompletes = {
  avis: () => {},
  nouveauDessin: async () => null,
  nouveauDiagramme: async () => null,
  choisirImages: async () => [],
  prendrePhoto: async () => [],
  televerserFichiers: async () => [],
  ouvrirLien: () => {},
}

let demonter: (() => void) | null = null
afterEach(() => {
  demonter?.()
  demonter = null
})

function monter(texte: string, onModifie: (t: string) => void, a: ActionsEditeurCompletes = actions) {
  const hote = document.createElement('div')
  document.body.append(hote)
  const racine = createRoot(hote)
  act(() => {
    racine.render(
      <Editeur texteInitial={texte} onModifie={onModifie} actions={a} fichiers={() => []} etiquette="Essai" />,
    )
  })
  demonter = () => {
    act(() => racine.unmount())
    hote.remove()
  }
  const ombre = hote.querySelector('.editeur-cm')!.shadowRoot!
  const vue = EditorView.findFromDOM(ombre.querySelector('.cm-editor') as HTMLElement)!
  return { vue, ombre }
}

describe('Editeur (CodeMirror dans un shadow DOM)', () => {
  it('ouvrir puis fermer : aucune modification signalée, document identique', () => {
    const contenu = '﻿---\r\ntitre: x\r\n---\r\n# Titre\r\n**gras** [[Lien|alias]]\r\n- [ ] tâche\r\n'
    const format = detecterFormat(contenu)
    const affiche = versAffichage(contenu, format)
    const onModifie = vi.fn()
    const { vue } = monter(affiche, onModifie)
    // Déplacements du curseur : les décorations changent, pas le document.
    for (let p = 0; p <= affiche.length; p += 3) act(() => vue.dispatch({ selection: { anchor: p } }))
    expect(onModifie).not.toHaveBeenCalled()
    expect(vue.state.doc.toString()).toBe(affiche)
    expect(versDisque(vue.state.doc.toString(), format)).toBe(contenu)
  })

  it('le texte transmis est exactement le contenu du document', () => {
    const onModifie = vi.fn()
    const { vue } = monter('a\n', onModifie)
    act(() => vue.dispatch({ changes: { from: 2, insert: '  **b**\t\n' } }))
    expect(onModifie).toHaveBeenLastCalledWith('a\n  **b**\t\n')
  })

  it('les styles passent par des feuilles construites (aucune balise <style> dans la page)', () => {
    const { ombre } = monter('x', () => {})
    expect(document.querySelectorAll('style')).toHaveLength(0)
    expect(ombre.querySelectorAll('style')).toHaveLength(0)
  })

  it('cliquer sur une case ne modifie que la case', () => {
    const onModifie = vi.fn()
    const { vue, ombre } = monter('intro\n- [ ] tâche', onModifie)
    const c = ombre.querySelector<HTMLInputElement>('input.cm-case')
    expect(c).not.toBeNull()
    act(() => {
      c!.dispatchEvent(new MouseEvent('mousedown', { bubbles: true, button: 0 }))
    })
    expect(vue.state.doc.toString()).toBe('intro\n- [x] tâche')
  })

  it('coller une capture : envoi puis insertion de ![[nom]] à la position du curseur', async () => {
    let finir: (liens: string[]) => void = () => {}
    const televerserFichiers = vi.fn(() => new Promise<string[]>((r) => (finir = r)))
    const onModifie = vi.fn()
    const { vue } = monter('avant après', onModifie, { ...actions, televerserFichiers })
    act(() => vue.dispatch({ selection: { anchor: 6 } }))
    const capture = new File([new Uint8Array([0x89, 0x50])], 'image.png', { type: 'image/png' })
    const evt = new Event('paste', { bubbles: true, cancelable: true })
    Object.defineProperty(evt, 'clipboardData', { value: { files: [capture], getData: () => '' } })
    act(() => {
      vue.contentDOM.dispatchEvent(evt)
    })
    expect(evt.defaultPrevented).toBe(true)
    expect(televerserFichiers).toHaveBeenCalledWith([capture])
    expect(onModifie).not.toHaveBeenCalled() // rien n'est écrit pendant l'envoi
    // L'utilisateur continue à écrire avant le point d'insertion.
    act(() => vue.dispatch({ changes: { from: 0, insert: '> ' } }))
    await act(async () => {
      finir(['Capture 2026-12-15 à 09.05.07.png'])
      await Promise.resolve()
    })
    expect(vue.state.doc.toString()).toBe('> avant ![[Capture 2026-12-15 à 09.05.07.png]]après')
  })

  it('coller du texte (même accompagné d’une image) garde le comportement normal', () => {
    const televerserFichiers = vi.fn(async () => [])
    const { vue } = monter('x', () => {}, { ...actions, televerserFichiers })
    const evt = new Event('paste', { bubbles: true, cancelable: true })
    Object.defineProperty(evt, 'clipboardData', {
      value: { files: [new File(['x'], 'image.png', { type: 'image/png' })], getData: () => 'Bonjour' },
    })
    act(() => {
      vue.contentDOM.dispatchEvent(evt)
    })
    expect(televerserFichiers).not.toHaveBeenCalled()
  })
})
