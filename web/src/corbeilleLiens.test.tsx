// @vitest-environment jsdom
import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { afterEach, describe, expect, it } from 'vitest'
import type { LienEntrant, Partage } from './api'
import { AvertissementLiensCasses, AvertissementPartages, partagesASuspendre, resumeLiensEntrants } from './dialogues'
import { fixerLangueCourante } from './i18n'

;(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true

describe('mise à la corbeille : liens cassés', () => {
  afterEach(() => {
    document.body.innerHTML = ''
    fixerLangueCourante('fr')
  })

  const afficher = async (lire: (c: string) => Promise<LienEntrant[]>) => {
    const conteneur = document.createElement('div')
    document.body.appendChild(conteneur)
    const racine = createRoot(conteneur)
    await act(async () => racine.render(<AvertissementLiensCasses chemin="Dossier" lire={lire} />))
    return conteneur
  }

  it('résumé : total des liens et nombre de notes', () => {
    expect(resumeLiensEntrants([])).toEqual({ liens: 0, notes: 0 })
    expect(resumeLiensEntrants([{ chemin: 'a.md', liens: 2 }, { chemin: 'b.md', liens: 3 }])).toEqual({ liens: 5, notes: 2 })
  })

  it('avertit du nombre de liens cassés (dossier comme note)', async () => {
    let demande = ''
    const el = await afficher(async (c) => {
      demande = c
      return [
        { chemin: 'a.md', liens: 2 },
        { chemin: 'b.md', liens: 1 },
      ]
    })
    expect(demande).toBe('Dossier')
    expect(el.textContent).toContain("3 liens dans 2 notes pointent vers cet élément : ils seront cassés.")
  })

  it('aucun lien : pas d’avertissement ; échec : signalé', async () => {
    expect((await afficher(async () => [])).textContent).toBe('')
    expect((await afficher(async () => Promise.reject(new Error('x')))).textContent).toContain('Impossible de vérifier')
  })

  it('un seul lien : singulier', async () => {
    expect((await afficher(async () => [{ chemin: 'a.md', liens: 1 }])).textContent).toContain(
      "1 lien d'une autre note pointe vers cet élément : il sera cassé.",
    )
  })
})

describe('mise à la corbeille : partages suspendus', () => {
  afterEach(() => {
    document.body.innerHTML = ''
    fixerLangueCourante('fr')
  })

  const p = (id: string, chemin: string, statut: Partage['statut'] = 'actif'): Partage => ({ id, chemin, cree: 'x', expire: null, statut })
  const liste = [
    p('1', 'D/a.md'),
    p('2', 'D/a.md', 'a-confirmer'),
    p('3', 'D/S/b.md', 'inconnu'),
    p('4', 'D/c.md', 'invalide'),
    p('5', '.trash/D/d.md', 'suspendu'),
    p('6', 'Dx/e.md'),
  ]

  const afficher = async (chemin: string, dossier: boolean, lire: () => Promise<Partage[]>) => {
    const conteneur = document.createElement('div')
    document.body.appendChild(conteneur)
    const racine = createRoot(conteneur)
    await act(async () => racine.render(<AvertissementPartages chemin={chemin} dossier={dossier} lire={lire} />))
    return conteneur
  }

  it('compte les partages à suspendre (ni invalides, ni déjà suspendus, ni hors du dossier)', () => {
    expect(partagesASuspendre(liste, 'D')).toEqual({ liens: 3, notes: 2 })
    expect(partagesASuspendre(liste, 'D/a.md')).toEqual({ liens: 2, notes: 1 })
    expect(partagesASuspendre(liste, 'D/c.md')).toEqual({ liens: 0, notes: 0 })
  })

  it('note seule et dossier : avertissement ; rien de partagé ou liste illisible : rien', async () => {
    expect((await afficher('D/S/b.md', false, async () => liste)).textContent).toContain(
      "Cette note est partagée : son lien sera suspendu (il ne fonctionnera plus) jusqu'à sa restauration depuis la corbeille.",
    )
    expect((await afficher('D/a.md', false, async () => liste)).textContent).toContain('Cette note est partagée (2 liens)')
    expect((await afficher('D', true, async () => liste)).textContent).toContain(
      "Ce dossier contient 2 notes partagées : leurs partages seront suspendus (les liens ne fonctionneront plus) jusqu'à la restauration du dossier depuis la corbeille.",
    )
    expect((await afficher('D/S', true, async () => liste)).textContent).toContain('Ce dossier contient une note partagée')
    expect((await afficher('Autre', true, async () => liste)).textContent).toBe('')
    expect((await afficher('D', true, async () => Promise.reject(new Error('404')))).textContent).toBe('')
  })

  it('traduit', async () => {
    fixerLangueCourante('de')
    expect((await afficher('D', true, async () => liste)).textContent).toContain('Dieser Ordner enthält 2 freigegebene Notizen')
  })
})
