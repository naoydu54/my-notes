import { describe, expect, it } from 'vitest'
import { estAdressePartage, jetonPartage } from './partagePublic'
import { resolutionsPubliques } from './PagePublique'

describe('adresse publique', () => {
  const j = 'AbCdEf0123456789_-AbCdEf0123456789_-abcdefg'
  it('reconnaît /partage/<jeton>', () => {
    expect(jetonPartage(`/partage/${j}`)).toBe(j)
    expect(jetonPartage(`/partage/${j}/`)).toBe(j)
  })
  it.each(['/', '/partage/', '/partage/court', `/partage/${j}/x`, `/api/partage/${j}`, `/partage/${j}%2F..`, `/partage/a.b.c.d.e.f.g.h.i.j`])(
    'refuse %s',
    (c) => {
      expect(jetonPartage(c)).toBeNull()
    },
  )
  it('toute adresse /partage/… reste une page publique (lien invalide si jeton mal formé)', () => {
    expect(estAdressePartage('/partage/court')).toBe(true)
    expect(estAdressePartage(`/partage/${j}/x`)).toBe(true)
    expect(estAdressePartage('/')).toBe(false)
    expect(estAdressePartage('/api/partage/x')).toBe(false)
    expect(estAdressePartage('/partagex')).toBe(false)
  })
  it('seules les images et PDF sont résolues', () => {
    const r = resolutionsPubliques(['photo.PNG', 'doc.pdf', 'schema.drawio.svg', 'Autre note', 'dessin.excalidraw', 'x.zip'])
    expect([...r.entries()]).toEqual([
      ['photo.PNG', 'photo.PNG'],
      ['doc.pdf', 'doc.pdf'],
      ['schema.drawio.svg', 'schema.drawio.svg'],
      ['Autre note', null],
      ['dessin.excalidraw', null],
      ['x.zip', null],
    ])
  })
})
