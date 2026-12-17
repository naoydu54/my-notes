// @vitest-environment jsdom
import { describe, expect, it, vi } from 'vitest'
import { ErreurDessinVide } from '../dessin/scene'
import { assainirHtml } from './assainir'
import { afficherNote, PROFONDEUR_MAX, type ContexteAffichage } from './integrations'

/** Faux dossier des notes : nom → contenu. La résolution se fait par nom exact (+ .md). */
function contexte(notes: Record<string, string>, extra: Partial<ContexteAffichage> = {}): ContexteAffichage {
  const chemins = Object.keys(notes)
  return {
    depuis: 'Racine.md',
    profondeur: 0,
    ancetres: new Set(['Racine.md']),
    lire: async (c) => {
      const t = notes[c]
      if (t === undefined) throw new Error('introuvable')
      return t
    },
    resoudre: async (cibles) =>
      new Map(cibles.map((c) => [c, chemins.find((p) => p === c || p === `${c}.md`) ?? null])),
    estAnnule: () => false,
    nettoyages: [],
    ...extra,
  }
}

async function afficher(texte: string, notes: Record<string, string>, extra: Partial<ContexteAffichage> = {}) {
  const el = document.createElement('div')
  await afficherNote(el, texte, contexte(notes, extra))
  return el
}

describe('assainirHtml', () => {
  it('retire scripts, gestionnaires d’événements, styles et adresses dangereuses', () => {
    const propre = assainirHtml(
      '<a href="javascript:alert(1)" onclick="x()">a</a><img src="x" onerror="y()"><script>z()</script>' +
        '<p style="color:red">p</p><svg><script>1</script></svg><a href="#/N.md" data-chemin="N.md">ok</a>',
    )
    expect(propre).not.toMatch(/javascript:|onclick|onerror|<script|style=|<svg/)
    expect(propre).toContain('<a href="#/N.md" data-chemin="N.md">ok</a>')
  })

  function analyser(html: string) {
    const el = document.createElement('div')
    el.innerHTML = assainirHtml(html)
    return el
  }
  const sansGestionnaire = (el: Element) =>
    Array.from(el.querySelectorAll('*')).every((n) => n.getAttributeNames().every((a) => !a.startsWith('on')))

  it('lien externe : target="_blank" et rel conservés', () => {
    const el = analyser('<a href="https://exemple.fr" target="_blank" rel="noopener noreferrer" class="lien-externe">x</a>')
    const a = el.querySelector('a')!
    expect(a.getAttribute('href')).toBe('https://exemple.fr')
    expect(a.getAttribute('target')).toBe('_blank')
    expect(a.getAttribute('rel')).toBe('noopener noreferrer')
  })

  it('target et rel inattendus retirés', () => {
    const a = analyser('<a href="https://exemple.fr" target="javascript:x" rel="opener">x</a>').querySelector('a')!
    expect(a.hasAttribute('target')).toBe(false)
    expect(a.hasAttribute('rel')).toBe(false)
  })

  it('adresses dangereuses toujours retirées, même avec target/rel', () => {
    for (const href of ['javascript:alert(1)', ' JaVaScRiPt:alert(1)', 'vbscript:x', 'data:text/html,<script>1</script>']) {
      const el = analyser(`<a href="${href}" target="_blank" rel="noopener" onclick="x()" onmouseover="y()">a</a><img src="${href}" onerror="z()">`)
      expect(el.querySelector('a')?.hasAttribute('href')).toBe(false)
      expect(el.querySelector('img')?.hasAttribute('src') ?? false).toBe(false)
      expect(sansGestionnaire(el)).toBe(true)
    }
  })

  it('tabindex, role, scope et title conservés ; tabindex non entier retiré', () => {
    const el = analyser(
      '<a class="lien-interne" role="link" tabindex="0" data-titre="T" title="Note introuvable : créer">t</a>' +
        '<span class="case-tache" role="checkbox" tabindex="0" aria-checked="false" onkeydown="x()"></span>' +
        '<table><tbody><tr><th scope="row">c</th><td>v</td></tr></tbody></table>' +
        '<span tabindex="javascript:1">z</span>',
    )
    const a = el.querySelector('a')!
    expect(a.getAttribute('tabindex')).toBe('0')
    expect(a.getAttribute('role')).toBe('link')
    expect(a.getAttribute('title')).toBe('Note introuvable : créer')
    expect(el.querySelector('.case-tache')?.getAttribute('tabindex')).toBe('0')
    expect(el.querySelector('th')?.getAttribute('scope')).toBe('row')
    expect(el.querySelector('span:not(.case-tache)')?.hasAttribute('tabindex')).toBe(false)
    expect(sansGestionnaire(el)).toBe(true)
  })
})

