// @vitest-environment jsdom
import { describe, expect, it } from 'vitest'
import { assainirHtml } from '../lecture/assainir'
import { rendreMarkdown } from '../lecture/rendu'
import { htmlVersMarkdown as v, nettoyerHtmlColle } from './htmlVersMarkdown'

const allerRetour = (md: string) => v(assainirHtml(rendreMarkdown(md).html))

describe('balises de base', () => {
  it('paragraphes et sauts de ligne', () => {
    expect(v('<p>Un</p><p>Deux<br>trois</p>')).toBe('Un\n\nDeux\ntrois')
    expect(v('<p>a<br><br>b</p>')).toBe('a\n\nb')
    expect(v('texte <div>ligne</div><div><br></div><div>fin</div>')).toBe('texte\n\nligne\n\nfin')
  })
  it('mise en forme en ligne', () => {
    expect(v('<p><strong>g</strong> <b>b</b> <em>i</em> <i>j</i> <s>s</s> <del>d</del> <strike>k</strike> <mark>m</mark> <code>c</code></p>')).toBe(
      '**g** **b** *i* *j* ~~s~~ ~~d~~ ~~k~~ ==m== `c`',
    )
  })
  it('espaces sortis des marques, marques vides supprimées, voisines fusionnées', () => {
    expect(v('<p>a<strong> gras </strong>b</p>')).toBe('a **gras** b')
    expect(v('<p>a<em> </em>b<strong></strong></p>')).toBe('a b')
    expect(v('<p><b>un</b><b>deux</b></p>')).toBe('**undeux**')
    expect(v('<p>a&nbsp;&nbsp;b    c</p>')).toBe('a b c')
  })
  it('code en ligne avec accents graves', () => {
    expect(v('<p><code>a`b</code></p>')).toBe('``a`b``')
    expect(v('<p><code>`x</code></p>')).toBe('`` `x ``')
    expect(v('<p><code>*pas* _échappé_</code></p>')).toBe('`*pas* _échappé_`')
  })
  it('titres', () => {
    expect(v('<h1>Un</h1><h2>Deux</h2><h3>Trois <em>x</em></h3><h6>Six</h6>')).toBe('# Un\n\n## Deux\n\n### Trois *x*\n\n###### Six')
    expect(v('<h2>a<br>b</h2>')).toBe('## a b')
    expect(v('<h2>C #</h2>')).toBe('## C \\#')
    expect(v('<h1> </h1>')).toBe('')
  })
  it('séparateur', () => {
    expect(v('<p>a</p><hr><p>b</p>')).toBe('a\n\n---\n\nb')
  })
  it('bloc de code avec langage et clôture plus longue', () => {
    expect(v('<pre><code class="language-js">let a = 1 * 2\n</code></pre>')).toBe('```js\nlet a = 1 * 2\n```')
    expect(v('<pre><code>```\nx\n```</code></pre>')).toBe('````\n```\nx\n```\n````')
    expect(v('<pre>brut  espacé</pre>')).toBe('```\nbrut  espacé\n```')
  })
  it('éléments ignorés et inconnus', () => {
    expect(v('<p>a<script>alert(1)</script><style>p{}</style><!-- c -->b</p>')).toBe('ab')
    expect(v('<section><p><u>souligné</u> <custom-x>inconnu</custom-x></p></section>')).toBe('souligné inconnu')
  })
  it('accepte un nœud DOM sans le modifier', () => {
    const d = document.createElement('div')
    d.innerHTML = '<b>a</b><b>b</b>'
    expect(v(d)).toBe('**ab**')
    expect(d.childNodes.length).toBe(2)
  })
})

