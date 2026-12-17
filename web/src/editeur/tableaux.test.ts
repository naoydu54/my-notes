import MarkdownIt from 'markdown-it'
import { describe, expect, it } from 'vitest'
import {
  ajouterColonne,
  ajouterLigne,
  alignerColonne,
  alignerColonnes,
  appliquerModifications,
  entree,
  lignesDuTexte,
  morceauxCellule,
  supprimerColonne,
  supprimerLigne,
  tableauAffiche,
  tableauEn,
  tableauxDuTexte,
  tabulation,
  type Resultat,
  type ResultatOuErreur,
  type Tableau,
} from './tableaux'

const analyser = (texte: string) => tableauxDuTexte(lignesDuTexte(texte))

/** Le seul tableau du texte. */
function seul(texte: string): Tableau {
  const t = analyser(texte)
  expect(t).toHaveLength(1)
  return t[0]!
}

/** Position du marqueur « ‸ » retiré du texte. */
function avecCurseur(s: string): { texte: string; pos: number } {
  const pos = s.indexOf('‸')
  return { texte: s.replace('‸', ''), pos }
}

/** Applique un résultat ; renvoie le texte et le texte marqué de la sélection ([…] ou ‸). */
function appliquer(texte: string, r: ResultatOuErreur | null) {
  if (r === null || 'erreur' in r) throw new Error('résultat attendu')
  const apres = appliquerModifications(texte, r.changes)
  const { anchor, head } = r.selection
  const marque =
    anchor === head
      ? apres.slice(0, anchor) + '‸' + apres.slice(anchor)
      : apres.slice(0, anchor) + '[' + apres.slice(anchor, head) + ']' + apres.slice(head)
  return { apres, marque }
}

/** Vérifie que rien n'a changé hors des lignes du tableau. */
function horsTableauIntact(texte: string, t: Tableau, r: Resultat) {
  for (const c of r.changes) {
    expect(c.from).toBeGreaterThanOrEqual(t.from)
    expect(c.to).toBeLessThanOrEqual(t.to)
  }
  const apres = appliquerModifications(texte, r.changes)
  expect(apres.startsWith(texte.slice(0, t.from))).toBe(true)
  expect(apres.endsWith(texte.slice(t.to))).toBe(true)
}

describe('lignesDuTexte', () => {
  it('conserve LF, CRLF et l’absence de fin', () => {
    expect(lignesDuTexte('a\r\nb\nc')).toEqual([
      { texte: 'a', from: 0, sep: '\r\n' },
      { texte: 'b', from: 3, sep: '\n' },
      { texte: 'c', from: 5, sep: '' },
    ])
    expect(lignesDuTexte('\r\n')).toEqual([
      { texte: '', from: 0, sep: '\r\n' },
      { texte: '', from: 2, sep: '' },
    ])
  })
})

