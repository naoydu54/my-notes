// @vitest-environment jsdom
import { markdown, markdownLanguage } from '@codemirror/lang-markdown'
import { EditorState } from '@codemirror/state'
import { EditorView } from '@codemirror/view'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { apercuEnDirect } from './apercu'
import { blocsApercu, effetResolutions, type ServicesBlocs } from './blocs'

let vues: EditorView[] = []
afterEach(() => {
  for (const v of vues) v.destroy()
  vues = []
})

const attendre = () => new Promise((r) => setTimeout(r, 5))

function monter(doc: string, services: Partial<ServicesBlocs> = {}, curseur = doc.length) {
  const resoudre = vi.fn(async (cibles: string[]) => new Map(cibles.map((c) => [c, c.startsWith('absent') ? null : `PJ/${c}`])))
  const ouvrir = vi.fn()
  const s: ServicesBlocs = { depuis: 'Note.md', resoudre, urlBrut: (c) => `/api/brut?chemin=${encodeURIComponent(c)}`, ouvrir, ...services }
  const parent = document.createElement('div')
  document.body.append(parent)
  const vue = new EditorView({
    parent,
    state: EditorState.create({
      doc,
      selection: { anchor: curseur },
      extensions: [markdown({ base: markdownLanguage }), apercuEnDirect, blocsApercu(s)],
    }),
  })
  vues.push(vue)
  return { vue, resoudre, ouvrir }
}

describe('blocs d’aperçu dans l’éditeur', () => {
  it('images : une seule résolution par lot, images affichées, document intact', async () => {
    const doc = 'intro\n![[a.png|300]]\ntexte ![[b.svg]] ![](c%20d.jpg)\n![[absent.png]]\n'
    const { vue, resoudre } = monter(doc)
    await attendre()
    expect(resoudre).toHaveBeenCalledTimes(1)
    expect(resoudre.mock.calls[0]![0].sort()).toEqual(['a.png', 'absent.png', 'b.svg', 'c d.jpg'])
    const imgs = Array.from(vue.dom.querySelectorAll<HTMLImageElement>('img.cm-image'))
    expect(imgs.map((i) => i.getAttribute('src'))).toEqual([
      '/api/brut?chemin=PJ%2Fa.png',
      '/api/brut?chemin=PJ%2Fb.svg',
      '/api/brut?chemin=PJ%2Fc%20d.jpg',
    ])
    expect(imgs[0]!.width).toBe(300)
    // Le SVG passe par <img>, jamais injecté dans le DOM.
    expect(vue.dom.querySelector('svg')).toBeNull()
    expect(vue.dom.querySelector('.cm-integration-absente')?.textContent).toBe('Introuvable : absent.png')
    expect(vue.state.doc.toString()).toBe(doc)
  })

  it('pas de nouvel appel réseau pour une cible déjà résolue', async () => {
    const { vue, resoudre } = monter('![[a.png]]\n')
    await attendre()
    vue.dispatch({ changes: { from: vue.state.doc.length, insert: 'x' } })
    await new Promise((r) => setTimeout(r, 450))
    expect(resoudre).toHaveBeenCalledTimes(1)
  })

  it('dessin : encart cliquable qui ouvre le dessin', async () => {
    const { vue, ouvrir } = monter('![[croquis.excalidraw]]\nfin')
    await attendre()
    const encart = vue.dom.querySelector<HTMLElement>('.cm-integration-fichier')
    expect(encart?.textContent).toBe('Dessin : croquis.excalidraw')
    encart!.dispatchEvent(new MouseEvent('mousedown', { bubbles: true, button: 0 }))
    expect(ouvrir).toHaveBeenCalledWith('croquis.excalidraw')
    expect(vue.state.doc.toString()).toBe('![[croquis.excalidraw]]\nfin')
  })

  it('propriétés : tableau quand le curseur est ailleurs, clic = édition du YAML', async () => {
    const doc = '---\ntitre: Essai\ntags: [a, b]\nvoir: "[[Autre]]"\n---\ncorps'
    const { vue, ouvrir } = monter(doc)
    vue.dispatch({ effects: [] })
    const table = vue.dom.querySelector('.cm-proprietes')
    expect(table).not.toBeNull()
    expect(Array.from(table!.querySelectorAll('.cm-propriete-cle')).map((e) => e.textContent)).toEqual(['titre', 'tags', 'voir'])
    expect(Array.from(table!.querySelectorAll('.cm-pastille')).map((e) => e.textContent)).toEqual(['a', 'b'])
    const lien = table!.querySelector<HTMLElement>('.cm-lien-interne')!
    lien.dispatchEvent(new MouseEvent('mousedown', { bubbles: true, button: 0 }))
    expect(ouvrir).toHaveBeenCalledWith('Autre')
    const cle = table!.querySelectorAll<HTMLElement>('.cm-propriete-cle')[1]!
    cle.dispatchEvent(new MouseEvent('mousedown', { bubbles: true, button: 0 }))
    expect(vue.state.selection.main.head).toBe(doc.indexOf('tags: [a, b]') + 'tags: [a, b]'.length)
    expect(vue.state.doc.toString()).toBe(doc)
  })

  it('propriétés : YAML non analysable laissé brut', () => {
    const { vue } = monter('---\nx: |\n  libre\n---\ncorps')
    expect(vue.dom.querySelector('.cm-proprietes')).toBeNull()
  })

  it('curseur dans le frontmatter : tableau tant que l’éditeur n’a pas le focus, YAML brut ensuite', async () => {
    const doc = '---\na: 1\n---\ncorps'
    const { vue } = monter(doc, {}, 5)
    expect(vue.dom.querySelector('.cm-proprietes')).not.toBeNull()
    vue.focus()
    await new Promise((r) => setTimeout(r, 60))
    expect(vue.hasFocus).toBe(true)
    expect(vue.dom.querySelector('.cm-proprietes')).toBeNull()
    vue.contentDOM.blur()
    await new Promise((r) => setTimeout(r, 60))
    expect(vue.dom.querySelector('.cm-proprietes')).not.toBeNull()
  })

  it('aucune modification du document quelle que soit la sélection', async () => {
    const doc = '---\ntitre: x\n---\n![[a.png]]\n\n`![[b.png]]`\n![[c.excalidraw|200]] texte\n'
    const { vue } = monter(doc)
    await attendre()
    vue.dispatch({ effects: effetResolutions.of(new Map([['z.png', null]])) })
    for (let p = 0; p <= doc.length; p++) vue.dispatch({ selection: { anchor: p } })
    expect(vue.state.doc.toString()).toBe(doc)
  })
})
