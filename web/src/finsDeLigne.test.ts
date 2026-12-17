import { describe, expect, it } from 'vitest'
import { detecterFormat, estEditable, versAffichage, versAffichageLectureSeule, versDisque } from './finsDeLigne'

/** Simule la normalisation faite par une zone de texte HTML (CRLF et CR → LF). */
const commeZoneDeTexte = (s: string) => s.replace(/\r\n?/g, '\n')

const octets = (s: string) => Array.from(new TextEncoder().encode(s))

describe('detecterFormat', () => {
  it.each([
    ['', 'lf', false],
    ['une seule ligne', 'lf', false],
    ['a\nb\n', 'lf', false],
    ['a\r\nb\r\n', 'crlf', false],
    ['a\r\nb', 'crlf', false],
    ['a\r\nb\nc', 'melange', false],
    ['a\rb', 'melange', false],
    ['a\r', 'melange', false],
    ['﻿a\r\nb', 'crlf', true],
    ['﻿', 'lf', true],
  ] as const)('%j → %s (BOM %s)', (contenu, fin, bom) => {
    expect(detecterFormat(contenu)).toEqual({ fin, bom })
  })

  it('le mélange est en lecture seule', () => {
    expect(estEditable(detecterFormat('a\r\nb\n'))).toBe(false)
    expect(() => versAffichage('a\r\nb\n', detecterFormat('a\r\nb\n'))).toThrow()
    expect(() => versDisque('a', { fin: 'melange', bom: false })).toThrow()
  })
})

describe('aller-retour exact (à l’octet près)', () => {
  const cas = [
    '',
    'Bonjour',
    '# Titre\n\nTexte accentué : éàç — 😀\n',
    '# Titre\r\n\r\n- [ ] tâche\r\n',
    'sans fin de ligne finale\r\nfin',
    '﻿# Avec BOM\n',
    '﻿# Avec BOM et CRLF\r\nligne 2\r\n',
    '﻿',
    '\n\n\n',
    '\r\n\r\n',
    'tabulation\tet espaces  en fin   \n',
    '---\ntitre: "x"\n---\n\n```js\nconst a = 1\r\n```\n'.replaceAll('\r\n', '\n'),
  ]
  it.each(cas)('%j', (contenu) => {
    const f = detecterFormat(contenu)
    const affiche = versAffichage(contenu, f)
    expect(affiche).not.toContain('\r')
    expect(affiche.startsWith('﻿')).toBe(false)
    // Le texte repasse par la zone de texte sans être modifié par l'utilisateur.
    const retour = versDisque(commeZoneDeTexte(affiche), f)
    expect(octets(retour)).toEqual(octets(contenu))
  })
})

describe('modification', () => {
  it('une ligne ajoutée dans une note CRLF reste en CRLF', () => {
    const f = detecterFormat('a\r\nb\r\n')
    const texte = versAffichage('a\r\nb\r\n', f) + 'c\n'
    expect(versDisque(texte, f)).toBe('a\r\nb\r\nc\r\n')
  })

  it('le BOM est conservé même si le texte est entièrement remplacé', () => {
    const f = detecterFormat('﻿ancien')
    expect(versDisque('nouveau\n', f)).toBe('﻿nouveau\n')
  })

  it('un CR collé dans une note LF est converti en LF', () => {
    expect(versDisque('a\r\nb', { fin: 'lf', bom: false })).toBe('a\nb')
  })

  it('affichage en lecture seule d’un mélange', () => {
    expect(versAffichageLectureSeule('﻿a\r\nb\nc\rd')).toBe('a\nb\nc\nd')
  })
})