describe('reconnaissance des tableaux', () => {
  const md = new MarkdownIt({ html: false })
  /** Nombre de tableaux et de lignes selon markdown-it (la vue lecture). */
  const lecture = (texte: string) => {
    const jetons = md.parse(texte, {})
    return jetons.filter((j) => j.type === 'table_open').map((j) => (j.map ? j.map[1] - j.map[0] : 0))
  }

  it.each([
    ['bords présents', '| a | b |\n| --- | --- |\n| 1 | 2 |\n', [3]],
    ['sans bords', 'a | b\n--- | ---\n1 | 2\n', [3]],
    ['bord gauche seul', '| a | b\n|---|---\n| 1 | 2\n', [3]],
    ['bord droit seul', 'a | b |\n---|---|\n1 | 2 |\n', [3]],
    ['une colonne', '| a |\n| - |\n| 1 |\n', [3]],
    ['en-tête seul', '| a | b |\n|---|---|\n', [2]],
    ['indentation de 3 espaces', '   | a |\n   |---|\n', [2]],
    ['interrompt un paragraphe', 'texte\n| a | b |\n|---|---|\n| 1 | 2 |\n', [3]],
    ['ligne sans barre dans le corps', '| a | b |\n|---|---|\n| 1 | 2 |\nsuite\n', [4]],
    ['fin sur ligne vide', '| a |\n|---|\n| 1 |\n\n| 2 |\n', [3]],
    ['fin sur titre', '| a |\n|---|\n# Titre\n', [2]],
    ['fin sur liste', '| a |\n|---|\n- x\n', [2]],
    ['fin sur citation', '| a |\n|---|\n> x\n', [2]],
    ['fin sur séparateur', '| a |\n|---|\n***\n', [2]],
    ['fin sur bloc de code', '| a |\n|---|\n```\n| x |\n```\n', [2]],
    ['deux tableaux', '| a |\n|---|\n\n| b |\n|---|\n| 1 |\n', [2, 3]],
    ['nombre de colonnes différent : pas un tableau', '| a | b |\n| --- |\n', []],
    ['séparation invalide', '| a | b |\n| --- | x |\n', []],
    ['en-tête sans barre (titre setext)', 'Titre\n---\n', []],
    ['indentation de 4 espaces (code)', '    | a |\n    |---|\n', []],
    ['tiret suivi d’un espace (liste)', 'a | b\n- | -\n', []],
    ['dans un bloc de code', '```\n| a |\n|---|\n```\n', []],
    ['dans un bloc ~~~', '~~~md\n| a |\n|---|\n~~~\n', []],
    ['barre échappée dans l’en-tête', '| a \\| b | c |\n|---|---|\n', [2]],
  ])('%s', (_nom, texte, attendu) => {
    const t = analyser(texte)
    expect(t.map((x) => x.lignes.length)).toEqual(attendu)
    // Même décision que la vue lecture.
    expect(lecture(texte)).toEqual(attendu)
  })

  it('pas de tableau dans le frontmatter', () => {
    const texte = '---\na: | x |\nb: |---|\n---\n| a |\n|---|\n'
    const t = analyser(texte)
    expect(t).toHaveLength(1)
    expect(t[0]!.from).toBe(texte.indexOf('| a |'))
  })

  it('cellules, positions et alignements', () => {
    const texte = 'avant\n| Nom | `a\\|b` | x \\| y |\n|:---|:---:|---:|\n| é | | **g** |\n'
    const t = seul(texte)
    expect(t.from).toBe(6)
    expect(t.to).toBe(texte.length - 1)
    expect(t.alignements).toEqual(['gauche', 'centre', 'droite'])
    expect(t.colonnes).toBe(3)
    const tete = t.lignes[0]!
    expect(tete.bordGauche && tete.bordDroit).toBe(true)
    expect(tete.cellules.map((c) => c.texte)).toEqual(['Nom', '`a\\|b`', 'x \\| y'])
    for (const c of tete.cellules) expect(texte.slice(c.from, c.to)).toBe(c.texte)
    const corps = t.lignes[2]!
    expect(corps.cellules.map((c) => c.texte)).toEqual(['é', '', '**g**'])
    // Cellule vide : point d'insertion entre les barres.
    const vide = corps.cellules[1]!
    expect(vide.from).toBe(vide.to)
    expect(texte[vide.debut - 1]).toBe('|')
  })

  it('code en ligne contenant une barre non échappée : sépare les cellules (comme GFM et la vue lecture)', () => {
    const t = seul('| `a|b` |\n|---|---|\n')
    expect(t.lignes[0]!.cellules.map((c) => c.texte)).toEqual(['`a', 'b`'])
  })

  it('CRLF : positions justes et fin de ligne retenue', () => {
    const texte = '| a | b |\r\n|---|---|\r\n| 1 | 2 |\r\n\r\nfin'
    const t = seul(texte)
    expect(t.sep).toBe('\r\n')
    expect(texte.slice(t.from, t.to)).toBe('| a | b |\r\n|---|---|\r\n| 1 | 2 |')
    for (const l of t.lignes) for (const c of l.cellules) expect(texte.slice(c.from, c.to)).toBe(c.texte)
  })

  it('tableauEn : bornes comprises', () => {
    const texte = 'x\n| a |\n|---|\n\ny'
    const ts = analyser(texte)
    expect(tableauEn(ts, 1)).toBeNull()
    expect(tableauEn(ts, 2)).not.toBeNull()
    expect(tableauEn(ts, texte.indexOf('\n\ny'))).not.toBeNull()
    expect(tableauEn(ts, texte.indexOf('\n\ny') + 1)).toBeNull()
    expect(tableauEn(ts, texte.length)).toBeNull()
  })
})

