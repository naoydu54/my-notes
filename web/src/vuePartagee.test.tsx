// @vitest-environment jsdom
// Vue partagée (deux panneaux) : aucune frappe perdue ni envoyée dans l'autre panneau
// quand l'un se recharge, quand on change d'onglet, ou quand une complétion se termine
// après le remontage d'un éditeur.
import { EditorView } from '@codemirror/view'
import { EditorState } from '@codemirror/state'
import { CompletionContext } from '@codemirror/autocomplete'
import { act, useRef, useState } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

;(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true
// jsdom ne mesure rien : CodeMirror demande les rectangles des plages de texte.
const rectVide = { x: 0, y: 0, width: 0, height: 0, top: 0, left: 0, right: 0, bottom: 0, toJSON: () => ({}) }
Range.prototype.getClientRects = function () {
  return Object.assign([], { item: () => null }) as unknown as DOMRectList
}
Range.prototype.getBoundingClientRect = () => rectVide as DOMRect
;(document as unknown as { execCommand: () => boolean }).execCommand = () => false

// --- Disque simulé (le serveur de notes) ------------------------------------------------
const disque = new Map<string, { contenu: string; version: number }>()
let ecritures: { chemin: string; contenu: string }[] = []

vi.mock('./api', async (original) => {
  const vrai = await original<typeof import('./api')>()
  return {
    ...vrai,
    lireFichier: async (chemin: string) => {
      const f = disque.get(chemin)
      if (!f) throw new vrai.ErreurApi('introuvable', 404)
      return { chemin, contenu: f.contenu, version: String(f.version), modifiable: true }
    },
    ecrireFichier: async (chemin: string, contenu: string, versionAttendue: string) => {
      await Promise.resolve()
      const f = disque.get(chemin)
      if (f && String(f.version) !== versionAttendue) throw new vrai.ErreurConflit('conflit', String(f.version))
      const version = (f?.version ?? 0) + 1
      disque.set(chemin, { contenu, version })
      ecritures.push({ chemin, contenu })
      return String(version)
    },
    resoudreLiens: async () => ({}),
  }
})

const { VueFichier } = await import('./VueFichier')
const { Enregistreur } = await import('./enregistreur')
const { sourceCommandes } = await import('./editeur/commandes')
const { peutPrendreFocus, panneauDuFocus } = await import('./focus')
const { deciderVerification } = await import('./verificationNote')
const { fixerLangueCourante } = await import('./i18n')

/** Modification faite hors de l'application (connecteur IA, autre appareil). */
const modifierSurDisque = (chemin: string, contenu: string) => {
  const f = disque.get(chemin)!
  disque.set(chemin, { contenu, version: f.version + 1 })
}

let racine: Root | null = null
let conteneur: HTMLElement | null = null

beforeEach(() => {
  fixerLangueCourante('fr')
  vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout', 'setInterval', 'clearInterval', 'Date'] })
  Object.defineProperty(document, 'visibilityState', { configurable: true, get: () => 'visible' })
  disque.clear()
  ecritures = []
  localStorage.clear()
})
afterEach(async () => {
  await act(async () => racine?.unmount())
  racine = null
  conteneur?.remove()
  conteneur = null
  document.body.innerHTML = ''
  vi.useRealTimers()
})

const attendre = async (ms = 0) => {
  await act(async () => {
    await vi.advanceTimersByTimeAsync(ms)
  })
}

type Controle = {
  generation: (panneau: 1 | 2) => void
  cheminB: (c: string, focus?: boolean) => void
  fermerA: () => void
}

/** Deux panneaux, chacun avec sa note (comme Espace.tsx, sections `data-panneau`). */
async function monterDeuxPanneaux(cheminA: string, cheminB: string, options: { focusB?: boolean } = {}) {
  const avis: string[] = []
  const ctrl = {} as Controle
  function Deux() {
    const [gen, setGen] = useState<[number, number]>([0, 0])
    const [b, setB] = useState({ chemin: cheminB, focus: options.focusB ?? false, cle: 0 })
    const [aOuvert, setAOuvert] = useState(true)
    // Références stables, comme Espace.refEnr (une par panneau).
    const refA = useRef(null)
    const refB = useRef(null)
    ctrl.generation = (p) => setGen((g) => (p === 1 ? [g[0] + 1, g[1]] : [g[0], g[1] + 1]))
    ctrl.cheminB = (c, focus = false) => setB((x) => ({ chemin: c, focus, cle: x.cle + 1 }))
    ctrl.fermerA = () => setAOuvert(false)
    const commun = {
      onArbreModifie: () => {},
      onAvis: (m: string) => avis.push(m),
      onOuvrir: () => {},
      onOuvrirCible: () => {},
      fichiers: () => [],
      infos: null,
    }
    return (
      <div className="panneaux">
        <section className="panneau" data-panneau="p1">
          {aOuvert && <VueFichier key={cheminA} chemin={cheminA} generation={gen[0]} enregistreurRef={refA} {...commun} />}
        </section>
        <section className="panneau" data-panneau="p2">
          <VueFichier
            key={`${b.cle}|${b.chemin}`}
            chemin={b.chemin}
            generation={gen[1]}
            enregistreurRef={refB}
            focusEditeur={b.focus}
            {...commun}
          />
        </section>
      </div>
    )
  }
  conteneur = document.createElement('div')
  document.body.append(conteneur)
  racine = createRoot(conteneur)
  await act(async () => racine!.render(<Deux />))
  await attendre(10)
  return { ctrl, avis }
}

/** Vue CodeMirror du panneau (dans le shadow DOM de l'éditeur). */
function vueDu(panneau: 1 | 2): EditorView {
  const hote = document.querySelector(`[data-panneau="p${panneau}"] .editeur-cm`)
  const cm = hote?.shadowRoot?.querySelector('.cm-editor')
  const v = cm ? EditorView.findFromDOM(cm as HTMLElement) : null
  if (!v) throw new Error(`pas d'éditeur dans le panneau ${panneau}`)
  return v
}

/** Frappe d'un caractère dans l'éditeur qui a réellement le focus (comme le clavier). */
function taper(texte: string) {
  for (const c of texte) {
    const vue = [1, 2].map((p) => vueDu(p as 1 | 2)).find((v) => v.hasFocus)
    if (!vue) throw new Error('aucun éditeur n’a le focus : la frappe serait perdue')
    act(() => {
      const fin = vue.state.selection.main.head
      vue.dispatch({ changes: { from: fin, insert: c }, selection: { anchor: fin + 1 }, userEvent: 'input.type' })
    })
  }
}

function focaliser(panneau: 1 | 2) {
  const v = vueDu(panneau)
  act(() => {
    v.dispatch({ selection: { anchor: v.state.doc.length } })
    v.focus()
  })
  expect(v.hasFocus).toBe(true)
}

describe('vue partagée : rechargement d’un panneau pendant la saisie dans l’autre', () => {
  it('modification sur disque de la note B + rechargement : tout reste dans A, A garde le focus, B est relue sans être recréée', async () => {
    disque.set('A.md', { contenu: 'A\n', version: 1 })
    disque.set('B.md', { contenu: 'B\n', version: 1 })
    const { ctrl } = await monterDeuxPanneaux('A.md', 'B.md')
    focaliser(1)
    const vueB = vueDu(2)
    taper('bonjour ')
    modifierSurDisque('B.md', 'B modifiée ailleurs\n')
    await act(async () => ctrl.generation(2))
    taper('le monde')
    await attendre(50)
    taper(' !')
    expect(vueDu(1).hasFocus).toBe(true)
    expect(vueDu(1).state.doc.toString()).toBe('A\nbonjour le monde !')
    // B relue dans le même éditeur (pas de remontage, donc pas de focus pris).
    expect(vueDu(2)).toBe(vueB)
    expect(vueB.state.doc.toString()).toBe('B modifiée ailleurs\n')
    await attendre(1500)
    expect(disque.get('A.md')!.contenu).toBe('A\nbonjour le monde !')
    expect(disque.get('B.md')!.contenu).toBe('B modifiée ailleurs\n')
  })

  it('note B qu’on vient de créer (focus initial) : son rechargement ne vole pas le focus de A', async () => {
    disque.set('A.md', { contenu: '', version: 1 })
    disque.set('Nouvelle.md', { contenu: '', version: 1 })
    const { ctrl } = await monterDeuxPanneaux('A.md', 'Nouvelle.md', { focusB: true })
    // À l'ouverture, rien d'autre n'avait le focus : la nouvelle note le prend (comportement voulu).
    expect(vueDu(2).hasFocus).toBe(true)
    focaliser(1)
    taper('abc')
    // Écriture faite ailleurs dans B, puis rechargement (événement « fichier écrit » + génération).
    modifierSurDisque('Nouvelle.md', 'ajout du connecteur\n')
    await act(async () => ctrl.generation(2))
    await attendre(10)
    taper('def')
    expect(vueDu(1).hasFocus).toBe(true)
    expect(vueDu(2).hasFocus).toBe(false)
    expect(vueDu(1).state.doc.toString()).toBe('abcdef')
    expect(vueDu(2).state.doc.toString()).toBe('ajout du connecteur\n')
  })

  it('une note ouverte avec « focus initial » dans l’autre panneau pendant qu’on écrit ne prend pas le focus', async () => {
    disque.set('A.md', { contenu: '', version: 1 })
    disque.set('B.md', { contenu: 'b', version: 1 })
    disque.set('C.md', { contenu: '', version: 1 })
    const { ctrl } = await monterDeuxPanneaux('A.md', 'B.md')
    focaliser(1)
    taper('12')
    await act(async () => ctrl.cheminB('C.md', true))
    await attendre(10)
    taper('34')
    expect(vueDu(1).state.doc.toString()).toBe('1234')
    expect(vueDu(2).state.doc.toString()).toBe('')
    expect(vueDu(1).hasFocus).toBe(true)
  })

  it('même note dans les deux panneaux : l’enregistrement de A recharge B sans lui donner le focus ni perdre de frappe', async () => {
    disque.set('N.md', { contenu: 'x\n', version: 1 })
    await monterDeuxPanneaux('N.md', 'N.md', { focusB: true })
    focaliser(1)
    const vueB = vueDu(2)
    taper('première salve')
    await attendre(1100) // enregistrement de A
    expect(disque.get('N.md')!.contenu).toBe('x\npremière salve')
    taper(' et')
    await attendre(1300) // B est prévenue et se recharge
    taper(' la suite')
    expect(vueDu(1).hasFocus).toBe(true)
    expect(vueDu(2)).toBe(vueB)
    expect(vueB.hasFocus).toBe(false)
    expect(vueDu(1).state.doc.toString()).toBe('x\npremière salve et la suite')
    await attendre(6000)
    expect(disque.get('N.md')!.contenu).toBe('x\npremière salve et la suite')
    expect(vueB.state.doc.toString()).toBe('x\npremière salve et la suite')
  })

  it('B a des frappes non enregistrées : le rechargement ne remplace rien, conflit signalé', async () => {
    disque.set('A.md', { contenu: '', version: 1 })
    disque.set('B.md', { contenu: 'b', version: 1 })
    const { ctrl } = await monterDeuxPanneaux('A.md', 'B.md')
    focaliser(2)
    taper('XYZ')
    modifierSurDisque('B.md', 'autre version')
    await act(async () => ctrl.generation(2))
    await attendre(10)
    expect(vueDu(2).state.doc.toString()).toBe('bXYZ')
    // L'enregistrement programmé constate le changement : conflit, rien d'écrasé, texte gardé.
    await attendre(6000)
    expect(document.querySelector('[data-panneau="p2"]')!.textContent).toMatch(/modifiée ailleurs/i)
    expect(vueDu(2).state.doc.toString()).toBe('bXYZ')
    expect(disque.get('B.md')!.contenu).toBe('autre version')
  })
})

describe('changement d’onglet pendant une saisie', () => {
  it('frappes arrivées pendant l’enregistrement puis fermeture de la note : tout est écrit', async () => {
    disque.set('A.md', { contenu: '', version: 1 })
    disque.set('B.md', { contenu: '', version: 1 })
    const { ctrl } = await monterDeuxPanneaux('A.md', 'B.md')
    focaliser(1)
    taper('avant')
    // Comme Espace.appliquer : enregistrement de la note quittée…
    const vue = vueDu(1)
    const hote = vue.dom.getRootNode() as ShadowRoot
    expect(hote).toBeTruthy()
    // … pendant lequel l'utilisateur continue de taper, puis l'onglet change aussitôt.
    taper(' pendant')
    await act(async () => ctrl.fermerA())
    await attendre(100)
    expect(disque.get('A.md')!.contenu).toBe('avant pendant')
  })

  it('Enregistreur.fermer : écrit les frappes arrivées pendant une écriture en cours', async () => {
    const ecrits: string[] = []
    let liberer: (() => void) | null = null
    const enr = new Enregistreur('n.md', '', 'v0', { fin: 'lf', bom: false } as never, (_c, contenu) => {
      ecrits.push(contenu)
      return new Promise((r) => {
        liberer = () => r(`v${ecrits.length}`)
      })
    })
    enr.modifier('a')
    const vidage = enr.vider()
    await Promise.resolve()
    enr.modifier('ab') // frappe pendant l'écriture
    liberer!()
    await vidage
    enr.modifier('abc') // frappe entre la fin de vider() et le changement d'onglet
    const fin = enr.fermer()
    await vi.advanceTimersByTimeAsync(0)
    liberer!()
    await fin
    expect(ecrits.at(-1)).toBe('abc')
    expect(enr.nonEnregistre).toBe(false)
  })

  it('Enregistreur.fermer : rien n’est écrit en conflit (l’utilisateur a choisi de quitter)', async () => {
    const ecrire = vi.fn(async () => 'v1')
    const enr = new Enregistreur('n.md', '', 'v0', { fin: 'lf', bom: false } as never, ecrire)
    enr.modifier('a')
    enr.signalerConflit()
    await enr.fermer()
    expect(ecrire).not.toHaveBeenCalled()
  })
})

describe('complétion pendant un remontage', () => {
  const ctx = (vue: EditorView) => new CompletionContext(vue.state, vue.state.selection.main.head, true)

  it('« / Dessin » : éditeur recréé avant la fin de la création → lien inséré dans l’éditeur actuel de la note', async () => {
    let resoudre: ((l: string) => void) | null = null
    let courante: EditorView | null = null
    const avis = vi.fn()
    const actions = {
      nouveauDessin: () => new Promise<string | null>((r) => (resoudre = r)),
      nouveauDiagramme: async () => null,
      choisirImages: async () => [],
      prendrePhoto: async () => [],
      avis,
      vueCourante: () => courante,
    }
    const parent = document.createElement('div')
    document.body.append(parent)
    const v1 = new EditorView({ parent, state: EditorState.create({ doc: 'texte /dess' }) })
    v1.dispatch({ selection: { anchor: v1.state.doc.length } })
    const res = sourceCommandes(() => actions)(ctx(v1))!
    const dessin = res.options.find((o) => /dessin/i.test(o.label))!
    ;(dessin.apply as (v: EditorView, c: unknown, f: number, t: number) => void)(v1, dessin, res.from, v1.state.doc.length)
    expect(v1.state.doc.toString()).toBe('texte ')
    // Rechargement complet : l'éditeur est détruit et un autre prend sa place.
    const texte = v1.state.doc.toString()
    v1.destroy()
    courante = new EditorView({ parent, state: EditorState.create({ doc: texte, selection: { anchor: texte.length } }) })
    resoudre!('Dessin 1.excalidraw')
    await vi.advanceTimersByTimeAsync(0)
    expect(courante.state.doc.toString()).toBe('texte ![[Dessin 1.excalidraw]]')
    expect(avis).not.toHaveBeenCalled()
    courante.destroy()
  })

  it('note fermée entre-temps : avis avec le lien à coller (rien de perdu sans le dire)', async () => {
    let resoudre: ((l: string) => void) | null = null
    const avis = vi.fn()
    const actions = {
      nouveauDessin: () => new Promise<string | null>((r) => (resoudre = r)),
      nouveauDiagramme: async () => null,
      choisirImages: async () => [],
      prendrePhoto: async () => [],
      avis,
      vueCourante: () => null,
    }
    const parent = document.createElement('div')
    document.body.append(parent)
    const v1 = new EditorView({ parent, state: EditorState.create({ doc: '/dess', selection: { anchor: 5 } }) })
    const res = sourceCommandes(() => actions)(ctx(v1))!
    const dessin = res.options.find((o) => /dessin/i.test(o.label))!
    ;(dessin.apply as (v: EditorView, c: unknown, f: number, t: number) => void)(v1, dessin, res.from, 5)
    v1.destroy()
    resoudre!('D.excalidraw')
    await vi.advanceTimersByTimeAsync(0)
    expect(avis).toHaveBeenCalledWith(expect.stringContaining('![[D.excalidraw]]'))
  })
})

describe('règles de focus', () => {
  const panneau = (id: string) => {
    const s = document.createElement('section')
    s.dataset.panneau = id
    document.body.append(s)
    return s
  }

  it('un champ où l’on écrit dans un autre panneau garde le focus ; un bouton ne compte pas', () => {
    const p1 = panneau('p1')
    const p2 = panneau('p2')
    const zone = document.createElement('textarea')
    p1.append(zone)
    const cible = document.createElement('div')
    p2.append(cible)
    zone.focus()
    expect(peutPrendreFocus(cible)).toBe(false)
    expect(panneauDuFocus()).toBe('p1')
    const voisin = document.createElement('input')
    p2.append(voisin)
    voisin.focus()
    expect(peutPrendreFocus(cible)).toBe(true)
    const bouton = document.createElement('button')
    p1.append(bouton)
    bouton.focus()
    expect(peutPrendreFocus(cible)).toBe(true)
    bouton.blur()
    expect(peutPrendreFocus(cible)).toBe(true)
  })

  it('composition (IME) en cours : la vérification attend au lieu de recharger', () => {
    const base = { versionDisque: '2', versionConnue: '1', nonEnregistre: false, occupe: false, saisieRecente: false, conflit: false }
    expect(deciderVerification(base)).toBe('recharger')
    expect(deciderVerification({ ...base, composition: true })).toBe('attendre')
  })
})
