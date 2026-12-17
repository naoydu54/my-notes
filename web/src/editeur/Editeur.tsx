import { autocompletion, closeBrackets, closeBracketsKeymap, completionKeymap } from '@codemirror/autocomplete'
import { defaultKeymap, history, historyKeymap, indentWithTab } from '@codemirror/commands'
import { markdown, markdownLanguage } from '@codemirror/lang-markdown'
import { indentUnit, syntaxHighlighting, syntaxTree } from '@codemirror/language'
import { languages } from '@codemirror/language-data'
import { highlightSelectionMatches, search, searchKeymap } from '@codemirror/search'
import { Annotation, Compartment, EditorState, Prec, Transaction } from '@codemirror/state'
import { drawSelection, EditorView, keymap, placeholder } from '@codemirror/view'
import { classHighlighter } from '@lezer/highlight'
import { useEffect, useRef, type RefObject } from 'react'
import { lireFichier, resoudreLiens, urlBrut } from '../api'
import { apercuEnDirect, basculerCase, liensWikiDeLigne } from './apercu'
import { blocsApercu, type ServicesBlocs } from './blocs'
import { tableauxEditeur } from './tableauxEditeur'
import { commentairesEditeur } from './commentaires'
import { liensAbsents } from './liensAbsents'
import { encadresRepliesEditeur } from './encadresReplies'
import { indentationCode } from './indentationCode'
import { commandeSortirCitation } from './citations'
import { commandeSuiteListe } from './listes'
import { collerCommeFichiers, marquesEnvoi, reserverPosition, trierFichiersColles } from './collage'
import {
  COMMANDES,
  sourceCommandes,
  sourceLangages,
  sourceLiens,
  type ActionsEditeur,
} from './commandes'
import { estSombre } from '../apparence'
import { themeEditeur } from './theme'
import { surChangementLangue, t as tr } from '../i18n'
import { phrasesCodeMirror } from './phrases'
import { peutPrendreFocus } from '../focus'

/** Transaction qui installe le texte relu sur le disque (pas une frappe : rien à enregistrer). */
const rechargementDisque = Annotation.define<boolean>()

/** Textes de l'éditeur qui suivent la langue de l'interface (recherche, texte d'invite). */
const extensionsLangue = () => [
  EditorState.phrases.of(phrasesCodeMirror()),
  placeholder(tr('editeur.placeholder')),
]

/** Lien activé (Ctrl/Cmd + clic, appui long) dans l'éditeur. */
export type LienActive = { genre: 'wiki'; interieur: string } | { genre: 'url'; url: string }

export interface ActionsEditeurCompletes extends ActionsEditeur {
  /**
   * Téléverse des fichiers collés ou déposés (images, PDF) ; renvoie les
   * textes de liens de ceux qui ont été envoyés (les échecs sont signalés par
   * un avis, sans interrompre les autres envois).
   */
  televerserFichiers: (fichiers: File[]) => Promise<string[]>
  /** Ouvre la cible d'un lien (`nouvelOnglet` : clic molette, onglet de l'application). */
  ouvrirLien: (lien: LienActive, nouvelOnglet?: boolean) => void
}

interface Props {
  texteInitial: string
  onModifie: (texte: string) => void
  actions: ActionsEditeurCompletes
  /** Liste des fichiers (complétion des liens). */
  fichiers: () => readonly string[]
  etiquette: string
  /** Note éditée : résolution des images et dessins intégrés (sans elle, pas d'aperçu des intégrations). */
  chemin?: string
  /** Reçoit les commandes de l'éditeur (sommaire). */
  controle?: RefObject<ControleEditeur | null>
  /** Position à retrouver à l'ouverture (retour d'un dessin, rechargement silencieux). */
  positionInitiale?: PositionEditeur
  /** Appelé quand le curseur ou le défilement change (position à mémoriser). */
  onPosition?: (p: PositionEditeur) => void
  /** Vrai à l'ouverture d'une note qu'on vient de créer : le curseur y est placé pour écrire tout de suite. */
  focusInitial?: boolean
  /**
   * Mode source (« Markdown ») : texte brut, sans aperçu en direct (marques **, #,
   * liens visibles ; pas d'images, tableaux, encadrés ni dessins), police à chasse
   * fixe. Change à chaud, sans recréer l'éditeur ni toucher au texte.
   */
  source?: boolean
}