describe('imbrications', () => {
  it('gras dans italique dans lien', () => {
    expect(v('<p><a href="https://ex.org"><em>voir <strong>ici</strong></em></a></p>')).toBe('[*voir **ici***](https://ex.org)')
  })
  it('listes à trois niveaux mixtes', () => {
    const html = '<ul><li>a<ol><li>un<ul><li>x</li></ul></li><li>deux</li></ol></li><li>b</li></ul>'
    expect(v(html)).toBe('- a\n    1. un\n        - x\n    2. deux\n- b')
  })
  it('liste numérotée avec début', () => {
    expect(v('<ol start="3"><li>c</li><li>d</li></ol>')).toBe('3. c\n4. d')
  })
  it('liste lâche (paragraphes) rendue compacte', () => {
    expect(v('<ul><li><p>a</p></li><li><p>b</p></li></ul>')).toBe('- a\n- b')
    expect(v('<ul><li><p>a</p><p>suite</p></li></ul>')).toBe('- a\n\n    suite')
  })
  it('cases à cocher (rendu de l’application et champs)', () => {
    expect(v('<ul><li class="tache"><span class="case-tache"></span>à faire</li><li><span class="case-tache cochee"></span>fait</li></ul>')).toBe(
      '- [ ] à faire\n- [x] fait',
    )
    expect(v('<ul><li><input type="checkbox" checked> oui</li><li><input type="checkbox"> non</li></ul>')).toBe('- [x] oui\n- [ ] non')
  })
  it('liste dans une citation, citation imbriquée', () => {
    expect(v('<blockquote><p>Intro</p><ul><li>a</li><li>b</li></ul></blockquote>')).toBe('> Intro\n>\n> - a\n> - b')
    expect(v('<blockquote><p>a</p><blockquote><p>b</p></blockquote></blockquote>')).toBe('> a\n>\n> > b')
    expect(v('<blockquote>a<br>b</blockquote>')).toBe('> a\n> b')
  })
  it('tableau', () => {
    expect(v('<table><thead><tr><th>a|b</th><th class="aligne-centre">c</th></tr></thead><tbody><tr><td>1</td><td><b>2</b></td></tr></tbody></table>')).toBe(
      '| a\\|b | c |\n| --- | :-: |\n| 1 | **2** |',
    )
  })
  it('encadré (callout)', () => {
    const html = assainirHtml(rendreMarkdown('> [!warning] Attention\n> corps *ici*').html)
    expect(v(html)).toBe('> [!warning] Attention\n> corps *ici*')
  })
})

describe('liens et images', () => {
  it('lien externe, adresse avec parenthèses ou espaces', () => {
    expect(v('<a href="https://ex.org/a">texte</a>')).toBe('[texte](https://ex.org/a)')
    expect(v('<a href="https://fr.wikipedia.org/wiki/A_(b)">wiki</a>')).toBe('[wiki](<https://fr.wikipedia.org/wiki/A_(b)>)')
    expect(v('<a href="mailto:a@b.fr">écrire</a>')).toBe('[écrire](mailto:a@b.fr)')
  })
  it('autolien', () => {
    expect(v('<a href="https://ex.org/x_y">https://ex.org/x_y</a>')).toBe('https://ex.org/x_y')
    expect(v('<a href="mailto:a@b.fr">a@b.fr</a>')).toBe('<a@b.fr>')
  })
  it('adresses dangereuses retirées', () => {
    expect(v('<a href="javascript:alert(1)">clic</a>')).toBe('clic')
    expect(v('<a href="data:text/html,x">clic</a>')).toBe('clic')
  })
  it('liens internes de l’application', () => {
    expect(v('<a class="lien-interne absent" data-cible="Ma note">Ma note</a>')).toBe('[[Ma note]]')
    expect(v('<a class="lien-interne" data-cible="N" data-chemin="d/N.md" href="#/d/N.md">alias</a>')).toBe('[[N|alias]]')
    expect(v('<a class="lien-interne" data-cible="N" data-sous="T">N › T</a>')).toBe('[[N#T]]')
    expect(v('<a class="lien-interne" data-titre="Plan">Plan</a>')).toBe('[[#Plan]]')
  })
  it('images et intégrations', () => {
    expect(v('<img src="/api/brut?chemin=Pi%C3%A8ces%2Fa.png" alt="x">')).toBe('![[Pièces/a.png]]')
    expect(v('<span class="integration integration-image" data-chemin="a.png" data-largeur="200">a.png</span>')).toBe('![[a.png|200]]')
    expect(v('<p><img src="https://ex.org/i.png" alt="logo"></p>')).toBe('![logo](https://ex.org/i.png)')
    expect(v('<p><img src="data:image/png;base64,AAA"></p>')).toBe('')
  })
  it('étiquette gardée telle quelle', () => {
    expect(v('<p>voir <span class="etiquette" data-etiquette="projet_x">#projet_x</span></p>')).toBe('voir #projet_x')
  })
})

