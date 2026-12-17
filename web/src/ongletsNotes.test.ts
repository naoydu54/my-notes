import { describe, expect, it } from 'vitest'
import {
  activer,
  cheminActif,
  cheminsAffiches,
  deplacer,
  deserialiser,
  etatInitial,
  fermer,
  fermerSi,
  fusionner,
  ongletActifDe,
  ouvrir,
  panneauActif,
  renommer,
  revenir,
  scinder,
  serialiser,
  unSeulOnglet,
  type EtatOnglets,
} from './ongletsNotes'

const chemins = (e: EtatOnglets) => e.panneaux.map((p) => p.onglets.map((o) => o.chemin))

describe('onglets de notes', () => {
  it('un clic remplace l’onglet actif ; « nouvel » ajoute un onglet après lui', () => {
    let e = etatInitial('A.md')
    e = ouvrir(e, 'B.md')
    expect(chemins(e)).toEqual([['B.md']])
    expect(ongletActifDe(panneauActif(e))?.precedent).toBe('A.md')
    e = ouvrir(e, 'C.md', { nouvel: true })
    e = activer(e, e.actif, e.panneaux[0]!.onglets[0]!.id)
    e = ouvrir(e, 'D.md', { nouvel: true })
    expect(chemins(e)).toEqual([['B.md', 'D.md', 'C.md']])
    expect(cheminActif(e)).toBe('D.md')
  })

  it('un fichier déjà ouvert dans le panneau est réactivé, pas dupliqué', () => {
    let e = ouvrir(etatInitial('A.md'), 'B.md', { nouvel: true })
    e = ouvrir(e, 'A.md', { nouvel: true })
    expect(chemins(e)).toEqual([['A.md', 'B.md']])
    expect(cheminActif(e)).toBe('A.md')
  })

  it('fermer active le voisin ; le dernier onglet d’un panneau supprime le panneau', () => {
    let e = ouvrir(ouvrir(etatInitial('A.md'), 'B.md', { nouvel: true }), 'C.md', { nouvel: true })
    const p = e.panneaux[0]!
    e = activer(e, p.id, p.onglets[1]!.id)
    e = fermer(e, p.id, p.onglets[1]!.id)
    expect(cheminActif(e)).toBe('C.md')
    e = scinder(e, e.panneaux[0]!.onglets[1]!.id, 'cote')
    expect(chemins(e)).toEqual([['A.md'], ['C.md']])
    expect(cheminsAffiches(e)).toEqual(['A.md', 'C.md'])
    const second = e.panneaux[1]!
    e = fermer(e, second.id, second.onglets[0]!.id)
    expect(chemins(e)).toEqual([['A.md']])
    expect(e.actif).toBe(e.panneaux[0]!.id)
  })

  it('scinder le seul onglet du seul panneau ouvre la même note à côté', () => {
    const e = scinder(etatInitial('A.md'), etatInitial('A.md').panneaux[0]!.onglets[0]!.id, 'cote')
    expect(e.panneaux).toHaveLength(1) // identifiant d'un autre état : sans effet
    const i = etatInitial('A.md')
    const s = scinder(i, i.panneaux[0]!.onglets[0]!.id, 'cote')
    expect(chemins(s)).toEqual([['A.md'], ['A.md']])
    expect(s.actif).toBe(s.panneaux[1]!.id)
  })

  it('réordonne dans un panneau et déplace vers l’autre', () => {
    let e = ouvrir(ouvrir(etatInitial('A.md'), 'B.md', { nouvel: true }), 'C.md', { nouvel: true })
    const [a, , c] = e.panneaux[0]!.onglets
    e = deplacer(e, c!.id, e.panneaux[0]!.id, 0)
    expect(chemins(e)).toEqual([['C.md', 'A.md', 'B.md']])
    e = deplacer(e, a!.id, e.panneaux[0]!.id, 3)
    expect(chemins(e)).toEqual([['C.md', 'B.md', 'A.md']])
    e = scinder(e, a!.id, 'dessous')
    expect(e.disposition).toBe('dessous')
    e = deplacer(e, c!.id, e.panneaux[1]!.id, 0)
    expect(chemins(e)).toEqual([['B.md'], ['C.md', 'A.md']])
  })

  it('renommage, corbeille, retour d’un diagramme', () => {
    let e = ouvrir(etatInitial('Dossier/A.md'), 'Autre.md', { nouvel: true })
    e = renommer(e, 'Dossier', 'Classeur')
    expect(chemins(e)).toEqual([['Classeur/A.md', 'Autre.md']])
    e = fermerSi(e, (c) => c.startsWith('Classeur/'))
    expect(chemins(e)).toEqual([['Autre.md']])
    e = ouvrir(e, 'schema.drawio.svg')
    const p = e.panneaux[0]!
    e = revenir(e, p.id, p.actif!)
    expect(cheminActif(e)).toBe('Autre.md')
    e = revenir(e, p.id, e.panneaux[0]!.actif!)
    expect(cheminActif(e)).toBeNull()
  })

  it('fusion (téléphone) et onglet unique (réglage désactivé)', () => {
    let e = ouvrir(ouvrir(etatInitial('A.md'), 'B.md', { nouvel: true }), 'C.md', { nouvel: true })
    e = scinder(e, e.panneaux[0]!.onglets[2]!.id, 'cote')
    const f = fusionner(e)
    expect(chemins(f)).toEqual([['A.md', 'B.md', 'C.md']])
    expect(cheminActif(f)).toBe('C.md')
    expect(chemins(unSeulOnglet(f))).toEqual([['C.md']])
  })

  it('mémorisation : aller-retour et données invalides', () => {
    let e = ouvrir(ouvrir(etatInitial('A.md'), 'B.md', { nouvel: true }), 'C.md', { nouvel: true })
    e = scinder(e, e.panneaux[0]!.onglets[1]!.id, 'dessous')
    const r = deserialiser(serialiser({ ...e, ratio: 0.3 }))!
    expect(chemins(r)).toEqual(chemins(e))
    expect(cheminActif(r)).toBe(cheminActif(e))
    expect(r.disposition).toBe('dessous')
    expect(r.ratio).toBe(0.3)
    expect(deserialiser(null)).toBeNull()
    expect(deserialiser('{')).toBeNull()
    expect(deserialiser('{"panneaux":[{"onglets":[{"chemin":3}]}]}')).toBeNull()
    expect(deserialiser('{"panneaux":[{"onglets":[{"chemin":"x.md"}],"actif":9}],"ratio":5}')!.ratio).toBe(0.8)
  })
})