/** Mode source : police à chasse fixe (le reste vient de l'absence de l'aperçu). */
const themeSource = [
  EditorView.editorAttributes.of({ class: 'cm-mode-source' }),
  EditorView.theme({ '.cm-content': { fontFamily: 'var(--mono)', fontSize: '15px' } }),
]

/** Curseur et défilement de l'éditeur (positions dans le texte, robustes aux hauteurs estimées). */
export interface PositionEditeur {
  anchor: number
  head: number
  /** Position du texte en haut de la zone visible. */
  haut: number
}

export interface ControleEditeur {
  /** Place le curseur au début de la ligne (1 = première) et la fait défiler à l'écran. */
  allerALigne: (ligne: number) => void
  /** Curseur et défilement actuels. */
  position: () => PositionEditeur
  /** Texte actuellement dans l'éditeur. */
  texte: () => string
  /**
   * Remplace le texte par celui relu sur le disque, dans le même éditeur (pas de
   * remontage : le focus, la complétion ouverte et le curseur sont gardés ; seule
   * la partie qui diffère est remplacée). Hors historique d'annulation.
   */
  remplacer: (texte: string) => void
  /** Vrai pendant une composition (IME, dictée, accents morts) : ne rien remplacer. */
  compositionEnCours: () => boolean
  /** Vue CodeMirror (insertion d'un lien après une opération asynchrone). */
  vue: EditorView
}

/** Plus petite modification qui transforme `ancien` en `nouveau` (début et fin communs gardés). */
export function differenceMinimale(ancien: string, nouveau: string): { from: number; to: number; insert: string } | null {
  if (ancien === nouveau) return null
  const min = Math.min(ancien.length, nouveau.length)
  let debut = 0
  while (debut < min && ancien.charCodeAt(debut) === nouveau.charCodeAt(debut)) debut++
  let fin = 0
  while (fin < min - debut && ancien.charCodeAt(ancien.length - 1 - fin) === nouveau.charCodeAt(nouveau.length - 1 - fin)) fin++
  return { from: debut, to: ancien.length - fin, insert: nouveau.slice(debut, nouveau.length - fin) }
}

/** Position actuelle d'une vue : curseur, et début de la ligne visible en haut de l'éditeur. */
function lirePosition(vue: EditorView): PositionEditeur {
  const sel = vue.state.selection.main
  // Hauteur (repère du document) du haut de la zone visible.
  const y = vue.scrollDOM.getBoundingClientRect().top - vue.documentTop
  const bloc = vue.lineBlockAtHeight(Math.max(0, y))
  return { anchor: sel.anchor, head: sel.head, haut: y <= 0 ? 0 : bloc.from }
}

const NOMS_LANGAGES = [...new Set(languages.map((l) => l.name.toLowerCase()).filter((n) => !/\s/.test(n)))].sort()

/** Lien sous la position `pos`, s'il y en a un. */
function lienEn(view: EditorView, pos: number): LienActive | null {
  const ligne = view.state.doc.lineAt(pos)
  for (const l of liensWikiDeLigne(ligne.text, ligne.from)) {
    if (pos >= l.from && pos <= l.to) return { genre: 'wiki', interieur: l.interieur }
  }
  let n: ReturnType<ReturnType<typeof syntaxTree>['resolveInner']> | null = syntaxTree(view.state).resolveInner(pos, 1)
  for (; n; n = n.parent) {
    if (n.name === 'Link' || n.name === 'Autolink') {
      const url = n.getChild('URL')
      if (url) return { genre: 'url', url: view.state.sliceDoc(url.from, url.to) }
    }
    if (n.name === 'URL') return { genre: 'url', url: view.state.sliceDoc(n.from, n.to) }
  }
  return null
}

