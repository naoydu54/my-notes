import { CompletionContext } from '@codemirror/autocomplete'
import { EditorSelection, EditorState } from '@codemirror/state'
import { describe, expect, it } from 'vitest'
import { appliquerCommande, classerCommandes, COMMANDES, commandesVisibles, insererLangage, sourceCommandes, sourceLangages, sourceLiens, type IdCommande } from './commandes'
import { fixerLangueCourante, LANGUES } from '../i18n'

/** Applique la commande en supposant que l'utilisateur a tapé « /xx » juste avant `|`. */
function apres(texteAvecCurseur: string, id: IdCommande): { doc: string; curseur: number } | null {
  const pos = texteAvecCurseur.indexOf('|')
  const doc = texteAvecCurseur.replace('|', '')
  const s = EditorState.create({ doc, selection: EditorSelection.cursor(pos) })
  const ligne = s.doc.lineAt(pos)
  const slash = ligne.from + ligne.text.slice(0, pos - ligne.from).lastIndexOf('/')
  const spec = appliquerCommande(s, id, slash, pos)
  if (!spec) return null
  const t = s.update(spec)
  return { doc: t.state.doc.toString(), curseur: t.state.selection.main.head }
}

const avecCurseur = (r: { doc: string; curseur: number } | null) =>
  r ? r.doc.slice(0, r.curseur) + '|' + r.doc.slice(r.curseur) : null

describe('menu « / » : insertion de chaque entrée', () => {
  it.each([
    ['titre1', '/ti|', '# |'],
    ['titre2', '/ti|', '## |'],
    ['titre3', '/|', '### |'],
    ['titre1', 'Mon texte /t|', '# Mon texte |'],
    ['titre2', '# Déjà titre /|', '## Déjà titre |'],
    ['puce', '/li|', '- |'],
    ['numero', '/|', '1. |'],
    ['case', '/ca|', '- [ ] |'],
    ['case', '- élément /|', '- [ ] élément |'],
    ['citation', '/|', '> |'],
    ['puce', '    /|', '    - |'],
    ['code', '/|', '```|\n\n```'],
    ['code', 'avant /|', 'avant \n```|\n\n```'],
    ['tableau', '/tab|', '| Colonne 1 | Colonne 2 |\n| --------- | --------- |\n| | |  |\n'],
    ['separateur', '/|', '---\n|'],
    ['lien', 'voir /|', 'voir [[|]]'],
  ] as [IdCommande, string, string][])('%s : %j → %j', (id, avant, attendu) => {
    expect(avecCurseur(apres(avant, id))).toBe(attendu)
  })

  it('le reste de la ligne et les autres lignes sont intacts', () => {
    expect(apres('a\nb /t| c\nd', 'titre1')?.doc).toBe('a\n# b  c\nd')
  })

  it('dessin, image et draw.io passent par une action (pas d’insertion directe)', () => {
    for (const id of ['dessin', 'image', 'photo', 'drawio'] as const) expect(apres('/|', id)).toBeNull()
  })

  it('contient toutes les entrées prévues, toutes disponibles', () => {
    expect(COMMANDES.map((c) => c.id)).toEqual([
      'titre1', 'titre2', 'titre3', 'puce', 'numero', 'case', 'citation', 'code', 'tableau', 'separateur', 'lien',
      'dessin', 'image', 'photo', 'drawio', 'texteRiche',
    ])
    expect(COMMANDES.find((c) => c.id === 'drawio')?.bientot).toBeFalsy()
    expect(COMMANDES.filter((c) => c.bientot)).toHaveLength(0)
  })
})

const contexte = (doc: string, explicite = false) => {
  const pos = doc.indexOf('|')
  const s = EditorState.create({ doc: doc.replace('|', '') })
  return new CompletionContext(s, pos, explicite)
}

describe('déclenchement du menu « / »', () => {
  const source = sourceCommandes(() => ({
    nouveauDessin: async () => null,
    nouveauDiagramme: async () => null,
    choisirImages: async () => [],
    prendrePhoto: async () => [],
    avis: () => {},
  }))
  it('en début de ligne ou après un espace', () => {
    expect(source(contexte('/|'))?.options).toHaveLength(COMMANDES.length - 1)
    expect(source(contexte('texte /ti|'))?.from).toBe(7)
  })
  it('pas au milieu d’un mot ni d’une adresse', () => {
    expect(source(contexte('https://exemple.fr/|'))).toBeNull()
    expect(source(contexte('a/b|'))).toBeNull()
  })
})

