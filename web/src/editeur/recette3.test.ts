// Éditeur : commentaires %% atténués, liens absents, encadrés imbriqués et
// repliés, désindentation des symboles fermants dans le code, menu Tableau.
import { markdown, markdownLanguage } from '@codemirror/lang-markdown'
import { ensureSyntaxTree } from '@codemirror/language'
import { EditorSelection, EditorState, Text, type Extension } from '@codemirror/state'
import type { DecorationSet } from '@codemirror/view'
import { describe, expect, it } from 'vitest'
import { calculerDecorations } from './apercu'
import { champCommentaires, zonesCode, zonesCommentaires } from './commentaires'
import { integrationsDuDocument } from './detection'
import { decorationsReplies, encadresReplies } from './encadresReplies'
import { inserterFermante } from './indentationCode'
import { champResolutionsLiens, ciblesLiensWiki, decorationsLiensAbsents, effetResolutionsLiens } from './liensAbsents'
import { placementMenu } from './tableauxEditeur'

function etat(doc: string, curseur = 0, extensions: Extension[] = []) {
  const s = EditorState.create({
    doc,
    selection: EditorSelection.cursor(Math.min(curseur, doc.length)),
    extensions: [markdown({ base: markdownLanguage }), ...extensions],
  })
  ensureSyntaxTree(s, s.doc.length, 5000)
  return s
}

function classes(s: EditorState, d: DecorationSet) {
  const res: { classe: string; texte: string }[] = []
  d.between(0, s.doc.length, (from, to, v) => {
    const c = (v.spec as { class?: string }).class
    if (c) res.push({ classe: c, texte: s.doc.sliceString(from, to) })
  })
  return res
}

const texte = (doc: string, zones: readonly (readonly [number, number])[]) => zones.map(([a, b]) => doc.slice(a, b))

describe('commentaires %% … %%', () => {
  it('repérés en ligne, en bloc, non fermés ; pas dans le code ni le frontmatter', () => {
    expect(texte('a %%x%% b %%y%%', zonesCommentaires('a %%x%% b %%y%%'))).toEqual(['%%x%%', '%%y%%'])
    const bloc = 'a\n%%\nsecret\n%%\nb'
    expect(texte(bloc, zonesCommentaires(bloc))).toEqual(['%%\nsecret\n%%'])
    expect(texte('a %% reste', zonesCommentaires('a %% reste'))).toEqual(['%% reste'])
    const code = '`%%x%%` et\n```\n%%\n```\n%%vrai%%'
    expect(texte(code, zonesCommentaires(code))).toEqual(['%%vrai%%'])
    const fm = '---\nx: 50%%\n---\n%%c%%'
    expect(texte(fm, zonesCommentaires(fm))).toEqual(['%%c%%'])
    expect(zonesCommentaires('rien')).toEqual([])
  })
  it('zones de code : blocs délimités et code en ligne', () => {
    const doc = 'a `b` c\n```js\nx\n```\nd'
    expect(texte(doc, zonesCode(doc))).toEqual(['`b`', '```js\nx\n```\n'])
  })
  it('affichés atténués (décoration seule, texte inchangé)', () => {
    const doc = 'a %%note%% b'
    const s = etat(doc, 0, [champCommentaires])
    expect(classes(s, s.field(champCommentaires).deco)).toEqual([{ classe: 'cm-commentaire', texte: '%%note%%' }])
    expect(s.doc.toString()).toBe(doc)
  })
  it('intégration placée dans un commentaire : pas d’aperçu', () => {
    const lignes = integrationsDuDocument(Text.of(['%%', '![[cache.png]]', '%%', '![[vue.png]] %%![[x.png]]%%']))
    expect(lignes.flatMap((l) => l.integrations.map((i) => i.cible))).toEqual(['vue.png'])
    expect(lignes[0]?.seule).toBe(false)
  })
})