describe('échappements', () => {
  it('caractères de mise en forme', () => {
    expect(v('<p>2 * 3 et a*b</p>')).toBe('2 \\* 3 et a\\*b')
    expect(v('<p>snake_case et _seul_</p>')).toBe('snake_case et \\_seul\\_')
    expect(v('<p>[x] crochets \\ barre `accent`</p>')).toBe('\\[x\\] crochets \\\\ barre \\`accent\\`')
    expect(v('<p>&lt;b&gt; littéral, 3 &lt; 4 &gt; 2</p>')).toBe('\\<b> littéral, 3 < 4 > 2')
    expect(v('<p>~~non~~ ==non== %%non%% a~b a=b</p>')).toBe('\\~\\~non\\~\\~ \\=\\=non\\=\\= \\%\\%non\\%\\% a~b a=b')
    expect(v('<p>&amp;amp; &amp; seul</p>')).toBe('\\&amp; & seul')
  })
  it('débuts de ligne', () => {
    expect(v('<p># pas un titre</p>')).toBe('\\# pas un titre')
    expect(v('<p>#motclé</p>')).toBe('#motclé')
    expect(v('<p>1. pas une liste</p>')).toBe('1\\. pas une liste')
    expect(v('<p>2) non plus</p>')).toBe('2\\) non plus')
    expect(v('<p>- tiret</p><p>+ plus</p><p>&gt; cite</p>')).toBe('\\- tiret\n\n\\+ plus\n\n\\> cite')
    expect(v('<p>a<br>---</p>')).toBe('a\n\\---')
    expect(v('<p>a<br>===</p>')).toBe('a\n\\=\\=\\=')
  })
  it('pas d’échappement excessif', () => {
    expect(v("<p>L'été, à 10.5 €, c-à-d (ok) ! # 3 - 2 + 1 = 2.</p>")).toBe("L'été, à 10.5 €, c-à-d (ok) ! # 3 - 2 + 1 = 2.")
  })
})

