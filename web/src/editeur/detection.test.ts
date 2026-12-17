import { Text } from '@codemirror/state'
import { describe, expect, it } from 'vitest'
import {
  cibleImageMarkdown,
  integrationsDeLigne,
  integrationsDuDocument,
  morceauxValeur,
  planDesBlocs,
  proprietesDuDocument,
} from './detection'

const doc = (s: string) => Text.of(s.split('\n'))

describe('integrationsDeLigne', () => {
  it('intégrations wiki : images, dessins, PDF ; largeur et légende', () => {
    const t = 'a ![[photo.jpeg|300]] ![[x.excalidraw]] ![[doc.PDF|Mon PDF]]'
    const r = integrationsDeLigne(t, 100)
    expect(r.map((i) => [t.slice(i.from - 100, i.to - 100), i.cible, i.largeur, i.legende])).toEqual([
      ['![[photo.jpeg|300]]', 'photo.jpeg', 300, ''],
      ['![[x.excalidraw]]', 'x.excalidraw', null, ''],
      ['![[doc.PDF|Mon PDF]]', 'doc.PDF', null, 'Mon PDF'],
    ])
  })
  it('toutes les extensions d’image', () => {
    for (const ext of ['png', 'jpg', 'jpeg', 'gif', 'webp', 'svg', 'avif', 'bmp', 'drawio.svg']) {
      expect(integrationsDeLigne(`![[i.${ext}]]`, 0)).toHaveLength(1)
    }
  })
  it('ignore notes intégrées, liens simples, code en ligne', () => {
    expect(integrationsDeLigne('![[Note]] ![[Note#Titre]] [[img.png]] `![[img.png]]`', 0)).toEqual([])
  })
  it('images Markdown relatives (encodées, <…>, titre, largeur), pas les externes', () => {
    const t = '![Vue|200](Pièces%20jointes/vue.png "titre") ![](<a b.webp>) ![x](https://ex.fr/i.png) ![y](data:image/png;base64,AA)'
    const r = integrationsDeLigne(t, 0)
    expect(r.map((i) => [i.cible, i.largeur, i.legende])).toEqual([
      ['Pièces jointes/vue.png', 200, 'Vue'],
      ['a b.webp', null, ''],
    ])
  })
  it('cibleImageMarkdown', () => {
    expect(cibleImageMarkdown('./a.png#x')).toBe('a.png')
    expect(cibleImageMarkdown('javascript:alert(1)')).toBeNull()
    expect(cibleImageMarkdown('//ex.fr/a.png')).toBeNull()
  })
})

describe('integrationsDuDocument', () => {
  it('ignore frontmatter et blocs de code ; repère les lignes « seules »', () => {
    const d = doc('---\nimage: ![[fm.png]]\n---\n![[a.png]]\ntexte ![[b.png]]\n```\n![[c.png]]\n```\n  ![[d.png]] ![[e.gif]]  ')
    const r = integrationsDuDocument(d)
    expect(r.map((l) => [l.integrations.map((i) => i.cible).join(','), l.seule])).toEqual([
      ['a.png', true],
      ['b.png', false],
      ['d.png,e.gif', true],
    ])
    const premiere = r[0]!
    expect(d.sliceString(premiere.from, premiere.to)).toBe('![[a.png]]')
  })
  it('bloc de code non fermé : rien après', () => {
    expect(integrationsDuDocument(doc('~~~\n![[a.png]]'))).toEqual([])
  })
})

describe('proprietesDuDocument', () => {
  it('lit clés, valeurs et listes, avec la position de chaque clé', () => {
    const texte = '---\ntitre: "Bonjour"\ntags:\n  - a\n  - b\nliens: [[[Note]], x]\n---\ncorps'
    const p = proprietesDuDocument(doc(texte))!
    expect(p.fin).toBe(texte.indexOf('\ncorps'))
    expect(p.proprietes!.map((x) => [x.cle, x.valeurs])).toEqual([
      ['titre', ['Bonjour']],
      ['tags', ['a', 'b']],
      ['liens', ['[[Note]]', 'x']],
    ])
    expect(texte.slice(0, p.proprietes![0]!.pos)).toBe('---\ntitre: "Bonjour"')
    expect(texte.slice(0, p.proprietes![1]!.pos)).toBe('---\ntitre: "Bonjour"\ntags:')
  })
  it('YAML non analysable : null (affichage brut)', () => {
    expect(proprietesDuDocument(doc('---\ndescription: |\n  texte libre\n---\n'))!.proprietes).toBeNull()
  })
  it('pas de frontmatter', () => {
    expect(proprietesDuDocument(doc('# titre\n---\n'))).toBeNull()
  })
})

describe('morceauxValeur', () => {
  it('découpe texte et liens', () => {
    expect(morceauxValeur('voir [[Note#T|alias]] et [[B]]')).toEqual([
      { texte: 'voir ' },
      { lien: 'Note#T|alias', texte: 'alias' },
      { texte: ' et ' },
      { lien: 'B', texte: 'B' },
    ])
  })
})

describe('planDesBlocs', () => {
  const texte = '---\na: 1\n---\n![[a.png]]\ntexte ![[b.png]]\n![[absent.png]]\n![[attente.png]]'
  const d = doc(texte)
  const lignes = integrationsDuDocument(d)
  const props = proprietesDuDocument(d)
  const res = new Map<string, string | null>([
    ['a.png', 'PJ/a.png'],
    ['b.png', 'PJ/b.png'],
    ['absent.png', null],
  ])
  const loin = [{ from: texte.length, to: texte.length }]

  it('curseur ailleurs : propriétés et lignes seules remplacées', () => {
    const p = planDesBlocs(lignes, props, res, loin, true)
    expect(p.map((b) => b.type)).toEqual(['proprietes', 'remplace', 'apres', 'remplace'])
    const absent = p[3]!
    expect(absent.type === 'remplace' && absent.elements[0]!.chemin).toBeNull()
  })
  it('cible non résolue : aucun bloc', () => {
    const p = planDesBlocs(lignes, props, res, loin, true)
    expect(p.some((b) => b.type !== 'proprietes' && b.elements.some((e) => e.cible === 'attente.png'))).toBe(false)
  })
  it('curseur sur la ligne ou dans le frontmatter : syntaxe visible', () => {
    const surA = texte.indexOf('![[a.png]]') + 2
    const p = planDesBlocs(lignes, props, res, [{ from: surA, to: surA }], true)
    expect(p.map((b) => b.type)).toEqual(['proprietes', 'apres', 'apres', 'remplace'])
    const dansFm = planDesBlocs(lignes, props, res, [{ from: 5, to: 5 }], true)
    expect(dansFm[0]!.type).not.toBe('proprietes')
  })
  it('sans le focus, le curseur ne compte pas', () => {
    const p = planDesBlocs(lignes, props, res, [{ from: 0, to: 0 }], false)
    expect(p[0]!.type).toBe('proprietes')
  })
})
