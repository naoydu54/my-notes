import { describe, expect, it } from 'vitest'
import { extraireSection, rendreMarkdown, separerFrontmatter } from './rendu'

const rendre = (md: string, res: Record<string, string | null> = {}) =>
  rendreMarkdown(md, new Map(Object.entries(res))).html

describe('sécurité du rendu', () => {
  it('le HTML d’une note est affiché comme du texte', () => {
    const html = rendre('<script>alert(1)</script>\n\n<img src=x onerror=alert(1)> <b>gras</b>')
    expect(html).not.toContain('<script')
    expect(html).not.toContain('<img')
    expect(html).not.toContain('<b>')
    expect(html).toContain('&lt;script&gt;alert(1)&lt;/script&gt;')
  })
  it.each(['javascript:alert(1)', 'JaVaScRiPt:alert(1)', 'data:text/html,<b>x</b>', 'vbscript:x', 'file:///etc/passwd'])(
    'lien %s neutralisé',
    (url) => {
      const html = rendre(`[clic](${url}) et <${url}>`)
      expect(html).not.toMatch(/href="(?!#)/)
      expect(html.toLowerCase()).not.toContain('href="javascript')
    },
  )
  it('les liens externes s’ouvrent dans un nouvel onglet sans référent', () => {
    expect(rendre('[x](https://exemple.fr)')).toContain(
      '<a href="https://exemple.fr" target="_blank" rel="noopener noreferrer" class="lien-externe">x</a>',
    )
  })
  it('les images externes ne sont jamais chargées', () => {
    const html = rendre('![photo](https://exemple.fr/a.png)')
    expect(html).not.toContain('<img')
    expect(html).toContain('Image externe')
  })
  it('les attributs produits par les greffons sont échappés', () => {
    const html = rendre('[[a"><script>x</script>]] ![["onload=x]]', { 'a"><script>x</script>': null })
    expect(html).not.toContain('<script')
    expect(html).toContain('&quot;')
  })
})

describe('liens et intégrations façon Obsidian', () => {
  it('collecte les cibles à résoudre', () => {
    const { cibles } = rendreMarkdown('[[A]] [[B|alias]] ![[c.png|300]] [[D#Titre]] [t](Dossier/E.md) `[[pas]]`\n```\n[[non]]\n```')
    expect(cibles.sort()).toEqual(['A', 'B', 'D', 'Dossier/E.md', 'c.png'])
  })
  it('lien résolu, alias, lien absent', () => {
    const html = rendre('[[A]] [[B|Mon alias]] [[Absente]]', { A: 'Dossier/A.md', B: 'B.md', Absente: null })
    expect(html).toContain('<a class="lien-interne" href="#/Dossier/A.md" data-cible="A" data-chemin="Dossier/A.md">A</a>')
    expect(html).toContain('>Mon alias</a>')
    expect(html).toContain('class="lien-interne absent"')
  })
  it('intégrations : image avec largeur, PDF, note, dessin, introuvable', () => {
    const html = rendre('![[i.png|300]] ![[d.pdf]] ![[N#Partie]] ![[x.excalidraw]] ![[manque.png]] ![[s.drawio.svg]]', {
      'i.png': 'img/i.png',
      'd.pdf': 'd.pdf',
      N: 'N.md',
      'x.excalidraw': 'Dessins/x.excalidraw',
      'manque.png': null,
      's.drawio.svg': 's.drawio.svg',
    })
    expect(html).toContain('data-chemin="img/i.png" data-genre="image" data-largeur="300"')
    expect(html).toContain('data-genre="pdf"')
    expect(html).toContain('data-genre="note" data-sous="Partie"')
    expect(html).toContain('data-chemin="Dessins/x.excalidraw" data-genre="dessin"')
    expect(html).toContain('<span class="integration-absente">Introuvable : manque.png</span>')
    expect(html).toContain('data-genre="drawio"')
  })
  it('lien Markdown relatif vers une note', () => {
    expect(rendre('[t](Dossier/Ma%20note.md)', { 'Dossier/Ma note.md': 'Dossier/Ma note.md' })).toContain(
      'href="#/Dossier/Ma%20note.md"',
    )
  })
  it('étiquettes, surlignage, cases à cocher, barré', () => {
    const html = rendre('#projet/a et #123 ==important== ~~non~~\n\n- [ ] à faire\n- [x] fait')
    expect(html).toContain('data-etiquette="projet/a" title="Notes avec cette étiquette">#projet/a</span>')
    expect(html).toContain('#123')
    expect(html).not.toContain('>#123</span>')
    expect(html).toContain('<mark>important</mark>')
    expect(html).toContain('<s>non</s>')
    expect(html).toContain('<span class="case-tache" role="img" aria-label="Tâche à faire"></span>à faire')
    expect(html).toContain('<span class="case-tache cochee"')
  })
  it('notes de bas de page simples', () => {
    const html = rendre('Texte[^1] et[^x].\n\n[^1]: Première **note**.')
    expect(html).toContain('<sup class="renvoi"><a role="link" tabindex="0" data-renvoi="1">1</a></sup>')
    expect(html).toContain('[^x]') // non définie : laissée telle quelle
    expect(html).toContain('<li data-note="1">Première <strong>note</strong>.</li>')
  })
  it('syntaxes non reconnues affichées telles quelles', () => {
    const html = rendre('$$x$$ [[ ouvert')
    expect(html).toContain('$$x$$ [[ ouvert')
  })
  it('commentaires %% … %% masqués (en ligne et en bloc), comme dans Obsidian', () => {
    const enLigne = rendre('avant %%secret%% après')
    expect(enLigne).toContain('avant  après')
    expect(enLigne).not.toContain('secret')
    expect(enLigne).not.toContain('%%')
    const bloc = rendre('début\n\n%%\nsecret\n\n![[cache.png]]\n%%\n\nfin')
    expect(bloc).not.toContain('secret')
    expect(bloc).not.toContain('cache')
    expect(bloc).toContain('<p>début</p>')
    expect(bloc).toContain('<p>fin</p>')
    // Sur plusieurs lignes d'un paragraphe.
    expect(rendre('a %%x\ny%% b')).not.toMatch(/[xy]/)
    // Fermé puis texte sur la même ligne.
    expect(rendre('%%x%% visible')).toContain('visible')
    // Non refermé : masqué jusqu'à la fin.
    expect(rendre('a\n\n%%\nsecret\n\nencore')).not.toContain('secret')
    // Pas dans le code.
    expect(rendre('`%%code%%`')).toContain('<code>%%code%%</code>')
    expect(rendre('```\n%%\nbloc\n%%\n```')).toContain('%%\nbloc\n%%')
  })
  it('intégration placée dans un commentaire : ni rendue ni à résoudre', () => {
    const { cibles, html } = rendreMarkdown('%%\n![[cache.png]]\n%%\n![[vue.png]] %%[[lien]]%%')
    expect(cibles).toEqual(['vue.png'])
    expect(html).not.toContain('cache')
  })
  it('code coloré plus tard : classe de langage conservée, contenu échappé', () => {
    expect(rendre('```js\nif (a < b) {}\n```')).toContain('<pre><code class="language-js">if (a &lt; b) {}\n</code></pre>')
  })
})

describe('frontmatter', () => {
  it('tableau de propriétés', () => {
    const html = rendre('---\ntitre: "Mon titre"\ntags: [a, b]\nliste:\n  - x\n  - y\n---\n# Corps')
    expect(html).toContain('<table class="proprietes"><tbody><tr><th scope="row">titre</th><td>Mon titre</td></tr>')
    expect(html).toContain('<td>a, b</td>')
    expect(html).toContain('<td>x, y</td>')
    expect(html).toContain('<h1>Corps</h1>')
    expect(html).not.toContain('<hr>')
  })
  it('YAML complexe affiché brut et échappé', () => {
    const html = rendre('---\nobjet: {a: 1}\n  bizarre\n---\ntexte')
    expect(html).toContain('<pre class="frontmatter-brut">')
  })
  it('frontmatter avec BOM et CRLF', () => {
    expect(separerFrontmatter('﻿---\r\na: 1\r\n---\r\nx').corps).toBe('x')
  })
  it('pas de frontmatter', () => {
    expect(separerFrontmatter('texte\n---\n').frontmatter).toBeNull()
  })
})

describe('extraireSection', () => {
  const note = '# Un\na\n## Deux\nb\n### Trois\nc\n## Quatre\nd\nparagraphe ^bloc1\n```\n# pas un titre\n```'
  it('titre jusqu’au suivant de même niveau', () => {
    expect(extraireSection(note, 'Deux')).toBe('## Deux\nb\n### Trois\nc')
    expect(extraireSection(note, 'deux')).toBe('## Deux\nb\n### Trois\nc')
  })
  it('bloc ^id', () => {
    expect(extraireSection(note, '^bloc1')).toBe('d\nparagraphe')
  })
  it('introuvable', () => {
    expect(extraireSection(note, 'pas un titre')).toBeNull()
  })
})

describe('performance : notes piégées (temps linéaire)', () => {
  const KIO = 1024
  const mesurer = (f: () => void) => {
    const d = performance.now()
    f()
    return performance.now() - d
  }
  const piege = (motif: string, kio: number) => motif.repeat(Math.ceil((kio * KIO) / motif.length))

  // Règles propres à l'application : 1 Mio en moins d'une seconde.
  it.each([
    ['==', '== a'],
    ['#', ' #a'],
    ['#long', ' #' + 'a'.repeat(5000)],
    ['==long', '==' + 'a'.repeat(5000)],
  ])('1 Mio de « %s » en moins d’une seconde', (_nom, motif) => {
    expect(mesurer(() => rendreMarkdown(piege(motif, 1024)))).toBeLessThan(1000)
  })

  // Crochets : markdown-it lui-même met ~1 s par Mio sur ce type de texte ; on
  // vérifie que le coût reste linéaire (×4 de texte → au plus ×6 de temps) et
  // que nos règles n'ajoutent presque rien à markdown-it seul.
  it.each([['[^'], ['[['], ['![['], ['[^1']])('« %s » : temps linéaire', (motif) => {
    const petit = mesurer(() => rendreMarkdown(piege(motif, 256)))
    const grand = mesurer(() => rendreMarkdown(piege(motif, 1024) + '\n\n[^1]: note'))
    expect(grand).toBeLessThan(6 * petit + 100)
    expect(grand).toBeLessThan(5000)
  })
})

describe('cases cliquables : ligne source', () => {
  const lignes = (html: string) => [...html.matchAll(/data-ligne="(\d+)"/g)].map((m) => Number(m[1]))
  const cases = (html: string) =>
    [...html.matchAll(/class="case-tache[^"]*"[^>]*data-ligne="(\d+)"/g)].map((m) => Number(m[1]))

  it('sans frontmatter', () => {
    const html = rendreMarkdown('Texte\n\n- [ ] un\n- [x] deux\n  - [ ] trois', new Map(), { lignesSource: true }).html
    expect(cases(html)).toEqual([3, 4, 5])
    expect(html).toContain('aria-checked="true"')
    expect(html).toContain('role="checkbox"')
  })
  it('avec frontmatter (lignes retirées comptées), BOM et CRLF', () => {
    const html = rendreMarkdown('﻿---\r\ntags: [a]\r\nx: 1\r\n---\r\n\r\n- [ ] tâche', new Map(), { lignesSource: true }).html
    expect(cases(html)).toEqual([6])
  })
  it('frontmatter vide', () => {
    expect(cases(rendreMarkdown('---\n---\n- [ ] a', new Map(), { lignesSource: true }).html)).toEqual([3])
  })
  it('liste numérotée et case dans une citation (non cochable)', () => {
    const html = rendreMarkdown('1. [ ] a\n\n> - [ ] cité', new Map(), { lignesSource: true }).html
    expect(cases(html)).toEqual([1])
    expect(html.match(/case-tache/g)?.length).toBe(2)
  })
  it('titres numérotés pour le sommaire', () => {
    const html = rendreMarkdown('---\na: 1\n---\n# Un\n\ntexte\n## Deux', new Map(), { lignesSource: true }).html
    expect(lignes(html)).toEqual([4, 7])
  })
  it('sans l’option : cases inertes, aucune ligne', () => {
    const html = rendreMarkdown('- [ ] a\n# T').html
    expect(html).not.toContain('data-ligne')
    expect(html).toContain('role="img"')
  })
})

describe('étiquettes et page publique', () => {
  it('étiquette cliquable dans la vue normale', () => {
    expect(rendreMarkdown('voir #projet/x').html).toContain('data-etiquette="projet/x"')
  })
  it('page publique : liens vers des notes en simple texte, étiquettes inertes', () => {
    const res = new Map<string, string | null>([['Autre', 'Autre.md'], ['photo.png', 'photo.png']])
    const html = rendreMarkdown(
      '[[Autre|alias]] [x](Autre.md) [ext](https://exemple.fr) #tag ![[photo.png]] ![[Note intégrée]]',
      res,
      { public: true },
    ).html
    expect(html).not.toContain('lien-interne')
    expect(html).not.toContain('Autre.md')
    expect(html).toContain('<span class="lien-texte">alias</span>')
    expect(html).toContain('<span class="lien-texte">x</span>')
    expect(html).toContain('href="https://exemple.fr"')
    expect(html).toContain('<span class="etiquette">#tag</span>')
    expect(html).toContain('data-chemin="photo.png"')
    expect(html).toContain('<span class="lien-texte">Note intégrée</span>')
    expect(html).not.toContain('Introuvable')
  })
})

describe('tableaux', () => {
  it('alignements rendus par des classes, sans attribut style ; barre échappée', () => {
    const html = rendre('| a | b | c | d |\n|:--|:-:|--:|---|\n| 1 | `x\\|y` | 3 | 4 |\n')
    expect(html).not.toContain('style=')
    expect(html).toContain('<th class="aligne-gauche">a</th>')
    expect(html).toContain('<th class="aligne-centre">b</th>')
    expect(html).toContain('<td class="aligne-droite">3</td>')
    expect(html).toContain('<td>4</td>')
    expect(html).toContain('<code>x|y</code>')
  })
})
