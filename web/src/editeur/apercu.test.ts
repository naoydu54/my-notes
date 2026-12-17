import { markdown, markdownLanguage } from '@codemirror/lang-markdown'
import { ensureSyntaxTree } from '@codemirror/language'
import { EditorSelection, EditorState } from '@codemirror/state'
import type { DecorationSet } from '@codemirror/view'
import { describe, expect, it } from 'vitest'
import { detecterFormat, versAffichage, versDisque } from '../finsDeLigne'
import { basculerCase, calculerDecorations, finFrontmatter, liensWikiDeLigne } from './apercu'

function etat(doc: string, curseur = 0) {
  const s = EditorState.create({
    doc,
    selection: EditorSelection.cursor(Math.min(curseur, doc.length)),
    extensions: [markdown({ base: markdownLanguage })],
  })
  ensureSyntaxTree(s, s.doc.length, 5000)
  return s
}

/** Plages masquées (décorations de remplacement) sous forme de texte. */
function masques(s: EditorState, d: DecorationSet): string[] {
  const res: string[] = []
  d.between(0, s.doc.length, (from, to, v) => {
    if ((v.spec as { widget?: unknown }).widget === undefined && v.point && from < to) res.push(s.doc.sliceString(from, to))
  })
  return res
}

function remplaces(d: DecorationSet): number {
  let n = 0
  d.between(0, 1e9, (_f, _t, v) => {
    if (v.point) n++
  })
  return n
}

const BOM = '﻿'

describe('aperçu en direct : le document n’est jamais modifié', () => {
  const cas: [string, string][] = [
    ['LF', '# Titre\n\n**gras** et *italique* ~~barré~~ `code`\n- [ ] tâche\n- [x] faite\n> citation\n---\n[[Note|alias]] ==sur== #tag\n'],
    ['CRLF', '# Titre\r\n\r\n- puce\r\n  - sous-puce\r\n\r\n[lien](https://exemple.fr)\r\n'],
    ['BOM + CRLF', `${BOM}---\r\ntitre: x\r\n---\r\n# T\r\n`],
    ['espaces et tabulations', 'a  \n\tb\t\n   \n\n\n'],
    ['séparateurs Unicode', 'a b c\u0085d\n e'],
    ['sans fin de ligne finale', 'fin sans saut'],
    ['vide', ''],
    ['syntaxes inconnues', '%%commentaire%%\n> [!note] Encadré\n$$x^2$$\n<div>html</div>\n```mermaid\ngraph\n```'],
  ]
  it.each(cas)('%s : aller-retour exact', (_nom, contenu) => {
    const format = detecterFormat(contenu)
    const affiche = versAffichage(contenu, format)
    for (let curseur = 0; curseur <= affiche.length; curseur += Math.max(1, Math.floor(affiche.length / 7))) {
      const s = etat(affiche, curseur)
      calculerDecorations(s)
      calculerDecorations(s, [{ from: 0, to: s.doc.length }], false)
      expect(s.doc.toString()).toBe(affiche)
      expect(versDisque(s.doc.toString(), format)).toBe(contenu)
    }
  })

  it('le texte saisi dans l’éditeur est restitué tel quel (CRLF et BOM rétablis)', () => {
    const contenu = `${BOM}ligne 1\r\nligne 2\r\n`
    const format = detecterFormat(contenu)
    let s = etat(versAffichage(contenu, format))
    s = s.update({ changes: { from: s.doc.length, insert: '**nouveau**\n' } }).state
    calculerDecorations(s)
    expect(versDisque(s.doc.toString(), format)).toBe(`${BOM}ligne 1\r\nligne 2\r\n**nouveau**\r\n`)
  })
})