describe('collage', () => {
  it('Word : listes mso-list, o:p, spans stylés', () => {
    const word = `<html xmlns:o="urn:schemas-microsoft-com:office:office"><head><meta charset="utf-8"><style>p.MsoNormal{margin:0}</style></head><body>
<!--StartFragment-->
<p class="MsoNormal">Bonjour <span style="font-weight:bold">gras</span> et <span style="font-style:italic">italique</span><o:p></o:p></p>
<p class="MsoListParagraphCxSpFirst" style="text-indent:-18pt;mso-list:l0 level1 lfo1"><![if !supportLists]><span style="font-family:Symbol;mso-list:Ignore">·<span style="font:7pt">&nbsp;&nbsp;</span></span><![endif]>Premier<o:p></o:p></p>
<p class="MsoListParagraphCxSpMiddle" style="mso-list:l0 level2 lfo1"><![if !supportLists]><span style="mso-list:Ignore">o<span>&nbsp;</span></span><![endif]>Sous-point<o:p></o:p></p>
<p class="MsoListParagraphCxSpLast" style="mso-list:l0 level1 lfo1"><![if !supportLists]><span style="mso-list:Ignore">·<span>&nbsp;</span></span><![endif]>Second<o:p></o:p></p>
<p class="MsoListParagraph" style="mso-list:l1 level1 lfo2"><span style="mso-list:Ignore">1.<span>&nbsp;</span></span>Numéro</p>
<p class="MsoNormal"><o:p>&nbsp;</o:p></p>
<!--EndFragment--></body></html>`
    const propre = nettoyerHtmlColle(word)
    expect(propre).not.toMatch(/style|class=|o:p|mso/i)
    expect(v(propre)).toBe('Bonjour **gras** et *italique*\n\n- Premier\n    - Sous-point\n- Second\n\n1. Numéro')
  })
  it('Google Docs : enveloppe <b> non grasse, spans font-weight:700', () => {
    const gdocs =
      '<meta charset="utf-8"><b style="font-weight:normal;" id="docs-internal-guid-abc"><p dir="ltr" style="line-height:1.38"><span style="font-weight:400">Texte </span><span style="font-weight:700">fort</span><span style="font-weight:400;font-style:italic"> penché</span></p><ul><li dir="ltr"><p dir="ltr"><span style="font-weight:400">point</span></p></li></ul></b>'
    const propre = nettoyerHtmlColle(gdocs)
    expect(propre).not.toMatch(/style|id=|dir=/)
    expect(v(propre)).toBe('Texte **fort** *penché*\n\n- point')
  })
  it('page web : scripts, gestionnaires, javascript: et images externes retirés', () => {
    const web =
      '<div class="x" onclick="vol()"><h4 id="t">Titre</h4><p style="color:red">Lien <a href="javascript:alert(1)" onmouseover="x()">piège</a> et <a href="https://ex.org" target="_blank">bon</a></p><script>alert(1)</script><img src="https://pistage.example/p.gif"><img src="/api/brut?chemin=a.png" onerror="x()"><iframe src="https://ex.org"></iframe><style>*{}</style></div>'
    const propre = nettoyerHtmlColle(web)
    expect(propre).not.toMatch(/onclick|onmouseover|onerror|javascript:|script|pistage|iframe|style|class=|id=|target/)
    expect(propre).toContain('<h3>Titre</h3>')
    expect(v(propre)).toBe('### Titre\n\nLien piège et [bon](https://ex.org)\n\n![[a.png]]')
  })
  it('garde les cases et liens internes de l’application, le langage des blocs de code', () => {
    const propre = nettoyerHtmlColle(
      '<ul><li><span class="case-tache cochee" role="img"></span>fait</li></ul><p><a class="lien-interne" data-cible="N" href="#/N.md" tabindex="0">N</a></p><pre><code class="language-go hljs">x := 1</code></pre>',
    )
    expect(propre).not.toMatch(/role=|tabindex|hljs|href="#/)
    expect(v(propre)).toBe('- [x] fait\n\n[[N]]\n\n```go\nx := 1\n```')
  })
})

describe('aller-retour Markdown → HTML → Markdown', () => {
  const cas = [
    '# Titre 1',
    '## Titre 2\n\n### Titre 3',
    'Un paragraphe simple.',
    'Ligne un\nligne deux',
    'Premier.\n\nSecond.',
    '**gras** *italique* ~~barré~~ ==surligné== `code`',
    '*italique **et gras** dedans*',
    '[lien](https://exemple.org/page?a=1&b=2)',
    '[[Note]] et [[Dossier/Autre|alias]] et [[N#Partie]]',
    'https://exemple.org/x',
    '- un\n- deux\n    - sous\n        - sous-sous\n- trois',
    '1. un\n2. deux\n    1. a\n    2. b',
    '- [ ] à faire\n- [x] fait',
    '> citation\n> sur deux lignes',
    '> a\n>\n> - b\n> - c',
    '```js\nconst a = 1 * 2 // _x_\n```',
    'avant\n\n---\n\naprès',
    '2 \\* 3, \\_x\\_, \\[x\\], \\\\, \\`, snake_case',
    '\\# pas un titre\n\n1\\. pas une liste',
    '| a | b |\n| --- | :-: |\n| 1 | **2** |',
    '> [!tip] Astuce\n> contenu',
    'texte #etiquette fin',
  ]
  for (const md of cas) {
    it(JSON.stringify(md), () => {
      expect(allerRetour(md)).toBe(md)
    })
  }
  it('stable après un second passage', () => {
    for (const md of cas) expect(allerRetour(allerRetour(md))).toBe(md)
  })
})