/** Services réels de l'aperçu des intégrations ; `liberer` rend les adresses blob: des dessins. */
function servicesReels(depuis: string, ouvrir: (interieur: string) => void): ServicesBlocs & { liberer: () => void } {
  const dessins = new Map<string, Promise<{ url: string; largeur: number }>>()
  return {
    depuis,
    resoudre: resoudreLiens,
    urlBrut,
    ouvrir,
    apercuDessin: (chemin) => {
      let p = dessins.get(chemin)
      if (!p) {
        p = (async () => {
          const f = await lireFichier(chemin)
          if (!f.modifiable) throw new Error(tr('lecture.fichierNonUtf8'))
          const { creerApercu } = await import('../dessin/apercu')
          return creerApercu(f.contenu, estSombre())
        })()
        // Un échec n'est pas mémorisé : nouvel essai au prochain affichage.
        p.catch(() => dessins.delete(chemin))
        dessins.set(chemin, p)
      }
      return p
    },
    liberer: () => {
      for (const p of dessins.values()) p.then((r) => URL.revokeObjectURL(r.url)).catch(() => {})
      dessins.clear()
    },
  }
}

/**
 * Insère `![[lien]]` (un par ligne) en pos, sans enregistrer autre chose que
 * ce texte. Le curseur passe après l'insertion s'il était à cet endroit.
 */
function insererA(view: EditorView, liens: string[], pos: number) {
  if (liens.length === 0) return
  const texte = liens.map((l) => `![[${l}]]`).join('\n')
  const sel = view.state.selection.main
  view.dispatch({
    changes: { from: pos, insert: texte },
    ...(sel.empty && sel.head === pos ? { selection: { anchor: pos + texte.length } } : {}),
    userEvent: 'input',
  })
}

/** Appui long (tactile) : délai et tolérance de mouvement. */
const APPUI_LONG_MS = 550

/**
 * Éditeur CodeMirror 6 d'une note. Monté dans un shadow DOM pour que ses
 * styles passent par des feuilles construites (aucune balise <style>, CSP stricte).
 * Le texte transmis à `onModifie` est exactement le contenu du document.
 */