describe('aperçu en direct : marques masquées hors de la ligne du curseur', () => {
  const doc = 'début\n# Titre\n**gras** et *ital*\n[[Cible|Alias]] et [[Autre]]\n[texte](https://x.fr)\n==sur=='
  it('masquées quand le curseur est ailleurs', () => {
    const s = etat(doc, 0)
    const m = masques(s, calculerDecorations(s))
    expect(m).toEqual(expect.arrayContaining(['# ', '**', '*', '[[Cible|', ']]', '[[', '[', '](https://x.fr)', '==']))
  })
  it('visibles sur la ligne du curseur', () => {
    const ligneGras = doc.indexOf('**gras**') + 3
    const s = etat(doc, ligneGras)
    const m = masques(s, calculerDecorations(s))
    // Plus de « ** » ni de « * » masqués : seule la ligne active est concernée.
    expect(m.filter((x) => x === '**' || x === '*')).toEqual([])
    expect(m).toContain('# ')
  })
  it('sans ligne active (actif = false), toutes les marques sont masquées', () => {
    const s = etat(doc, doc.indexOf('Titre'))
    const avec = masques(s, calculerDecorations(s, undefined, true))
    const sans = masques(s, calculerDecorations(s, undefined, false))
    expect(avec).not.toContain('# ')
    expect(sans).toContain('# ')
  })
  it('le code n’est pas interprété (liens et étiquettes)', () => {
    const s = etat('`[[pas un lien]] #pas`\n```\n[[non]] #non\n```\nfin', 999)
    const d = calculerDecorations(s)
    let liens = 0
    d.between(0, s.doc.length, (_f, _t, v) => {
      const c = (v.spec as { class?: string }).class ?? ''
      if (c.includes('lien-interne') || c.includes('etiquette')) liens++
    })
    expect(liens).toBe(0)
  })
  it('le frontmatter n’est pas pris pour des titres', () => {
    const s = etat('---\ntitre: x\n---\ntexte', 999)
    expect(finFrontmatter(s.doc)).toBe('---\ntitre: x\n---'.length)
    let titres = 0
    calculerDecorations(s).between(0, s.doc.length, (_f, _t, v) => {
      if (((v.spec as { class?: string }).class ?? '').includes('cm-titre')) titres++
    })
    expect(titres).toBe(0)
  })
  it('cases à cocher remplacées par une case, sauf si le curseur est dessus', () => {
    const doc2 = 'x\n- [ ] a\n- [x] b'
    const loin = etat(doc2, 0)
    // 2 cases + 2 marques de liste masquées
    expect(remplaces(calculerDecorations(loin))).toBe(4)
    const dessus = etat(doc2, doc2.indexOf('[ ]') + 1)
    // Ligne active : ni case ni marque masquée sur cette ligne.
    expect(remplaces(calculerDecorations(dessus))).toBe(2)
  })
})

describe('basculerCase', () => {
  it('ne change qu’un caractère', () => {
    const s = etat('- [ ] a\n- [x] b\n- [X] c')
    const a = basculerCase(s, 2)
    expect(a).toEqual({ from: 3, to: 4, insert: 'x' })
    const apres = s.update({ changes: a! }).state.doc.toString()
    expect(apres).toBe('- [x] a\n- [x] b\n- [X] c')
    expect(basculerCase(s, 10)).toEqual({ from: 11, to: 12, insert: ' ' })
    expect(basculerCase(s, 18)).toEqual({ from: 19, to: 20, insert: ' ' })
    expect(basculerCase(s, 0)).toBeNull()
  })
})

describe('liensWikiDeLigne', () => {
  it('trouve liens et intégrations', () => {
    expect(liensWikiDeLigne('a [[B|c]] ![[d.png|300]] [[', 10)).toEqual([
      { from: 12, to: 19, integration: false, interieur: 'B|c' },
      { from: 20, to: 34, integration: true, interieur: 'd.png|300' },
    ])
  })
})

describe('encadrés (callouts) dans l’éditeur', () => {
  /** Classes des décorations (lignes et marques) du document, avec le texte couvert. */
  function classes(s: EditorState, d: DecorationSet): { classe: string; texte: string }[] {
    const res: { classe: string; texte: string }[] = []
    d.between(0, s.doc.length, (from, to, v) => {
      const c = (v.spec as { class?: string }).class
      if (c) res.push({ classe: c, texte: s.doc.sliceString(from, to) })
    })
    return res
  }
  const DOC = 'avant\n\n> [!warning] Titre\n> contenu\n\naprès'

  it('« [!warning] » n’est pas souligné comme un lien ; lignes colorées', () => {
    const s = etat(DOC, 0)
    const c = classes(s, calculerDecorations(s))
    expect(c.some((x) => x.classe.includes('cm-lien'))).toBe(false)
    expect(c.filter((x) => x.classe.includes('cm-callout cm-callout-warning'))).toHaveLength(2)
    expect(c.some((x) => x.classe.includes('cm-callout-premiere'))).toBe(true)
    expect(c.some((x) => x.classe === 'cm-citation')).toBe(false)
  })

  it('hors de la ligne : « [!warning] » remplacé par l’en-tête ; sur la ligne : visible, coloré', () => {
    const loin = etat(DOC, 0)
    expect(remplaces(calculerDecorations(loin))).toBeGreaterThan(0)
    const s = etat(DOC, DOC.indexOf('Titre'))
    const c = classes(s, calculerDecorations(s))
    expect(c).toContainEqual({ classe: 'cm-callout-marque', texte: '[!warning]' })
  })

  it('type inconnu → style « note » ; texte jamais modifié', () => {
    const doc = '> [!bidule]- T\n> x'
    const s = etat(doc, 0)
    const c = classes(s, calculerDecorations(s))
    expect(c.some((x) => x.classe.includes('cm-callout-note'))).toBe(true)
    expect(s.doc.toString()).toBe(doc)
  })
})