describe('affichage', () => {
  it('colonnes inégales : complétées ou tronquées comme la vue lecture', () => {
    const texte = '| a | b |\n|---|---|\n| 1 |\n| 1 | 2 | 3 |\n'
    const t = seul(texte)
    const a = tableauAffiche(t)
    expect(a.entete.map((c) => c.texte)).toEqual(['a', 'b'])
    expect(a.corps.map((l) => l.map((c) => c.texte))).toEqual([
      ['1', ''],
      ['1', '2'],
    ])
    // Cellule manquante : clic = fin de la ligne.
    expect(t.from + a.corps[0]![1]!.pos).toBe(t.lignes[2]!.to)
    expect(t.from + a.corps[0]![0]!.pos).toBe(texte.indexOf('1') + 1)
  })

  it('mise en forme simple, jamais de HTML interprété', () => {
    expect(morceauxCellule('**gras** et *ital* `co\\|de` ~~b~~ ==s==')).toEqual([
      { genre: 'gras', enfants: [{ genre: 'texte', texte: 'gras' }] },
      { genre: 'texte', texte: ' et ' },
      { genre: 'italique', enfants: [{ genre: 'texte', texte: 'ital' }] },
      { genre: 'texte', texte: ' ' },
      { genre: 'code', texte: 'co|de' },
      { genre: 'texte', texte: ' ' },
      { genre: 'barre', enfants: [{ genre: 'texte', texte: 'b' }] },
      { genre: 'texte', texte: ' ' },
      { genre: 'surligne', enfants: [{ genre: 'texte', texte: 's' }] },
    ])
    expect(morceauxCellule('[site](https://x.fr) [[Note\\|alias]] [[Autre#Partie]]')).toEqual([
      { genre: 'lien', url: 'https://x.fr', enfants: [{ genre: 'texte', texte: 'site' }] },
      { genre: 'texte', texte: ' ' },
      { genre: 'lienInterne', interieur: 'Note|alias', texte: 'alias' },
      { genre: 'texte', texte: ' ' },
      { genre: 'lienInterne', interieur: 'Autre#Partie', texte: 'Autre › Partie' },
    ])
    expect(morceauxCellule('<b>x</b> a\\|b \\*c\\* snake_case_x')).toEqual([
      { genre: 'texte', texte: '<b>x</b> a|b *c* snake_case_x' },
    ])
    expect(morceauxCellule('**non fermé')).toEqual([{ genre: 'texte', texte: '**non fermé' }])
  })
})

