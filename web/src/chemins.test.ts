import { describe, expect, it } from 'vitest'
import { fixerLangueCourante } from './i18n'
import {
  ancetres,
  existeSousAutreForme,
  messageDejaExistant,
  cheminCopieConflit,
  depuisAncre,
  estDans,
  estImage,
  estMarkdown,
  extensionDe,
  joindre,
  nomDe,
  parentDe,
  remplacerPrefixe,
  sansExtensionMd,
  verifierNom,
  versAncre,
} from './chemins'

describe('chemins', () => {
  it('nom, parent, joindre', () => {
    expect(nomDe('a/b/Note (1).md')).toBe('Note (1).md')
    expect(nomDe('Note.md')).toBe('Note.md')
    expect(parentDe('a/b/c.md')).toBe('a/b')
    expect(parentDe('c.md')).toBe('')
    expect(joindre('', 'x.md')).toBe('x.md')
    expect(joindre('Été 2026', 'x.md')).toBe('Été 2026/x.md')
  })

  it('extensions', () => {
    expect(extensionDe('a/Photo.JPG')).toBe('jpg')
    expect(extensionDe('a/.cache')).toBe('')
    expect(extensionDe('sans')).toBe('')
    expect(estMarkdown('x/Note.MD')).toBe(true)
    expect(estMarkdown('x/dessin.excalidraw')).toBe(false)
    expect(estImage('schéma.svg')).toBe(true)
    expect(estImage('doc.pdf')).toBe(false)
    expect(sansExtensionMd('Ma note.md')).toBe('Ma note')
    expect(sansExtensionMd('image.png')).toBe('image.png')
  })

  it('inclusion et préfixes', () => {
    expect(estDans('a/b.md', 'a')).toBe(true)
    expect(estDans('ab/c.md', 'a')).toBe(false)
    expect(estDans('a', 'a')).toBe(true)
    expect(estDans('x', '')).toBe(true)
    expect(remplacerPrefixe('a/b/c.md', 'a/b', 'z')).toBe('z/c.md')
    expect(remplacerPrefixe('a/b', 'a/b', 'z')).toBe('z')
    expect(remplacerPrefixe('a/bc', 'a/b', 'z')).toBeNull()
    expect(ancetres('a/b/c.md')).toEqual(['a', 'a/b'])
    expect(ancetres('c.md')).toEqual([])
  })

  it('vérification des noms', () => {
    expect(verifierNom('Réunion (lundi)')).toBe('')
    expect(verifierNom('')).not.toBe('')
    for (const interdit of ['a#b', 'c|d', 'x]]y', '[x]', 'e^f', 'g`h', 'p<q', 'p>q', 'bidi\u202e', 'zero\u200b', 'c1\u0085'])
      expect(verifierNom(interdit)).not.toBe('')
    expect(verifierNom('Été (2) – réunion d’équipe')).toBe('')
    expect(verifierNom('   ')).not.toBe('')
    expect(verifierNom('a/b')).not.toBe('')
    expect(verifierNom('a\\b')).not.toBe('')
    expect(verifierNom('.cache')).not.toBe('')
    expect(verifierNom('..')).not.toBe('')
    expect(verifierNom('a\u0000b')).not.toBe('')
    expect(verifierNom(' a')).not.toBe('')
  })

  it('nom de la copie de conflit', () => {
    const d = new Date(2026, 11, 4, 9, 5)
    expect(cheminCopieConflit('Projets/Ma note.md', d)).toBe('Projets/Ma note (conflit 2026-12-04 09h05).md')
    expect(cheminCopieConflit('Ma note.md', d, 2)).toBe('Ma note (conflit 2026-12-04 09h05) (2).md')
  })

  it('nom de la copie de conflit dans la langue choisie', () => {
    const d = new Date(2026, 11, 4, 9, 5)
    try {
      fixerLangueCourante('en')
      expect(cheminCopieConflit('Projets/My note.md', d)).toBe('Projets/My note (conflict 2026-12-04 09.05).md')
      fixerLangueCourante('es')
      expect(cheminCopieConflit('Mi nota.md', d, 2)).toBe('Mi nota (conflicto 2026-12-04 09.05) (2).md')
      fixerLangueCourante('de')
      expect(cheminCopieConflit('Notiz.md', d)).toBe('Notiz (Konflikt 2026-12-04 09.05).md')
      // Les caractères du nom ne sont pas interprétés comme des variables.
      expect(cheminCopieConflit('{date} $&.md', d)).toBe('{date} $& (Konflikt 2026-12-04 09.05).md')
    } finally {
      fixerLangueCourante('fr')
    }
  })

  it('ancre d’URL aller-retour', () => {
    for (const c of ['a.md', 'Été 2026/Réunion #3 (bis) 100%.md', 'x/y?z&w.md', 'a+b.md']) {
      const ancre = versAncre(c)
      expect(ancre.startsWith('#/')).toBe(true)
      expect(depuisAncre(ancre)).toBe(c)
    }
    expect(versAncre('Été/a b.md')).toBe('#/%C3%89t%C3%A9/a%20b.md')
  })

  it('ancre invalide', () => {
    expect(depuisAncre('')).toBeNull()
    expect(depuisAncre('#/')).toBeNull()
    expect(depuisAncre('#autre')).toBeNull()
    expect(depuisAncre('#/%E0%A4%A')).toBeNull()
    expect(depuisAncre('#/a/../b.md')).toBeNull()
    expect(depuisAncre('#/a//b.md')).toBeNull()
  })
})

describe('nom déjà pris sous une autre forme Unicode', () => {
  const nfc = 'Dossier/Café.md'
  const nfd = 'Dossier/Café.md'
  it('repère l’accent composé ou décomposé', () => {
    expect(existeSousAutreForme(nfd, [nfc, 'Autre.md'])).toBe(true)
    expect(existeSousAutreForme(nfc, [nfd])).toBe(true)
  })
  it('ignore le même chemin et les noms différents', () => {
    expect(existeSousAutreForme(nfc, [nfc])).toBe(false)
    expect(existeSousAutreForme('Dossier/Cafe.md', [nfc])).toBe(false)
  })
  it('garde la précision du serveur, sinon le message de l’interface', () => {
    expect(messageDejaExistant('Existe déjà. (accents codés autrement)', 'défaut')).toBe('Existe déjà. (accents codés autrement)')
    expect(messageDejaExistant('Existe déjà.', 'défaut')).toBe('défaut')
  })
})
