// @vitest-environment jsdom
import { history, undo } from '@codemirror/commands'
import { markdown, markdownLanguage } from '@codemirror/lang-markdown'
import { EditorState } from '@codemirror/state'
import { EditorView, runScopeHandlers } from '@codemirror/view'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { apercuEnDirect } from './apercu'
import { blocsApercu } from './blocs'
import { alignerColonnes } from './tableaux'
import { executer, tableauxEditeur } from './tableauxEditeur'

let vues: EditorView[] = []
afterEach(() => {
  for (const v of vues) v.destroy()
  vues = []
})

const pause = () => new Promise((r) => setTimeout(r, 60))

function monter(doc: string, curseur = 0) {
  const avis = vi.fn()
  const ouvrir = vi.fn()
  const parent = document.createElement('div')
  document.body.append(parent)
  const vue = new EditorView({
    parent,
    state: EditorState.create({
      doc,
      selection: { anchor: curseur },
      extensions: [
        history(),
        markdown({ base: markdownLanguage }),
        apercuEnDirect,
        blocsApercu(null),
        tableauxEditeur({ avis, ouvrir }),
      ],
    }),
  })
  vues.push(vue)
  return { vue, avis, ouvrir }
}

const touche = (vue: EditorView, key: string, shiftKey = false) =>
  runScopeHandlers(vue, new KeyboardEvent('keydown', { key, shiftKey }), 'editor')

const DOC = 'Intro\n\n| Nom | **Note** | Lien |\n|:---|:---:|---:|\n| Zoé | `a\\|b` | [[Autre\\|voir]] |\n| <b>x</b> |\n\nFin'