describe('Tab et Maj+Tab', () => {
  const T = 'avant\n| a | bb |\n|---|---|\n| 1 |  |\n'

  it.each([
    ['cellule suivante de l’en-tête', 'avant\n| a‸ | bb |\n|---|---|\n| 1 |  |\n', 1, 'avant\n| a | [bb] |\n|---|---|\n| 1 |  |\n'],
    ['saute la séparation', 'avant\n| a | bb‸ |\n|---|---|\n| 1 |  |\n', 1, 'avant\n| a | bb |\n|---|---|\n| [1] |  |\n'],
    ['depuis la séparation', 'avant\n| a | bb |\n|-‸--|---|\n| 1 |  |\n', 1, 'avant\n| a | bb |\n|---|---|\n| [1] |  |\n'],
    ['cellule vide : curseur dedans', 'avant\n| a | bb |\n|---|---|\n| 1‸ |  |\n', 1, 'avant\n| a | bb |\n|---|---|\n| 1 | ‸ |\n'],
    ['avant la première barre', 'avant\n‸| a | bb |\n|---|---|\n| 1 |  |\n', 1, 'avant\n| [a] | bb |\n|---|---|\n| 1 |  |\n'],
    ['Maj+Tab : précédente', 'avant\n| a | bb |\n|---|---|\n| 1 | ‸ |\n', -1, 'avant\n| a | bb |\n|---|---|\n| [1] |  |\n'],
    ['Maj+Tab : ligne précédente', 'avant\n| a | bb |\n|---|---|\n| ‸1 |  |\n', -1, 'avant\n| a | [bb] |\n|---|---|\n| 1 |  |\n'],
    ['Maj+Tab : reste dans la première cellule', 'avant\n| ‸a | bb |\n|---|---|\n| 1 |  |\n', -1, 'avant\n| [a] | bb |\n|---|---|\n| 1 |  |\n'],
  ])('%s', (_n, entreeTexte, sens, attendu) => {
    const { texte, pos } = avecCurseur(entreeTexte)
    expect(texte).toBe(T)
    const r = tabulation(seul(texte), pos, sens as 1 | -1)
    expect(r.changes).toEqual([])
    expect(appliquer(texte, r).marque).toBe(attendu)
  })

  it('Tab dans la dernière cellule : nouvelle ligne vide, curseur dans sa première cellule', () => {
    const { texte, pos } = avecCurseur('| a | b |\n|---|---|\n| 1 | 2‸ |\n\napres')
    const t = seul(texte)
    const r = tabulation(t, pos, 1)
    horsTableauIntact(texte, t, r)
    expect(appliquer(texte, r).marque).toBe('| a | b |\n|---|---|\n| 1 | 2 |\n| ‸ |  |\n\napres')
  })

  it('Tab en fin de tableau en fin de document, en CRLF', () => {
    const { texte, pos } = avecCurseur('| a |\r\n|---|\r\n| 1‸ |')
    const r = tabulation(seul(texte), pos, 1)
    expect(appliquer(texte, r).marque).toBe('| a |\r\n|---|\r\n| 1 |\r\n| ‸ |')
  })

  it('tableau sans bords : la ligne ajoutée a des bords (cellules vides non ambiguës)', () => {
    const { texte, pos } = avecCurseur('a | b\n--|--\n1 | 2‸')
    const r = tabulation(seul(texte), pos, 1)
    const { apres, marque } = appliquer(texte, r)
    expect(marque).toBe('a | b\n--|--\n1 | 2\n| ‸ |  |')
    expect(seul(apres).lignes).toHaveLength(4)
  })
})

describe('Entrée', () => {
  it('en fin de ligne : nouvelle ligne avec le bon nombre de cellules', () => {
    const { texte, pos } = avecCurseur('x\n| a | b | c |\n|---|---|---|\n| 1 | 2 | 3 |‸\n| 4 | 5 | 6 |\ny')
    const t = seul(texte)
    const r = entree(t, pos)!
    horsTableauIntact(texte, t, r)
    expect(appliquer(texte, r).marque).toBe('x\n| a | b | c |\n|---|---|---|\n| 1 | 2 | 3 |\n| ‸ |  |  |\n| 4 | 5 | 6 |\ny')
  })

  it('espaces finaux tolérés ; au milieu de la ligne : non traité', () => {
    const texte = '| a |\n|---|\n| 1 |  '
    const t = seul(texte)
    expect(entree(t, texte.length)).not.toBeNull()
    expect(entree(t, texte.length - 2)).not.toBeNull()
    expect(entree(t, texte.length - 3)).toBeNull()
    expect(entree(t, texte.indexOf('1'))).toBeNull()
  })

  it('sur l’en-tête : la ligne est ajoutée sous la séparation', () => {
    const { texte, pos } = avecCurseur('| a |‸\n|---|\n| 1 |')
    expect(appliquer(texte, entree(seul(texte), pos)).marque).toBe('| a |\n|---|\n| ‸ |\n| 1 |')
  })

  it('sur une dernière ligne vide : sortie du tableau (ligne vidée)', () => {
    const { texte, pos } = avecCurseur('| a | b |\n|---|---|\n| 1 | 2 |\n|  |  |‸\n\nsuite')
    const t = seul(texte)
    const r = entree(t, pos)!
    horsTableauIntact(texte, t, r)
    const { apres, marque } = appliquer(texte, r)
    expect(marque).toBe('| a | b |\n|---|---|\n| 1 | 2 |\n‸\n\nsuite')
    expect(seul(apres).lignes).toHaveLength(3)
  })

  it('ligne vide au milieu : nouvelle ligne (le tableau n’est pas coupé)', () => {
    const { texte, pos } = avecCurseur('| a |\n|---|\n|  |‸\n| 2 |')
    expect(appliquer(texte, entree(seul(texte), pos)).marque).toBe('| a |\n|---|\n|  |\n| ‸ |\n| 2 |')
  })
})

