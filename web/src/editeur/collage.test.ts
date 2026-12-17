// @vitest-environment jsdom
import { EditorState } from '@codemirror/state'
import { EditorView } from '@codemirror/view'
import { describe, expect, it } from 'vitest'
import {
  collerCommeFichiers,
  genreFichierColle,
  marquesEnvoi,
  nomCapture,
  nomFichierColle,
  reserverPosition,
  trierFichiersColles,
} from './collage'

const date = new Date(2026, 11, 15, 9, 5, 7)

describe('nomFichierColle', () => {
  it.each([
    [{ name: 'image.png', type: 'image/png' }, 'Capture 2026-12-15 à 09.05.07.png'],
    [{ name: '', type: 'image/png' }, 'Capture 2026-12-15 à 09.05.07.png'],
    [{ name: '', type: 'image/jpeg' }, 'Capture 2026-12-15 à 09.05.07.jpg'],
    [{ name: 'image.jpg', type: 'image/jpeg' }, 'Capture 2026-12-15 à 09.05.07.jpg'],
    [{ name: '', type: 'image/gif' }, 'Capture 2026-12-15 à 09.05.07.gif'],
    [{ name: '', type: 'image/webp' }, 'Capture 2026-12-15 à 09.05.07.webp'],
    [{ name: 'Image.PNG', type: '' }, 'Capture 2026-12-15 à 09.05.07.png'],
    [{ name: 'Plan du jardin.jpg', type: 'image/jpeg' }, 'Plan du jardin.jpg'],
    [{ name: 'Facture (mars).pdf', type: 'application/pdf' }, 'Facture (mars).pdf'],
    [{ name: 'Réunion #3 [v2].png', type: 'image/png' }, 'Réunion -3 -v2-.png'],
    [{ name: 'photo', type: 'image/webp' }, 'photo.webp'],
    [{ name: '.cache.png', type: 'image/png' }, '-cache.png'],
  ])('%o → %s', (f, attendu) => {
    expect(nomFichierColle(f, date)).toBe(attendu)
  })
  it('nomCapture', () => {
    expect(nomCapture(new Date(2027, 0, 2, 23, 59, 0))).toBe('Capture 2027-01-02 à 23.59.00')
  })
})

describe('genreFichierColle et tri', () => {
  it.each([
    [{ name: 'a.PNG', type: '' }, 'image'],
    [{ name: 'a.svg', type: 'image/svg+xml' }, 'image'],
    [{ name: '', type: 'image/jpeg' }, 'image'],
    [{ name: 'doc.pdf', type: 'application/pdf' }, 'pdf'],
    [{ name: 'doc', type: 'application/pdf' }, 'pdf'],
    [{ name: 'tableau.xlsx', type: 'application/vnd.ms-excel' }, null],
    [{ name: 'photo.heic', type: 'image/heic' }, null],
    [{ name: 'texte.txt', type: 'text/plain' }, null],
  ])('%o → %s', (f, attendu) => {
    expect(genreFichierColle(f)).toBe(attendu)
  })
  it('sépare acceptés et ignorés', () => {
    const r = trierFichiersColles([
      { name: 'a.png', type: 'image/png' },
      { name: 'b.zip', type: 'application/zip' },
      { name: 'c.pdf', type: 'application/pdf' },
    ])
    expect(r.acceptes.map((f) => f.name)).toEqual(['a.png', 'c.pdf'])
    expect(r.ignores.map((f) => f.name)).toEqual(['b.zip'])
  })
})

describe('collerCommeFichiers', () => {
  const img = [{ name: 'image.png', type: 'image/png' }]
  it('capture d’écran seule : envoyée', () => expect(collerCommeFichiers('', img)).toBe(true))
  it('texte (avec image jointe par un traitement de texte) : collage normal', () =>
    expect(collerCommeFichiers('Bonjour', img)).toBe(false))
  it('texte seul : collage normal', () => expect(collerCommeFichiers('Bonjour', [])).toBe(false))
  it('rien : collage normal', () => expect(collerCommeFichiers('', [])).toBe(false))
})

describe('reserverPosition', () => {
  const vue = () => new EditorView({ state: EditorState.create({ doc: 'abc def', extensions: [marquesEnvoi] }) })

  it('suit les modifications faites pendant l’envoi, sans changer le texte', () => {
    const v = vue()
    const r = reserverPosition(v, 4) // avant « def »
    expect(v.state.doc.toString()).toBe('abc def')
    v.dispatch({ changes: { from: 0, insert: 'XY ' } })
    expect(r.position()).toBe(7)
    v.dispatch({ changes: { from: 7, insert: 'zz' } }) // saisie à la position réservée
    expect(r.position()).toBe(9)
    v.dispatch({ changes: { from: 0, to: 3 } })
    expect(r.position()).toBe(6)
    r.liberer()
    expect(v.state.field(marquesEnvoi).size).toBe(0)
    v.destroy()
  })

  it('reste dans le document s’il est raccourci', () => {
    const v = vue()
    const r = reserverPosition(v, 7)
    v.dispatch({ changes: { from: 0, to: 7 } })
    expect(r.position()).toBe(0)
    v.destroy()
  })
})