describe('tableaux dans l’éditeur', () => {
  it('dessiné quand la sélection est ailleurs, sans toucher au document', () => {
    const { vue } = monter(DOC)
    const bloc = vue.dom.querySelector('.cm-tableau')!
    expect(bloc).not.toBeNull()
    const th = Array.from(bloc.querySelectorAll('th'))
    expect(th.map((e) => e.textContent)).toEqual(['Nom', 'Note', 'Lien'])
    expect(th.map((e) => e.className)).toEqual(['cm-tableau-gauche', 'cm-tableau-centre', 'cm-tableau-droite'])
    expect(th[1]!.querySelector('.cm-gras')?.textContent).toBe('Note')
    const td = Array.from(bloc.querySelectorAll('tr')).slice(1).map((tr) => Array.from(tr.children).map((c) => c.textContent))
    expect(td).toEqual([
      ['Zoé', 'a|b', 'voir'],
      ['<b>x</b>', '', ''],
    ])
    // Aucun HTML de la note interprété, aucun attribut style.
    expect(bloc.querySelector('b')).toBeNull()
    expect(bloc.querySelector('[style]')).toBeNull()
    expect(vue.state.doc.toString()).toBe(DOC)
  })

  it('clic dans une cellule : le texte réapparaît, curseur dans la cellule ; lien interne ouvert', async () => {
    const { vue, ouvrir } = monter(DOC)
    const bloc = vue.dom.querySelector('.cm-tableau')!
    bloc.querySelector('.cm-lien-interne')!.dispatchEvent(new MouseEvent('mousedown', { bubbles: true, button: 0 }))
    expect(ouvrir).toHaveBeenCalledWith('Autre|voir')
    const zoe = bloc.querySelectorAll('td')[0]!
    zoe.dispatchEvent(new MouseEvent('mousedown', { bubbles: true, button: 0 }))
    await pause()
    expect(vue.state.selection.main.head).toBe(DOC.indexOf('Zoé') + 3)
    expect(vue.hasFocus).toBe(true)
    expect(vue.dom.querySelector('.cm-tableau')).toBeNull()
    expect(vue.dom.querySelectorAll('.cm-tableau-source')).toHaveLength(4)
    // Bulle « Tableau » au-dessus de la ligne du curseur.
    expect(vue.dom.querySelector('.cm-tableau-bouton')?.textContent).toBe('Tableau ▾')
    expect(vue.state.doc.toString()).toBe(DOC)
    // Sortie du tableau : il est de nouveau dessiné.
    vue.dispatch({ selection: { anchor: 0 } })
    expect(vue.dom.querySelector('.cm-tableau')).not.toBeNull()
    expect(vue.dom.querySelector('.cm-tableau-outils')).toBeNull()
  })

  it('pas de tableau dans un bloc de code ni dans le frontmatter', () => {
    const { vue } = monter('---\nx: |a|\ny: |-|\n---\n```\n| a |\n|---|\n```\n')
    expect(vue.dom.querySelector('.cm-tableau')).toBeNull()
  })

  it('Tab, Maj+Tab, Entrée dans le tableau ; une transaction annulable chacune', async () => {
    const doc = '| a | b |\n|---|---|\n| 1 | 2 |\n\nfin'
    const { vue } = monter(doc, doc.indexOf('a') + 1)
    vue.focus()
    await pause()
    expect(touche(vue, 'Tab')).toBe(true)
    expect(vue.state.sliceDoc(vue.state.selection.main.from, vue.state.selection.main.to)).toBe('b')
    expect(touche(vue, 'Tab', true)).toBe(true)
    expect(vue.state.sliceDoc(vue.state.selection.main.from, vue.state.selection.main.to)).toBe('a')
    // Dernière cellule : nouvelle ligne.
    vue.dispatch({ selection: { anchor: doc.indexOf('2') + 1 } })
    touche(vue, 'Tab')
    expect(vue.state.doc.toString()).toBe('| a | b |\n|---|---|\n| 1 | 2 |\n|  |  |\n\nfin')
    // Entrée sur la ligne vide : sortie du tableau.
    vue.dispatch({ selection: { anchor: vue.state.doc.line(4).to } })
    expect(touche(vue, 'Enter')).toBe(true)
    expect(vue.state.doc.toString()).toBe('| a | b |\n|---|---|\n| 1 | 2 |\n\n\nfin')
    undo(vue)
    expect(vue.state.doc.toString()).toBe('| a | b |\n|---|---|\n| 1 | 2 |\n|  |  |\n\nfin')
    undo(vue)
    expect(vue.state.doc.toString()).toBe(doc)
  })

  it('hors tableau : Tab et Entrée ne sont pas pris', async () => {
    const { vue } = monter('- liste\n\n| a |\n|---|', 7)
    vue.focus()
    await pause()
    // Tab : aucune action des tableaux (l'indentation n'est pas montée ici).
    expect(touche(vue, 'Tab')).toBe(false)
    // Entrée : continuation de liste habituelle.
    touche(vue, 'Enter')
    expect(vue.state.doc.toString()).toBe('- liste\n- \n\n| a |\n|---|')
  })

  it('menu : action en une transaction, refus signalé par un avis', async () => {
    const doc = '| a | bb |\n|-|-|\n| ccc | d |'
    const { vue, avis } = monter(doc, 2)
    vue.focus()
    await pause()
    const outils = vue.dom.querySelector('.cm-tableau-outils')!
    const menu = outils.querySelector<HTMLElement>('.cm-tableau-menu')!
    expect(menu.hidden).toBe(true)
    outils.querySelector<HTMLButtonElement>('.cm-tableau-bouton')!.click()
    expect(menu.hidden).toBe(false)
    const bouton = (libelle: string) => Array.from(menu.querySelectorAll('button')).find((b) => b.textContent === libelle)!
    bouton('Supprimer la ligne').click()
    expect(avis).toHaveBeenCalledTimes(1)
    expect(vue.state.doc.toString()).toBe(doc)
    expect(executer(vue, alignerColonnes)).toBe(true)
    expect(vue.state.doc.toString()).toBe('| a   | bb  |\n| --- | --- |\n| ccc | d   |')
    undo(vue)
    expect(vue.state.doc.toString()).toBe(doc)
  })

  it('bouton « Tableau » sur sa propre ligne au-dessus du tableau (ne recouvre aucune ligne)', async () => {
    const doc = 'avant\n| a | b |\n|---|---|\n| 1 | 2 |'
    const { vue } = monter(doc, doc.indexOf('1'))
    vue.focus()
    await pause()
    const outils = vue.dom.querySelector('.cm-tableau-outils')!
    expect(outils).not.toBeNull()
    // Bloc dans le flux du texte (pas une bulle superposée), avant la première ligne du tableau.
    expect(outils.closest('.cm-tooltip')).toBeNull()
    expect(outils.parentElement?.classList.contains('cm-content')).toBe(true)
    const lignes = Array.from(vue.contentDOM.children)
    const premiere = lignes.findIndex((l) => l.classList.contains('cm-tableau-source'))
    expect(lignes.indexOf(outils)).toBe(premiere - 1)
    expect(lignes[premiere - 2]?.textContent).toBe('avant')
    expect(vue.state.doc.toString()).toBe(doc)
  })
})