describe('« Prendre une photo » : appareils tactiles seulement', () => {
  const actions = () => ({
    nouveauDessin: async () => null,
    nouveauDiagramme: async () => null,
    choisirImages: async () => [],
    prendrePhoto: async () => [],
    avis: () => {},
  })
  const libelles = (tactile: boolean) =>
    sourceCommandes(actions, () => tactile)(contexte('/|'))?.options.map((o) => o.label) ?? []
  it('ordinateur : pas d’entrée Photo, l’entrée Image reste', () => {
    expect(commandesVisibles(false).map((c) => c.id)).not.toContain('photo')
    expect(libelles(false)).toContain('Insérer une image')
    expect(libelles(false)).not.toContain('Prendre une photo')
  })
  it('téléphone ou tablette : Photo juste après Image', () => {
    const ids = commandesVisibles(true).map((c) => c.id)
    expect(ids.indexOf('photo')).toBe(ids.indexOf('image') + 1)
    expect(libelles(true)).toEqual(expect.arrayContaining(['Insérer une image', 'Prendre une photo']))
  })
})

describe('complétion des liens [[', () => {
  const fichiers = ['Accueil.md', 'Dossier/Note.md', 'Autre/Note.md', 'images/photo.png']
  const source = sourceLiens(() => fichiers)
  it('propose notes et fichiers après [[', () => {
    const r = source(contexte('voir [[No|'))
    expect(r?.from).toBe(7)
    expect(r?.options.map((o) => `${o.label} (${o.detail})`)).toEqual([
      'Accueil (racine)',
      'Note (Dossier)',
      'Note (Autre)',
      'photo.png (images)',
    ])
  })
  it('rien hors d’un lien', () => {
    expect(source(contexte('voir [No|'))).toBeNull()
    expect(source(contexte('[[a]] b|'))).toBeNull()
  })
})

describe('complétion des langages après ```', () => {
  const source = sourceLangages(() => ['javascript', 'python'])
  it('propose les langages', () => {
    expect(source(contexte('```|'))?.options).toHaveLength(2)
    expect(source(contexte('```py|'))?.from).toBe(3)
    expect(source(contexte('texte ```|'))).toBeNull()
  })
})

describe('menu « / » : classement des commandes', () => {
  const ids = (q: string) => classerCommandes(COMMANDES, q).map((c) => c.id)
  it.each(LANGUES)('« draw » propose draw.io en premier (%s), Excalidraw reste trouvable', (langue) => {
    fixerLangueCourante(langue)
    try {
      expect(ids('draw')[0]).toBe('drawio')
      expect(ids('draw')).toContain('dessin')
      expect(ids('excalidraw')[0]).toBe('dessin')
      expect(ids('drawing')[0]).toBe('dessin')
    } finally {
      fixerLangueCourante('fr')
    }
  })
  it('mots du libellé, sans accents ni casse', () => {
    expect(ids('dessin')[0]).toBe('dessin')
    expect(ids('diagramme')[0]).toBe('drawio')
    expect(ids('TITRE').slice(0, 3)).toEqual(['titre1', 'titre2', 'titre3'])
    expect(ids('separ')[0]).toBe('separateur')
    expect(ids('inserer')[0]).toBe('image')
    expect(ids('zzzz')).toEqual([])
  })
  it('rien de tapé : ordre du menu', () => {
    expect(ids('')).toEqual(COMMANDES.map((c) => c.id))
  })
})

describe('choix du langage d’un bloc de code', () => {
  const appliquer = (doc: string, langage: string) => {
    const s = EditorState.create({ doc })
    const debut = doc.indexOf('```') + 3
    const fin = doc.indexOf('\n', debut) < 0 ? doc.length : doc.indexOf('\n', debut)
    const tr = s.update(insererLangage(s, langage, debut, fin))
    const t = tr.state.doc.toString()
    const p = tr.state.selection.main.head
    return t.slice(0, p) + '|' + t.slice(p)
  }
  it('bloc créé par le menu : le curseur passe sur la ligne vide intérieure', () => {
    expect(appliquer('```\n\n```', 'javascript')).toBe('```javascript\n|\n```')
    expect(appliquer('a\n```py\n\n```\nb', 'python')).toBe('a\n```python\n|\n```\nb')
  })
  it('ligne suivante non vide : le curseur reste après le langage', () => {
    expect(appliquer('```\ncode\n```', 'js')).toBe('```js|\ncode\n```')
    expect(appliquer('```', 'js')).toBe('```js|')
  })
})
