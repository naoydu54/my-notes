// Batterie partagée des commentaires « %% … %% » (testdata/commentaires/) :
// mêmes cas, mêmes attendus pour la vue lecture, l'éditeur et le serveur
// (server/internal/liens/commentaires_test.go lit les mêmes fichiers).
import { markdown, markdownLanguage } from '@codemirror/lang-markdown'
import { EditorState } from '@codemirror/state'
import { readFileSync } from 'node:fs'
import { describe, expect, it } from 'vitest'
import { MARQUE_COMMENTAIRE, masquerCommentaires, zonesCode, zonesCommentaires } from './commentaires'
import { champCommentaires } from './editeur/commentaires'
import { tableauAffiche, tableauxDuTexte } from './editeur/tableaux'
import { rendreMarkdown } from './lecture/rendu'
import { extraireTitres } from './sommaire'

interface Cas {
  nom: string
  texte: string
  commentaires: string[]
  masque: string[]
  visible: string[]
}

const lire = <T,>(nom: string): T =>
  JSON.parse(readFileSync(new URL(`../../testdata/commentaires/${nom}`, import.meta.url), 'utf8')) as T

const CAS = lire<{ cas: Cas[] }>('cas.json').cas
const ALEATOIRES = lire<{ cas: { texte: string; commentaires: string[] }[] }>('aleatoires.json').cas

/** Texte affiché par la vue lecture (balises retirées, entités décodées). */
function texteLecture(texte: string): string {
  return rendreMarkdown(texte)
    .html.replace(/<[^>]*>/g, ' ')
    .replace(/&lt;/g, '<')
    .replace(/&gt;/g, '>')
    .replace(/&quot;/g, '"')
    .replace(/&#39;/g, "'")
    .replace(/&amp;/g, '&')
}

/** Commentaires atténués par l'éditeur (décorations). */
function commentairesEditeur(texte: string): string[] {
  const s = EditorState.create({ doc: texte, extensions: [markdown({ base: markdownLanguage }), champCommentaires] })
  const res: string[] = []
  s.field(champCommentaires).deco.between(0, s.doc.length, (a, b) => {
    res.push(s.doc.sliceString(a, b))
  })
  return res
}

const zones = (texte: string) => zonesCommentaires(texte).map(([a, b]) => texte.slice(a, b))

describe('commentaires %% : définition commune (testdata/commentaires/cas.json)', () => {
  for (const c of CAS) {
    it(c.nom, () => {
      expect(zones(c.texte)).toEqual(c.commentaires)
      // Éditeur : exactement ces zones atténuées (CodeMirror normalise « \r\n » en « \n »).
      expect(commentairesEditeur(c.texte)).toEqual(c.commentaires.map((z) => z.replace(/\r\n/g, '\n')))
      // Lecture : le texte des commentaires n'apparaît pas, le reste si.
      const lu = texteLecture(c.texte)
      for (const m of c.masque) expect(lu, `masqué : ${m}`).not.toContain(m)
      for (const v of c.visible) expect(lu.replace(/\s+/g, ' '), `visible : ${v}`).toContain(v)
      expect(lu).not.toContain(MARQUE_COMMENTAIRE)
    })
  }
  it('cas aléatoires : mêmes commentaires que lors de la génération (le serveur les vérifie aussi)', () => {
    for (const c of ALEATOIRES) expect(zones(c.texte), JSON.stringify(c.texte)).toEqual(c.commentaires)
  })
})

describe('commentaires %% : structure préservée en lecture', () => {
  it('encadré : le commentaire ne coupe pas l’encadré', () => {
    const html = rendreMarkdown('> [!warning] Titre\n> avant\n> %%\n> SECRET\n>\n> %%\n> après').html
    expect(html).not.toContain('SECRET')
    expect(html.match(/class="callout /g)?.length).toBe(1)
    expect(html).not.toContain('<blockquote')
    expect(html).toMatch(/callout[\s\S]*avant[\s\S]*après/)
  })
  it('citation : idem', () => {
    const html = rendreMarkdown('> a\n> %%\n> SECRET\n>\n> %%\n> b').html
    expect(html.match(/<blockquote/g)?.length).toBe(1)
    expect(html).not.toContain('SECRET')
  })
  it('lignes conservées (repères de ligne) et paragraphe vide retiré', () => {
    const html = rendreMarkdown('a\n\n%%\nx\n%%\n\n# T', new Map(), { lignesSource: true }).html
    expect(html).toContain('data-ligne="7"')
    expect(html).not.toMatch(/<p>\s*<\/p>/)
  })
  it('commentaire seul puis « --- » : séparateur, pas de titre vide', () => {
    const html = rendreMarkdown('a\n\n%%x%%\n---\nb').html
    expect(html).toContain('<hr>')
    expect(html).not.toMatch(/<h2>/)
  })
  it('intégration placée dans un commentaire : ni rendue ni à résoudre', () => {
    const { cibles, html } = rendreMarkdown('%%\n![[cache.png]]\n%%\n![[vue.png]] %%[[lien]]%%')
    expect(cibles).toEqual(['vue.png'])
    expect(html).not.toContain('cache')
  })
  it('sommaire : mêmes commentaires que la lecture', () => {
    const titres = extraireTitres('# Un\ntexte %%\n# Caché\n\nsuite %% fin\n## Deux %%x%%\n%%y%%\n---\n')
    expect(titres.map((t) => t.texte)).toEqual(['Un', 'Deux'])
  })
  it('masquage : fins de ligne et « > » conservés, rien d’autre', () => {
    expect(masquerCommentaires('a %%x\r\n> y\n> > z%% b')).toBe(`a ${MARQUE_COMMENTAIRE}\r\n${MARQUE_COMMENTAIRE}\n${MARQUE_COMMENTAIRE} b`)
    expect(masquerCommentaires('> a %%x\n> y\n>> z%% b')).toBe(`> a ${MARQUE_COMMENTAIRE}\n>${MARQUE_COMMENTAIRE}\n>${MARQUE_COMMENTAIRE} b`)
    expect(masquerCommentaires('rien')).toBe('rien')
  })
  it('éditeur : commentaires repérés dans les cellules d’un tableau dessiné', () => {
    const doc = '| a `b |\n|---|\n| x %% SECRET %% ` |'
    const lignes = doc.split('\n')
    let pos = 0
    const t = tableauxDuTexte(
      lignes.map((l, i) => {
        const r = { texte: l, from: pos, sep: i < lignes.length - 1 ? '\n' : '' }
        pos += l.length + 1
        return r
      }),
    )[0]!
    const c = tableauAffiche(t, zonesCommentaires(doc)).corps[0]![0]!
    expect(c.commentaires?.map(([a, b]) => c.texte.slice(a, b))).toEqual(['%% SECRET %%'])
    expect(tableauAffiche(t).corps[0]![0]!.commentaires).toBeUndefined()
  })
  it('zones de code : blocs délimités, indentés, code en ligne par bloc', () => {
    const doc = 'a `b` c\n```js\nx\n```\n\n    ind\n\n# t `x\ny`'
    expect(zonesCode(doc).map(([a, b]) => doc.slice(a, b))).toEqual(['`b`', '```js\nx\n```\n', 'ind'])
  })
})