describe('menu du tableau', () => {
  const base = 'avant\r\n| a | b |\r\n|:--|--:|\r\n| 1 | 2‸ |\r\n| 3 | 4 |\r\n\r\naprès'

  function faire(f: (t: Tableau, pos: number) => ResultatOuErreur, source = base) {
    const { texte, pos } = avecCurseur(source)
    const t = seul(texte)
    const r = f(t, pos)
    if ('erreur' in r) throw new Error(r.erreur)
    horsTableauIntact(texte, t, r)
    // Les fins de ligne restent celles du document.
    const { apres, marque } = appliquer(texte, r)
    if (texte.includes('\r\n')) expect(apres.replace(/\r\n/g, '')).not.toContain('\n')
    return marque
  }

  it('ajouter une ligne au-dessus / en dessous', () => {
    expect(faire((t, p) => ajouterLigne(t, p, 'dessus'))).toBe(
      'avant\r\n| a | b |\r\n|:--|--:|\r\n|  | ‸ |\r\n| 1 | 2 |\r\n| 3 | 4 |\r\n\r\naprès',
    )
    expect(faire((t, p) => ajouterLigne(t, p, 'dessous'))).toBe(
      'avant\r\n| a | b |\r\n|:--|--:|\r\n| 1 | 2 |\r\n|  | ‸ |\r\n| 3 | 4 |\r\n\r\naprès',
    )
    expect(faire((t, p) => ajouterLigne(t, p, 'dessous'), '| a‸ |\n|---|\n| 1 |')).toBe('| a |\n|---|\n| ‸ |\n| 1 |')
    const { texte, pos } = avecCurseur('| a‸ |\n|---|')
    expect(ajouterLigne(seul(texte), pos, 'dessus')).toHaveProperty('erreur')
  })

  it('supprimer la ligne', () => {
    expect(faire(supprimerLigne)).toBe('avant\r\n| a | b |\r\n|:--|--:|\r\n| 3 | [4] |\r\n\r\naprès')
    // Dernière ligne : le saut de ligne précédent part avec elle.
    expect(faire(supprimerLigne, '| a |\n|---|\n| 1 |\n| 2‸ |\n\nfin')).toBe('| a |\n|---|\n| [1] |\n\nfin')
    expect(faire(supprimerLigne, '| a |\n|---|\n| 1‸ |')).toBe('| [a] |\n|---|')
    const { texte, pos } = avecCurseur('| a‸ |\n|---|\n| 1 |')
    expect(supprimerLigne(seul(texte), pos)).toHaveProperty('erreur')
  })

  it('ajouter une colonne à gauche / à droite', () => {
    expect(faire((t, p) => ajouterColonne(t, p, 'gauche'))).toBe(
      'avant\r\n| a |  | b |\r\n|:--| --- |--:|\r\n| 1 | ‸ | 2 |\r\n| 3 |  | 4 |\r\n\r\naprès',
    )
    expect(faire((t, p) => ajouterColonne(t, p, 'droite'))).toBe(
      'avant\r\n| a | b |  |\r\n|:--|--:| --- |\r\n| 1 | 2 | ‸ |\r\n| 3 | 4 |  |\r\n\r\naprès',
    )
    // Ligne courte complétée ; tableau sans bords : bord ajouté si la cellule de bord est vide.
    expect(faire((t, p) => ajouterColonne(t, p, 'droite'), 'a | b\n--|--\n1‸\n')).toBe('a |  | b\n--| --- |--\n1| ‸ |\n')
    expect(faire((t, p) => ajouterColonne(t, p, 'droite'), 'a | b‸\n--|--\n1\n')).toBe('a | b| ‸ |\n--|--| --- \n1|  |  |\n')
    expect(faire((t, p) => ajouterColonne(t, p, 'gauche'), 'a‸ | b\n--|--\n')).toBe('| ‸ |a | b\n| --- |--|--\n')
  })

  it('supprimer la colonne', () => {
    expect(faire(supprimerColonne)).toBe('avant\r\n| a |\r\n|:--|\r\n| [1] |\r\n| 3 |\r\n\r\naprès')
    // Une seule colonne restante sans bords : bords ajoutés (sinon plus de tableau).
    const r = faire(supprimerColonne, 'a | b‸\n--|--\n1 | 2\n3\n')
    expect(r).toBe('|[a] |\n|--|\n|1 |\n3\n')
    expect(analyser(r.replace(/[[\]]/g, ''))).toHaveLength(1)
    const { texte, pos } = avecCurseur('| a‸ |\n|---|')
    expect(supprimerColonne(seul(texte), pos)).toHaveProperty('erreur')
  })

  it('aligner la colonne', () => {
    expect(faire((t, p) => alignerColonne(t, p, 'centre'))).toBe(
      'avant\r\n| a | b |\r\n|:--|:-:|\r\n| 1 | [2] |\r\n| 3 | 4 |\r\n\r\naprès',
    )
    expect(faire((t, p) => alignerColonne(t, p, 'gauche'), '| a‸ |\n| ----- |')).toBe('| [a] |\n| :---- |')
    expect(faire((t, p) => alignerColonne(t, p, 'droite'), '| a‸ |\n|-|')).toBe('| [a] |\n|-:|')
    const { texte, pos } = avecCurseur('| a‸ |\n|:-:|\n')
    const t = seul(texte)
    const r = alignerColonne(t, pos, 'centre') as Resultat
    expect(r.changes).toEqual([])
  })

  it('aligner les colonnes : largeurs égales, accents et caractères larges, CRLF conservé', () => {
    const source = 'avant\r\n|Nom|Âge|Ville\r\n|:-|-:|:-:\r\n| Zoé | 7 | 東京‸\r\n| é |\r\n| a | b | c | extra\r\n\r\naprès'
    const marque = faire(alignerColonnes, source)
    expect(marque).toBe(
      'avant\r\n' +
        '| Nom | Âge | Ville |\r\n' +
        '| :-- | --: | :---: |\r\n' +
        '| Zoé |   7 |  [東京]   |\r\n' +
        '| é  |     |       |\r\n' +
        '| a   |   b |   c   | extra |\r\n' +
        '\r\naprès',
    )
    // Deuxième passage : rien à changer.
    const texte = marque.replace(/[[\]]/g, '')
    const t = seul(texte)
    expect(alignerColonnes(t, t.from).changes).toEqual([])
  })

  it('aligner les colonnes : contenu des cellules (barres échappées, code) inchangé', () => {
    const { texte, pos } = avecCurseur('a|`x\\|y`\n-|-\n‸1|2')
    const t = seul(texte)
    const { apres } = appliquer(texte, alignerColonnes(t, pos))
    expect(apres).toBe('| a   | `x\\|y` |\n| --- | ------ |\n| 1   | 2      |')
    const t2 = seul(apres)
    expect(t2.lignes.map((l) => l.cellules.map((c) => c.texte))).toEqual([
      ['a', '`x\\|y`'],
      ['---', '------'],
      ['1', '2'],
    ])
  })

  it('les lignes autour du tableau ne sont jamais touchées', () => {
    const source = 'para | avec barre\n\n| a | b |\n|---|---|\n| 1‸ | 2 |\nsuite | x\n\n> c | d'
    const { texte, pos } = avecCurseur(source)
    const t = analyser(texte).find((x) => x.from <= pos && pos <= x.to)!
    const ops: ((t: Tableau, p: number) => ResultatOuErreur)[] = [
      (a, p) => ajouterLigne(a, p, 'dessus'),
      (a, p) => ajouterLigne(a, p, 'dessous'),
      (a, p) => ajouterColonne(a, p, 'gauche'),
      (a, p) => ajouterColonne(a, p, 'droite'),
      supprimerLigne,
      supprimerColonne,
      (a, p) => alignerColonne(a, p, 'droite'),
      alignerColonnes,
      (a, p) => tabulation(a, p, 1),
      (a, p) => tabulation(a, p, -1),
    ]
    for (const op of ops) {
      const r = op(t, pos)
      if ('erreur' in r) throw new Error(r.erreur)
      horsTableauIntact(texte, t, r)
    }
  })
})