describe('liens vers une note inexistante', () => {
  it('cibles des liens (hors intégrations et blocs de code)', () => {
    expect(ciblesLiensWiki(Text.of(['[[A]] [[B|alias]] ![[img.png]]', '```', '[[C]]', '```', '[[A#titre]]']))).toEqual(['A', 'B'])
  })
  it('seuls les liens résolus à « introuvable » sont distingués', () => {
    const doc = '[[Existe]] et [[Absente|alias]] `[[Absente]]`'
    let s = etat(doc, 0, [champResolutionsLiens])
    expect(classes(s, decorationsLiensAbsents(s))).toEqual([])
    s = s.update({ effects: effetResolutionsLiens.of(new Map([['Existe', 'Existe.md'], ['Absente', null]])) }).state
    expect(classes(s, decorationsLiensAbsents(s))).toEqual([{ classe: 'cm-lien-absent', texte: '[[Absente|alias]]' }])
  })
})

describe('encadrés', () => {
  it('imbriqué (« > > [!note] ») : décalé vers la droite', () => {
    const doc = '> [!info] Externe\n> texte\n> > [!tip] Interne\n> > dedans\n\nfin'
    const s = etat(doc, doc.length)
    const c = classes(s, calculerDecorations(s))
    expect(c.some((x) => x.classe.includes('cm-callout-tip') && x.classe.includes('cm-niveau-2'))).toBe(true)
    expect(c.some((x) => x.classe.includes('cm-callout-info') && x.classe.includes('cm-niveau'))).toBe(false)
  })
  it('replié (« [!note]- ») : contenu masqué hors du curseur, visible dès que le curseur y entre', () => {
    const doc = 'avant\n\n> [!faq]- Question ?\n> Réponse\n> suite\n\n> [!note]+ Ouvert\n> x\n\n> [!note]- Vide'
    const liste = encadresReplies(Text.of(doc.split('\n')))
    expect(liste).toHaveLength(1)
    const loin = etat(doc, 0)
    const masques: string[] = []
    decorationsReplies(loin, liste).between(0, doc.length, (a, b) => {
      masques.push(doc.slice(a, b))
    })
    expect(masques).toEqual(['\n> Réponse\n> suite'])
    const dedans = etat(doc, doc.indexOf('Réponse'))
    expect(decorationsReplies(dedans, liste).size).toBe(0)
  })
  it('replié imbriqué, et pas dans un bloc de code', () => {
    const liste = encadresReplies(Text.of(['> [!note] A', '> > [!tip]- B', '> > caché', '> visible', '```', '> [!note]- C', '> x', '```']))
    expect(liste).toHaveLength(1)
  })
})

describe('blocs de code : symboles fermants désindentés', () => {
  const taper = (doc: string, car: string) => {
    const s = etat(doc, doc.length)
    const spec = inserterFermante(s, doc.length, car)
    return spec ? s.update(spec).state.doc.toString() : null
  }
  it('« } » ramené à l’indentation de la ligne ouvrante', () => {
    expect(taper('```js\nif (a) {\n    b()\n    ', '}')).toBe('```js\nif (a) {\n    b()\n}')
    expect(taper('```\n  x = [\n      1,\n      ', ']')).toBe('```\n  x = [\n      1,\n  ]')
    expect(taper('```\nf(\n\tx\n\t', ')')).toBe('```\nf(\n\tx\n)')
    // Imbriqués.
    expect(taper('```\na {\n  b {\n  }\n    ', '}')).toBe('```\na {\n  b {\n  }\n}')
  })
  it('hors code, texte avant le curseur, indentation déjà juste : rien de particulier', () => {
    expect(taper('texte {\n    ', '}')).toBeNull()
    expect(taper('```\na {\n    x', '}')).toBeNull()
    expect(taper('```\na {\n', '}')).toBeNull()
    expect(taper('```\nx\n```\n    ', '}')).toBeNull()
  })
})

describe('menu « Tableau ▾ »', () => {
  it('ouvert vers le haut seulement s’il dépasse en bas et tient au-dessus', () => {
    expect(placementMenu({ bottom: 900, height: 300 }, { top: 700 }, 0, 800)).toBe('haut')
    expect(placementMenu({ bottom: 700, height: 300 }, { top: 500 }, 0, 800)).toBe('bas')
    expect(placementMenu({ bottom: 900, height: 300 }, { top: 200 }, 0, 800)).toBe('bas')
  })
})