export function Editeur({ texteInitial, onModifie, actions, fichiers, etiquette, chemin, controle, positionInitiale, onPosition, focusInitial, source = false }: Props) {
  const hote = useRef<HTMLDivElement>(null)
  /** Bascule aperçu / source à chaud (voir l'effet plus bas). */
  const bascule = useRef<((source: boolean) => void) | null>(null)
  const sourceRef = useRef(source)
  sourceRef.current = source
  const rappels = useRef({ onModifie, actions, fichiers, onPosition })
  rappels.current = { onModifie, actions, fichiers, onPosition }

  useEffect(() => {
    const el = hote.current
    if (!el) return
    const ombre = el.shadowRoot ?? el.attachShadow({ mode: 'open' })
    const parent = document.createElement('div')
    parent.style.height = '100%' // CSSOM : autorisé par la CSP (pas d'attribut style)
    ombre.replaceChildren(parent)
    const actionsCourantes = () => rappels.current.actions
    const services =
      chemin === undefined
        ? null
        : servicesReels(chemin, (interieur) => actionsCourantes().ouvrirLien({ genre: 'wiki', interieur }))

    let detruit = false
    /**
     * Fichiers envoyés alors que cet éditeur a été fermé entre-temps : leurs liens
     * vont dans l'éditeur qui affiche maintenant la note (même panneau), sinon un
     * avis donne le texte du lien. Jamais d'insertion silencieusement perdue.
     */
    const insererApresFermeture = (liens: string[]) => {
      if (liens.length === 0) return
      const autre = actionsCourantes().vueCourante?.()
      if (autre && autre.dom.isConnected) insererA(autre, liens, autre.state.selection.main.head)
      else actionsCourantes().avis(tr('editeur.lienNonInsere', { liens: liens.map((l) => `![[${l}]]`).join(' ') }))
    }
    /** Envoie les fichiers acceptés, puis insère leurs liens à la position réservée. */
    const envoyer = (view: EditorView, fichiers: File[], pos: number) => {
      const { acceptes, ignores } = trierFichiersColles(fichiers)
      if (ignores.length > 0) {
        actionsCourantes().avis(
          ignores.length > 1
            ? tr('editeur.fichiersIgnores', { n: ignores.length })
            : tr('editeur.fichierIgnore', { nom: ignores[0]?.name ?? '' }),
        )
      }
      if (acceptes.length === 0) return
      const reserve = reserverPosition(view, pos)
      actionsCourantes()
        .televerserFichiers(acceptes)
        .then((liens) => {
          if (!detruit) insererA(view, liens, reserve.position())
          else insererApresFermeture(liens)
        })
        .catch((err: unknown) => actionsCourantes().avis(err instanceof Error ? err.message : String(err)))
        .finally(() => {
          if (!detruit) reserve.liberer()
        })
    }

    let minuteurAppui: ReturnType<typeof setTimeout> | null = null
    let departAppui: { x: number; y: number } | null = null
    const annulerAppui = () => {
      if (minuteurAppui) clearTimeout(minuteurAppui)
      minuteurAppui = null
      departAppui = null
    }

    const langue = new Compartment()
    const apercu = new Compartment()
    /** Extensions de l'aperçu en direct (décorations et widgets ; jamais le texte). */
    const extensionsApercu = (src: boolean) =>
      src
        ? themeSource
        : [
            apercuEnDirect,
            commentairesEditeur(),
            encadresRepliesEditeur(),
            blocsApercu(services),
            liensAbsents(),
            tableauxEditeur({
              avis: (m) => actionsCourantes().avis(m),
              ouvrir: (interieur) => actionsCourantes().ouvrirLien({ genre: 'wiki', interieur }),
            }),
          ]
    const vue = new EditorView({
      root: ombre,
      parent,
      state: EditorState.create({
        doc: texteInitial,
        extensions: [
          history(),
          drawSelection(),
          EditorView.lineWrapping,
          indentUnit.of('    '),
          // Entrée dans une liste (voir listes.ts). Même priorité que le raccourci de markdown(),
          // placé avant lui : la complétion (priorité plus haute) garde la main sur Entrée.
          Prec.high(keymap.of([{ key: 'Enter', run: commandeSuiteListe }])),
          markdown({ base: markdownLanguage, codeLanguages: languages }),
          syntaxHighlighting(classHighlighter),
          apercu.of(extensionsApercu(sourceRef.current)),
          indentationCode(),
          marquesEnvoi,
          // Entrée sur une ligne « > » vide : sortie de la citation (avant la suite des listes).
          Prec.highest(keymap.of([{ key: 'Enter', run: commandeSortirCitation }])),
          search({ top: true }),
          highlightSelectionMatches(),
          closeBrackets(),
          autocompletion({
            override: [
              sourceCommandes(actionsCourantes),
              sourceLiens(() => rappels.current.fichiers()),
              sourceLangages(() => NOMS_LANGAGES),
            ],
            icons: false,
            optionClass: (c) => (c.type === 'bientot' ? 'cm-option-grisee' : ''),
            // Pas d'ouverture sur la touche Entrée seule si rien n'est tapé : comportement par défaut.
          }),
          keymap.of([
            {
              // Ctrl/Cmd + Maj + E : texte enrichi sur la sélection (aussi par le menu « / »).
              key: 'Mod-Shift-e',
              run: (v) => {
                const a = actionsCourantes()
                if (!a.texteRiche) return false
                const s = v.state.selection.main
                a.texteRiche(v, s.from, s.to)
                return true
              },
            },
            ...closeBracketsKeymap,
            ...completionKeymap,
            ...searchKeymap,
            ...historyKeymap,
            indentWithTab,
            ...defaultKeymap,
          ]),
          langue.of(extensionsLangue()),
          themeEditeur,
          EditorView.contentAttributes.of({
            'aria-label': etiquette,
            spellcheck: 'true',
            autocapitalize: 'sentences',
            autocorrect: 'on',
          }),
          EditorView.updateListener.of((u) => {
            // Texte relu sur le disque : déjà enregistré, ce n'est pas une frappe.
            if (u.docChanged && !u.transactions.every((tr) => !tr.docChanged || tr.annotation(rechargementDisque)))
              rappels.current.onModifie(u.state.doc.toString())
            if ((u.selectionSet || u.docChanged) && rappels.current.onPosition) rappels.current.onPosition(lirePosition(u.view))
          }),
          EditorView.domEventHandlers({
            mousedown: (e, view) => {
              const cible = e.target
              if (cible instanceof HTMLInputElement && cible.classList.contains('cm-case')) {
                const pos = view.posAtDOM(cible)
                const chg = basculerCase(view.state, pos)
                if (chg) view.dispatch({ changes: chg, userEvent: 'input' })
                e.preventDefault()
                return true
              }
              if (e.button === 1) {
                // Clic molette sur un lien : nouvel onglet (et pas de collage de la sélection).
                const pos = view.posAtCoords({ x: e.clientX, y: e.clientY })
                const lien = pos === null ? null : lienEn(view, pos)
                if (lien) {
                  e.preventDefault()
                  actionsCourantes().ouvrirLien(lien, true)
                  return true
                }
              }
              if (e.button === 0 && (e.ctrlKey || e.metaKey)) {
                const pos = view.posAtCoords({ x: e.clientX, y: e.clientY })
                const lien = pos === null ? null : lienEn(view, pos)
                if (lien) {
                  e.preventDefault()
                  actionsCourantes().ouvrirLien(lien)
                  return true
                }
              }
              return false
            },
            touchstart: (e, view) => {
              const t = e.touches[0]
              if (e.touches.length !== 1 || !t) return false
              annulerAppui()
              departAppui = { x: t.clientX, y: t.clientY }
              const { clientX: x, clientY: y } = t
              minuteurAppui = setTimeout(() => {
                minuteurAppui = null
                const pos = view.posAtCoords({ x, y })
                const lien = pos === null ? null : lienEn(view, pos)
                if (lien) actionsCourantes().ouvrirLien(lien)
              }, APPUI_LONG_MS)
              return false
            },
            touchmove: (e) => {
              const t = e.touches[0]
              if (departAppui && t && Math.hypot(t.clientX - departAppui.x, t.clientY - departAppui.y) > 10) annulerAppui()
              return false
            },
            touchend: () => {
              annulerAppui()
              return false
            },
            touchcancel: () => {
              annulerAppui()
              return false
            },
            scroll: (_e, view) => {
              rappels.current.onPosition?.(lirePosition(view))
              return false
            },
            paste: (e, view) => {
              const donnees = e.clipboardData
              const fichiers = Array.from(donnees?.files ?? [])
              if (!collerCommeFichiers(donnees?.getData('text/plain') ?? '', fichiers)) return false
              e.preventDefault()
              envoyer(view, fichiers, view.state.selection.main.head)
              return true
            },
            dragover: (e) => {
              // Nécessaire pour que le navigateur autorise le dépôt de fichiers.
              if (e.dataTransfer?.types.includes('Files')) e.preventDefault()
              return false
            },
            drop: (e, view) => {
              const fichiers = Array.from(e.dataTransfer?.files ?? [])
              if (fichiers.length === 0) return false
              e.preventDefault()
              envoyer(view, fichiers, view.posAtCoords({ x: e.clientX, y: e.clientY }) ?? view.state.selection.main.head)
              return true
            },
          }),
        ],
      }),
    })
    if (controle) {
      controle.current = {
        allerALigne: (n) => {
          const l = vue.state.doc.line(Math.min(Math.max(1, n), vue.state.doc.lines))
          vue.dispatch({ selection: { anchor: l.from }, effects: EditorView.scrollIntoView(l.from, { y: 'start', yMargin: 24 }) })
          vue.focus()
        },
        position: () => lirePosition(vue),
        texte: () => vue.state.doc.toString(),
        remplacer: (texte) => {
          const chg = differenceMinimale(vue.state.doc.toString(), texte)
          if (!chg) return
          vue.dispatch({
            changes: chg,
            annotations: [rechargementDisque.of(true), Transaction.addToHistory.of(false)],
          })
        },
        compositionEnCours: () => vue.composing || vue.compositionStarted,
        vue,
      }
    }
    if (positionInitiale) {
      // Retour à la position précédente (bornée au texte actuel, qui a pu changer).
      const max = vue.state.doc.length
      const borne = (n: number) => Math.min(Math.max(0, n), max)
      const haut = borne(positionInitiale.haut)
      vue.dispatch({
        selection: { anchor: borne(positionInitiale.anchor), head: borne(positionInitiale.head) },
        effects: EditorView.scrollIntoView(haut, { y: 'start', yMargin: 0 }),
      })
      // Les images (photos, dessins) se chargent après : leur hauteur change et l'éditeur
      // garderait à l'écran la ligne qui les suit (on se retrouvait en bas de la note).
      // Tant que la personne n'a pas touché à l'éditeur, on revient à la ligne mémorisée.
      if (haut > 0) {
        const fin = Date.now() + 4000
        let replace: number | null = null
        const surTaille = () => {
          if (detruit || Date.now() > fin) return
          if (replace !== null) cancelAnimationFrame(replace)
          replace = requestAnimationFrame(() => {
            replace = null
            if (!detruit) vue.dispatch({ effects: EditorView.scrollIntoView(haut, { y: 'start', yMargin: 0 }) })
          })
        }
        const observateur = typeof ResizeObserver === 'undefined' ? null : new ResizeObserver(surTaille)
        observateur?.observe(vue.contentDOM)
        const gestes = ['wheel', 'touchstart', 'keydown', 'mousedown'] as const
        const arreter = () => {
          observateur?.disconnect()
          for (const ev of gestes) ombre.removeEventListener(ev, arreter, true)
        }
        for (const ev of gestes) ombre.addEventListener(ev, arreter, true)
        setTimeout(arreter, 4000)
      }
    }
    if (focusInitial) {
      // Nouvelle note (éventuellement créée d'un modèle) : curseur à la fin du
      // texte, pour ne pas écrire devant le titre du modèle.
      // Jamais au détriment d'un champ où l'on écrit ailleurs (autre panneau, recherche…).
      if (peutPrendreFocus(vue.contentDOM)) {
        if (!positionInitiale) vue.dispatch({ selection: { anchor: vue.state.doc.length }, scrollIntoView: true })
        vue.focus()
      }
    }
    bascule.current = (src) => vue.dispatch({ effects: apercu.reconfigure(extensionsApercu(src)) })
    // Changement de langue à chaud : textes de l'éditeur mis à jour sans le recréer.
    const desabonner = surChangementLangue(() => vue.dispatch({ effects: langue.reconfigure(extensionsLangue()) }))
    return () => {
      desabonner()
      bascule.current = null
      detruit = true
      if (controle) controle.current = null
      annulerAppui()
      vue.destroy()
      services?.liberer()
    }
    // L'éditeur est créé une seule fois par note (la clé du composant change avec la note).
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  // Mode source changé : seules les décorations changent (aucune transaction de texte).
  const sourceAppliquee = useRef(source)
  useEffect(() => {
    if (sourceAppliquee.current === source) return
    sourceAppliquee.current = source
    bascule.current?.(source)
  }, [source])

  return <div className="editeur-cm" ref={hote} />
}

export { COMMANDES }