describe('affichage d’une note et de ses intégrations', () => {
  it('rendu complet (y compris page publique) : liens externes en nouvel onglet, liens internes atteignables au clavier', async () => {
    for (const options of [{}, { public: true }]) {
      const el = await afficher('[ext](https://exemple.fr) [[#Titre]] #etiquette\n\n- [ ] tâche\n\n# Titre', {}, { options })
      const ext = el.querySelector<HTMLAnchorElement>('a.lien-externe')!
      expect(ext.target).toBe('_blank')
      expect(ext.rel).toBe('noopener noreferrer')
      for (const n of Array.from(el.querySelectorAll('[role="link"], [role="checkbox"]'))) {
        expect(n.getAttribute('tabindex')).toBe('0')
      }
      expect(el.querySelectorAll('[role="link"]').length).toBeGreaterThan(0)
    }
  })

  it('HTML de la note jamais exécuté', async () => {
    const el = await afficher('<img src=x onerror="window.pirate=1">', {})
    expect(el.querySelector('img')).toBeNull()
    expect(el.textContent).toContain('<img src=x onerror="window.pirate=1">')
  })

  it('image intégrée avec sa largeur, via /api/brut', async () => {
    const el = await afficher('![[photo.png|250]]', { 'photo.png': '' })
    const img = el.querySelector('img')!
    expect(img.getAttribute('src')).toBe('/api/brut?chemin=photo.png')
    expect(img.width).toBe(250)
  })

  it('PDF : lien d’ouverture', async () => {
    const el = await afficher('![[doc.pdf]]', { 'doc.pdf': '' })
    expect(el.querySelector('a')?.textContent).toBe('Ouvrir le PDF : doc.pdf')
    expect(el.querySelector('a')?.getAttribute('rel')).toBe('noopener noreferrer')
  })

  it('note intégrée (section) rendue', async () => {
    const el = await afficher('![[Autre#Deux]]', { 'Autre.md': '# Un\nnon\n# Deux\n**oui**' })
    expect(el.querySelector('.integration-note strong')?.textContent).toBe('oui')
    expect(el.textContent).not.toContain('non')
  })

  it('boucle de notes intégrées arrêtée', async () => {
    const el = await afficher('![[A]]', { 'A.md': 'dans A ![[B]]', 'B.md': 'dans B ![[A]]' })
    expect(el.textContent).toContain('dans A')
    expect(el.textContent).toContain('dans B')
    expect(el.textContent).toContain("Intégration de « A » ignorée (elle s'intègre elle-même).")
  })

  it('une note qui s’intègre elle-même', async () => {
    const el = await afficher('moi ![[Racine]]', { 'Racine.md': 'moi ![[Racine]]' })
    expect(el.querySelectorAll('.integration-note')).toHaveLength(0)
    expect(el.textContent).toContain('ignorée')
  })

  it(`profondeur maximale (${PROFONDEUR_MAX})`, async () => {
    const notes: Record<string, string> = {}
    for (let i = 1; i <= 6; i++) notes[`N${i}.md`] = `niveau ${i} ![[N${i + 1}]]`
    const el = await afficher('![[N1]]', notes)
    expect(el.textContent).toContain('niveau 3')
    expect(el.textContent).not.toContain('niveau 4')
    expect(el.textContent).toContain('profondeur maximale')
  })

  it('cible introuvable', async () => {
    const el = await afficher('![[Fantome]] et [[Absente]]', {})
    expect(el.querySelector('.integration-absente')?.textContent).toBe('Introuvable : Fantome')
    expect(el.querySelector('a.absent')?.getAttribute('data-cible')).toBe('Absente')
  })

  it('aperçu de dessin : produit par Excalidraw à partir du fichier, cliquable', async () => {
    const apercuDessin = vi.fn(async () => ({ url: 'blob:apercu', largeur: 400 }))
    const nettoyages: (() => void)[] = []
    const el = await afficher(
      '![[Plan.excalidraw]]',
      { 'Plan.excalidraw': '{"type":"excalidraw","elements":[]}' },
      { apercuDessin, nettoyages },
    )
    expect(apercuDessin).toHaveBeenCalledWith('{"type":"excalidraw","elements":[]}')
    const lien = el.querySelector('.integration-dessin a')!
    expect(lien.getAttribute('data-chemin')).toBe('Plan.excalidraw')
    expect(lien.querySelector('img')?.getAttribute('src')).toBe('blob:apercu')
    expect(nettoyages).toHaveLength(1)
  })

  it('aperçu de dessin impossible : message', async () => {
    const el = await afficher(
      '![[Cassé.excalidraw]]',
      { 'Cassé.excalidraw': 'pas du json' },
      { apercuDessin: async () => Promise.reject(new Error('JSON illisible')) },
    )
    expect(el.textContent).toContain('Aperçu du dessin « Cassé.excalidraw » impossible : JSON illisible')
  })

  it('dessin vide : encadré neutre « ouvrir pour dessiner », pas une erreur', async () => {
    const el = await afficher(
      '![[Vide.excalidraw]]',
      { 'Vide.excalidraw': '{"type":"excalidraw","elements":[]}' },
      { apercuDessin: async () => Promise.reject(new ErreurDessinVide('dessin vide')) },
    )
    const encadre = el.querySelector('.integration-dessin a .integration-dessin-vide')!
    expect(encadre.textContent).toBe('Dessin vide « Vide.excalidraw » — ouvrir pour dessiner')
    expect(el.querySelector('.integration-absente')).toBeNull()
  })

  it('diagramme draw.io : image encadrée (classe image-diagramme), cliquable', async () => {
    const el = await afficher('![[S.drawio.svg]]', { 'S.drawio.svg': '<svg/>' })
    const img = el.querySelector('a.integration-diagramme img.image-diagramme')
    expect(img).not.toBeNull()
  })

  it('aucune intégration traitée après annulation', async () => {
    const lire = vi.fn(async () => 'x')
    const el = document.createElement('div')
    await afficherNote(el, '![[A]]', { ...contexte({ 'A.md': 'x' }), lire, estAnnule: () => true })
    expect(lire).not.toHaveBeenCalled()
  })
})
