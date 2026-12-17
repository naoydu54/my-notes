// @vitest-environment jsdom
// Onglets façon VS Code (aperçu / permanent), texte enrichi sur le bloc du curseur,
// mode source « Markdown », lien vers la documentation.
import { EditorState } from '@codemirror/state'
import { EditorView } from '@codemirror/view'
import { markdown, markdownLanguage } from '@codemirror/lang-markdown'
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { Arborescence } from './Arborescence'
import type { Noeud } from './api'
import { blocAuCurseur } from './editeur/blocCourant'
import { Editeur, type ActionsEditeurCompletes } from './editeur/Editeur'
import { TexteRiche } from './editeur/TexteRiche'
import { fixerLangueCourante } from './i18n'
import { adresseDocumentation, MenuUtilisateur, URL_DOC_EN, URL_DOC_FR } from './MenuUtilisateur'
import { deplacer, deserialiser, epingler, etatInitial, ongletActifDe, ouvrir, ouvrirACote, panneauActif, serialiser } from './ongletsNotes'
import { memoriserSource, modeSourceMemorise } from './VueFichier'
import { effacerDonneesPersonnelles } from './donneesLocales'

;(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true

let racine: Root | null = null
const monter = (el: React.ReactElement) => {
  const c = document.createElement('div')
  document.body.append(c)
  racine = createRoot(c)
  act(() => racine!.render(el))
  return c
}
beforeEach(() => {
  fixerLangueCourante('fr')
  localStorage.clear()
})
afterEach(() => {
  act(() => racine?.unmount())
  racine = null
  document.body.innerHTML = ''
})

const onglets = (e: ReturnType<typeof etatInitial>) =>
  panneauActif(e).onglets.map((o) => `${o.chemin}${o.temporaire ? '*' : ''}`)

describe('onglets façon VS Code', () => {
  it('clic simple : onglet d’aperçu réutilisé ; double-clic : permanent, le clic suivant ouvre un nouvel aperçu', () => {
    let e = etatInitial('a.md')
    e = ouvrir(e, 'b.md', { temporaire: true })
    expect(onglets(e)).toEqual(['a.md', 'b.md*'])
    e = ouvrir(e, 'c.md', { temporaire: true })
    expect(onglets(e)).toEqual(['a.md', 'c.md*'])
    expect(ongletActifDe(panneauActif(e))!.chemin).toBe('c.md')
    // Double-clic sur c.md (déjà ouverte) : elle devient permanente.
    e = ouvrir(e, 'c.md', { epingler: true })
    expect(onglets(e)).toEqual(['a.md', 'c.md'])
    e = ouvrir(e, 'd.md', { temporaire: true })
    expect(onglets(e)).toEqual(['a.md', 'c.md', 'd.md*'])
  })

  it('double-clic sur une note pas encore ouverte : un seul onglet, permanent', () => {
    let e = etatInitial('a.md')
    e = ouvrir(e, 'x.md', { temporaire: true })
    e = ouvrir(e, 'y.md', { epingler: true })
    expect(onglets(e)).toEqual(['a.md', 'y.md'])
  })

  it('Ctrl+clic : nouvel onglet permanent ; l’aperçu existant est gardé', () => {
    let e = ouvrir(etatInitial('a.md'), 'b.md', { temporaire: true })
    e = ouvrir(e, 'c.md', { nouvel: true })
    expect(onglets(e)).toEqual(['a.md', 'b.md*', 'c.md'])
  })

  it('note modifiée : epingler rend l’onglet permanent ; déplacer un onglet aussi', () => {
    let e = ouvrir(etatInitial('a.md'), 'b.md', { temporaire: true })
    const p = panneauActif(e)
    e = epingler(e, p.id, p.actif!)
    expect(onglets(e)).toEqual(['a.md', 'b.md'])
    e = ouvrir(e, 'c.md', { temporaire: true })
    const id = panneauActif(e).actif!
    e = deplacer(e, id, p.id, 0)
    expect(onglets(e)).toEqual(['c.md', 'a.md', 'b.md'])
  })

  it('l’aperçu est mémorisé ; « Ouvrir à côté » crée le second panneau', () => {
    let e = ouvrir(etatInitial('a.md'), 'b.md', { temporaire: true })
    expect(onglets(deserialiser(serialiser(e))!)).toEqual(['a.md', 'b.md*'])
    e = ouvrirACote(e, 'z.md')
    expect(e.panneaux).toHaveLength(2)
    expect(onglets(e)).toEqual(['z.md'])
  })

  it('arborescence : double-clic sur un fichier = onglet permanent (pas de renommage au double-clic)', () => {
    const arbre: Noeud = {
      nom: '',
      chemin: '',
      type: 'dossier',
      enfants: [{ nom: 'n.md', chemin: 'n.md', type: 'fichier' }],
    } as Noeud
    const ouvrirF = vi.fn()
    const permanent = vi.fn()
    const c = monter(
      <Arborescence
        racine={arbre}
        deplies={new Set()}
        ouvert={null}
        dossierSel=""
        onBasculer={() => {}}
        onDeplier={() => {}}
        onOuvrir={ouvrirF}
        onOuvrirPermanent={permanent}
        onMenu={() => {}}
        onDeposer={() => {}}
      />,
    )
    const b = c.querySelector<HTMLButtonElement>('button.est-fichier')!
    act(() => {
      b.click()
      b.dispatchEvent(new MouseEvent('dblclick', { bubbles: true }))
    })
    expect(ouvrirF).toHaveBeenCalledWith('n.md', false)
    expect(permanent).toHaveBeenCalledWith('n.md')
  })
})

describe('texte enrichi sur le bloc du curseur', () => {
  const etat = (doc: string) => EditorState.create({ doc, extensions: markdown({ base: markdownLanguage }) })
  const bloc = (doc: string, pos: number) => {
    const s = etat(doc)
    const b = blocAuCurseur(s, pos)
    return b ? s.sliceDoc(b.from, b.to) : null
  }

  it('paragraphe, liste entière, citation, titre ; rien sur une ligne vide, un bloc de code, le frontmatter ou un encadré', () => {
    const doc = '# Titre\n\nUn paragraphe\nsur deux lignes.\n\n- un\n- deux\n  - trois\n\n> citation\n\n```\ncode\n```\n'
    expect(bloc(doc, 3)).toBe('# Titre')
    expect(bloc(doc, doc.indexOf('deux lignes'))).toBe('Un paragraphe\nsur deux lignes.')
    expect(bloc(doc, doc.indexOf('deux\n'))).toBe('- un\n- deux\n  - trois')
    expect(bloc(doc, doc.indexOf('citation'))).toBe('> citation')
    expect(bloc(doc, doc.indexOf('code'))).toBeNull()
    expect(bloc(doc, 8)).toBeNull() // ligne vide
    expect(bloc('---\ntitre: x\n---\ntexte', 6)).toBeNull()
    expect(bloc('> [!note] Titre\n> corps', 3)).toBeNull()
  })

  it('« Remplacer » sans aucune modification dans la fenêtre : signalé inchangé (le fichier ne bouge pas)', () => {
    const inserer = vi.fn()
    const c = monter(<TexteRiche htmlInitial="<p>Un <strong>texte</strong></p>" remplace onInserer={inserer} onFermer={() => {}} />)
    act(() => c.ownerDocument.querySelector<HTMLButtonElement>('.dialogue button.principal')!.click())
    expect(inserer).toHaveBeenCalledWith(expect.any(String), true)
  })
})

describe('mode source « Markdown »', () => {
  const actions: ActionsEditeurCompletes = {
    avis: () => {},
    nouveauDessin: async () => null,
    nouveauDiagramme: async () => null,
    choisirImages: async () => [],
    prendrePhoto: async () => [],
    televerserFichiers: async () => [],
    ouvrirLien: () => {},
  }

  it('bascule à chaud sans toucher au texte ; les marques et cases redeviennent du texte brut', () => {
    const onModifie = vi.fn()
    const texte = '# Titre\n**gras** [[lien]]\n- [ ] tâche\n'
    const rendu = (source: boolean) => (
      <Editeur texteInitial={texte} onModifie={onModifie} actions={actions} fichiers={() => []} etiquette="e" source={source} />
    )
    const c = monter(rendu(false))
    const ombre = c.querySelector('.editeur-cm')!.shadowRoot!
    const vue = EditorView.findFromDOM(ombre.querySelector('.cm-editor') as HTMLElement)!
    act(() => vue.dispatch({ selection: { anchor: texte.length } }))
    expect(ombre.querySelector('input.cm-case')).not.toBeNull()
    act(() => racine!.render(rendu(true)))
    expect(EditorView.findFromDOM(ombre.querySelector('.cm-editor') as HTMLElement)).toBe(vue)
    expect(ombre.querySelector('input.cm-case')).toBeNull()
    expect(ombre.querySelector('.cm-editor.cm-mode-source')).not.toBeNull()
    expect(ombre.querySelector('.cm-content')!.textContent).toContain('**gras**')
    act(() => racine!.render(rendu(false)))
    expect(ombre.querySelector('input.cm-case')).not.toBeNull()
    expect(vue.state.doc.toString()).toBe(texte)
    expect(onModifie).not.toHaveBeenCalled()
  })

  it('mémorisé par note sur cet appareil, effacé à la déconnexion', () => {
    memoriserSource('a.md', true)
    expect(modeSourceMemorise('a.md')).toBe(true)
    expect(modeSourceMemorise('b.md')).toBe(false)
    effacerDonneesPersonnelles()
    expect(modeSourceMemorise('a.md')).toBe(false)
  })
})

describe('menu du compte : Documentation', () => {
  it('lien vers le guide (français, sinon anglais), nouvel onglet sans transmettre la page', () => {
    expect(adresseDocumentation('fr')).toBe(URL_DOC_FR)
    expect(adresseDocumentation('de')).toBe(URL_DOC_EN)
    for (const [langue, url] of [
      ['fr', URL_DOC_FR],
      ['en', URL_DOC_EN],
    ] as const) {
      fixerLangueCourante(langue)
      const c = monter(<MenuUtilisateur utilisateur="moi" onDeconnecter={() => {}} onRaccourcis={() => {}} onReglages={() => {}} />)
      act(() => c.querySelector<HTMLButtonElement>('.bouton-utilisateur')!.click())
      const a = c.querySelector<HTMLAnchorElement>('a[role="menuitem"]')!
      expect(a.getAttribute('href')).toBe(url)
      expect(a.target).toBe('_blank')
      expect(a.rel).toBe('noopener noreferrer')
      expect(a.textContent).toMatch(/Documentation/)
      act(() => racine!.unmount())
      racine = null
    }
  })
})
