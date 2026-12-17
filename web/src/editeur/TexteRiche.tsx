// Mini-éditeur de texte enrichi (« comme un petit traitement de texte ») : une
// zone d'édition visuelle (contenteditable fait maison) avec une barre d'outils,
// dont le contenu est converti en Markdown propre à l'insertion (htmlVersMarkdown).
// Aucune dépendance : mises en forme simples par document.execCommand (sans style
// en ligne, compatible avec la CSP), le reste par manipulation directe du DOM.

import { useEffect, useRef, useState, type KeyboardEvent as ReactKeyboardEvent } from 'react'
import { Dialogue } from '../Dialogue'
import { BoutonIcone, type NomIcone } from '../icones'
import { useT, type Cle } from '../i18n'
import { htmlVersMarkdown, nettoyerHtmlColle } from './htmlVersMarkdown'

interface Props {
  /** Contenu de départ (HTML déjà nettoyé), vide si rien n'était sélectionné. */
  htmlInitial: string
  /** Texte sélectionné dans la note : « Remplacer » au lieu d'« Insérer ». */
  remplace: boolean
  /** `inchange` : rien n'a été modifié dans la fenêtre (le fichier ne doit pas changer). */
  onInserer: (markdown: string, inchange: boolean) => void
  onFermer: () => void
}

type Action =
  | 'gras'
  | 'italique'
  | 'barre'
  | 'surligneur'
  | 'code'
  | 'titre1'
  | 'titre2'
  | 'titre3'
  | 'puces'
  | 'numeros'
  | 'cases'
  | 'citation'
  | 'lien'
  | 'gomme'

const OUTILS: readonly { action: Action; libelle: Cle; raccourci?: string }[] = [
  { action: 'gras', libelle: 'riche.gras', raccourci: 'Ctrl+B' },
  { action: 'italique', libelle: 'riche.italique', raccourci: 'Ctrl+I' },
  { action: 'barre', libelle: 'riche.barre' },
  { action: 'surligneur', libelle: 'riche.surligne' },
  { action: 'code', libelle: 'riche.code' },
  { action: 'titre1', libelle: 'riche.titre1' },
  { action: 'titre2', libelle: 'riche.titre2' },
  { action: 'titre3', libelle: 'riche.titre3' },
  { action: 'puces', libelle: 'riche.puces' },
  { action: 'numeros', libelle: 'riche.numeros' },
  { action: 'cases', libelle: 'riche.cases' },
  { action: 'citation', libelle: 'riche.citation' },
  { action: 'lien', libelle: 'riche.lien', raccourci: 'Ctrl+K' },
  { action: 'gomme', libelle: 'riche.effacer' },
]

const ICONES: Record<Action, NomIcone> = {
  gras: 'gras',
  italique: 'italique',
  barre: 'barre',
  surligneur: 'surligneur',
  code: 'code',
  titre1: 'titre1',
  titre2: 'titre2',
  titre3: 'titre3',
  puces: 'puces',
  numeros: 'numeros',
  cases: 'cases',
  citation: 'citation',
  lien: 'lien',
  gomme: 'gomme',
}

const commande = (nom: string, valeur?: string) => {
  // execCommand est ancien mais partout présent ; sans style en ligne (CSP stricte).
  document.execCommand('styleWithCSS', false, 'false')
  document.execCommand(nom, false, valeur)
}

/** Élément (ou ancêtre) de la sélection correspondant à `selecteur`, dans `zone`. */
function ancetre(zone: HTMLElement, noeud: Node | null, selecteur: string): HTMLElement | null {
  const el = noeud instanceof Element ? noeud : noeud?.parentElement ?? null
  const trouve = el?.closest<HTMLElement>(selecteur) ?? null
  return trouve && zone.contains(trouve) ? trouve : null
}

/** Entoure la sélection d'une balise en ligne (surligné, code) ; la retire si elle y est déjà. */
function basculerEnLigne(zone: HTMLElement, balise: 'mark' | 'code') {
  const sel = window.getSelection()
  if (!sel || sel.rangeCount === 0) return
  const r = sel.getRangeAt(0)
  if (!zone.contains(r.commonAncestorContainer)) return
  const deja = ancetre(zone, r.commonAncestorContainer, balise)
  if (deja) {
    deja.replaceWith(...Array.from(deja.childNodes))
    return
  }
  if (r.collapsed) return
  const el = document.createElement(balise)
  el.appendChild(r.extractContents())
  // Pas d'imbrication identique (ex. <code> dans <code>).
  for (const x of Array.from(el.querySelectorAll(balise))) x.replaceWith(...Array.from(x.childNodes))
  r.insertNode(el)
  sel.removeAllRanges()
  const n = document.createRange()
  n.selectNodeContents(el)
  sel.addRange(n)
}

/** Bloc (titre, citation) : bascule entre ce bloc et un paragraphe. */
function basculerBloc(zone: HTMLElement, balise: 'h1' | 'h2' | 'h3' | 'blockquote') {
  const sel = window.getSelection()
  const deja = sel && sel.rangeCount > 0 ? ancetre(zone, sel.anchorNode, balise) : null
  commande('formatBlock', deja ? 'p' : balise)
}

/** Élément de liste au curseur (après une commande, la sélection peut rester sur la zone elle-même). */
function liAuCurseur(zone: HTMLElement, sel: Selection): HTMLElement | null {
  const n = sel.anchorNode
  const li = ancetre(zone, n, 'li')
  if (li || !n) return li
  const enfant = n.childNodes[sel.anchorOffset] ?? n.childNodes[sel.anchorOffset - 1]
  if (!(enfant instanceof HTMLElement) || !zone.contains(enfant)) return null
  if (enfant.matches('li')) return enfant
  const items = enfant.querySelectorAll<HTMLElement>('li')
  return items[items.length - 1] ?? null
}

/** Cases à cocher : liste à puces dont chaque élément commence par une case. */
function basculerCases(zone: HTMLElement) {
  const sel = window.getSelection()
  if (!sel || sel.rangeCount === 0) return
  if (!ancetre(zone, sel.anchorNode, 'ul')) commande('insertUnorderedList')
  if (sel.rangeCount === 0) return
  const r = sel.getRangeAt(0)
  const courant = liAuCurseur(zone, sel)
  const elements = Array.from(zone.querySelectorAll<HTMLElement>('li')).filter((li) => !r.collapsed && r.intersectsNode(li))
  if (courant && !elements.includes(courant)) elements.push(courant)
  const toutesCases = elements.length > 0 && elements.every((li) => li.firstElementChild?.classList.contains('case-tache'))
  for (const li of elements) {
    const c = li.firstElementChild
    if (toutesCases) {
      if (c?.classList.contains('case-tache')) c.remove()
    } else if (!c?.classList.contains('case-tache')) {
      li.prepend(nouvelleCase())
    }
  }
  // Curseur après la case de l'élément courant (sinon la saisie irait devant elle).
  const caseCourante = courant?.firstElementChild
  if (!toutesCases && r.collapsed && caseCourante?.classList.contains('case-tache')) {
    const n = document.createRange()
    n.setStartAfter(caseCourante)
    n.collapse(true)
    sel.removeAllRanges()
    sel.addRange(n)
  }
}

function nouvelleCase(): HTMLSpanElement {
  const s = document.createElement('span')
  s.className = 'case-tache'
  s.contentEditable = 'false'
  return s
}

/** Cases rendues non modifiables au clavier (le clic les coche). */
function preparerCases(zone: HTMLElement) {
  for (const c of Array.from(zone.querySelectorAll<HTMLElement>('.case-tache'))) {
    c.contentEditable = 'false'
    c.removeAttribute('role')
    c.removeAttribute('tabindex')
  }
}

/** Adresse saisie → lien web, e-mail, ou lien vers une note (sans « schéma »). */
function creerLien(plage: Range, adresse: string) {
  const a = adresse.trim()
  if (a === '') return
  const sel = window.getSelection()
  if (!sel) return
  sel.removeAllRanges()
  sel.addRange(plage)
  const web = /^(?:https?:\/\/|mailto:)/i.test(a)
  const interne = !web && !/^[a-z][a-z0-9+.-]*:/i.test(a)
  if (!web && !interne) return // javascript:, data:… : refusé
  const lien = document.createElement('a')
  if (web) lien.href = a
  else {
    lien.className = 'lien-interne'
    lien.dataset.cible = a
  }
  if (plage.collapsed) lien.textContent = a
  else lien.appendChild(plage.extractContents())
  plage.insertNode(lien)
  // Une case à cocher sélectionnée avec le texte reste devant le lien.
  for (const c of Array.from(lien.querySelectorAll('.case-tache'))) lien.before(c)
  const n = document.createRange()
  n.setStartAfter(lien)
  sel.removeAllRanges()
  sel.addRange(n)
}

/** Fenêtre « Texte enrichi » : édition visuelle, puis insertion en Markdown dans la note. */
export function TexteRiche({ htmlInitial, remplace, onInserer, onFermer }: Props) {
  const t = useT()
  const zone = useRef<HTMLDivElement>(null)
  // Saisie d'un lien : plage mémorisée (le champ prend le focus) et adresse.
  const [lien, setLien] = useState<{ plage: Range; adresse: string } | null>(null)
  const champLien = useRef<HTMLInputElement>(null)
  /** Contenu de départ, tel qu'affiché : sert à savoir si l'utilisateur a changé quelque chose. */
  const depart = useRef('')

  useEffect(() => {
    const z = zone.current
    if (!z) return
    z.innerHTML = htmlInitial
    preparerCases(z)
    depart.current = z.innerHTML
    z.focus()
    const sel = window.getSelection()
    if (sel) {
      const r = document.createRange()
      r.selectNodeContents(z)
      r.collapse(false)
      sel.removeAllRanges()
      sel.addRange(r)
    }
  }, [htmlInitial])

  useEffect(() => {
    if (lien) champLien.current?.focus()
  }, [lien !== null]) // eslint-disable-line react-hooks/exhaustive-deps

  const executer = (a: Action) => {
    const z = zone.current
    if (!z) return
    if (a !== 'lien') z.focus()
    switch (a) {
      case 'gras':
        return commande('bold')
      case 'italique':
        return commande('italic')
      case 'barre':
        return commande('strikeThrough')
      case 'surligneur':
        return basculerEnLigne(z, 'mark')
      case 'code':
        return basculerEnLigne(z, 'code')
      case 'titre1':
        return basculerBloc(z, 'h1')
      case 'titre2':
        return basculerBloc(z, 'h2')
      case 'titre3':
        return basculerBloc(z, 'h3')
      case 'citation':
        return basculerBloc(z, 'blockquote')
      case 'puces':
        return commande('insertUnorderedList')
      case 'numeros':
        return commande('insertOrderedList')
      case 'cases':
        return basculerCases(z)
      case 'gomme': {
        commande('removeFormat')
        commande('unlink')
        const sel = window.getSelection()
        const r = sel && sel.rangeCount > 0 ? sel.getRangeAt(0) : null
        // Surligné et code (hors de removeFormat), puis bloc ramené à un paragraphe.
        for (const el of Array.from(z.querySelectorAll('mark, code'))) {
          if (r && r.intersectsNode(el)) el.replaceWith(...Array.from(el.childNodes))
        }
        if (sel && ancetre(z, sel.anchorNode, 'h1, h2, h3, blockquote')) commande('formatBlock', 'p')
        return
      }
      case 'lien': {
        const sel = window.getSelection()
        if (!sel || sel.rangeCount === 0 || !z.contains(sel.anchorNode)) {
          z.focus()
        }
        const s2 = window.getSelection()
        if (!s2 || s2.rangeCount === 0) return
        const existant = ancetre(z, s2.anchorNode, 'a')
        setLien({
          plage: s2.getRangeAt(0).cloneRange(),
          adresse: existant?.getAttribute('href') ?? existant?.dataset.cible ?? '',
        })
        return
      }
    }
  }

  const validerLien = () => {
    const z = zone.current
    if (!z || !lien) return
    const { plage, adresse } = lien
    setLien(null)
    z.focus()
    const existant = ancetre(z, plage.commonAncestorContainer, 'a')
    if (existant) existant.replaceWith(...Array.from(existant.childNodes))
    creerLien(plage, adresse)
  }

  const surTouche = (e: ReactKeyboardEvent<HTMLDivElement>) => {
    const mod = e.ctrlKey || e.metaKey
    if (!mod || e.altKey) return
    const k = e.key.toLowerCase()
    const a: Action | null = k === 'b' ? 'gras' : k === 'i' ? 'italique' : k === 'k' ? 'lien' : null
    if (!a || e.shiftKey) return
    e.preventDefault()
    executer(a)
  }

  const inserer = () => {
    const z = zone.current
    if (!z) return
    onInserer(htmlVersMarkdown(z), z.innerHTML === depart.current)
  }

  return (
    <Dialogue
      titre={t('riche.titre')}
      classe="large texte-riche"
      onFermer={onFermer}
      actions={
        <>
          <button type="button" className="secondaire" onClick={onFermer}>
            {t('commun.annuler')}
          </button>
          <button type="button" className="principal" onClick={inserer}>
            {remplace ? t('riche.remplacer') : t('riche.inserer')}
          </button>
        </>
      }
    >
      <div className="barre-riche" role="toolbar" aria-label={t('riche.miseEnForme')}>
        {OUTILS.map((o) => (
          <BoutonIcone
            key={o.action}
            icone={ICONES[o.action]}
            libelle={o.raccourci ? `${t(o.libelle)} (${o.raccourci})` : t(o.libelle)}
            // Le bouton ne prend pas le focus : la sélection reste dans la zone d'édition.
            onMouseDown={(e) => e.preventDefault()}
            onClick={() => executer(o.action)}
          />
        ))}
      </div>
      {lien && (
        <form
          className="saisie-lien"
          onSubmit={(e) => {
            e.preventDefault()
            validerLien()
          }}
        >
          <label className="champ">
            {t('riche.adresseLien')}
            <input
              ref={champLien}
              value={lien.adresse}
              placeholder="https://…"
              autoComplete="off"
              spellCheck={false}
              onChange={(e) => setLien({ ...lien, adresse: e.target.value })}
              onKeyDown={(e) => {
                if (e.key === 'Escape') {
                  e.preventDefault()
                  e.stopPropagation()
                  setLien(null)
                  zone.current?.focus()
                }
              }}
            />
          </label>
          <div className="actions-lien">
            <button type="button" className="secondaire" onClick={() => setLien(null)}>
              {t('commun.annuler')}
            </button>
            <button type="submit" className="secondaire">
              {t('riche.appliquerLien')}
            </button>
          </div>
          <p className="discret">{t('riche.aideLien')}</p>
        </form>
      )}
      <div
        ref={zone}
        className="zone-riche contenu-lecture"
        contentEditable
        suppressContentEditableWarning
        role="textbox"
        aria-multiline="true"
        aria-label={t('riche.zone')}
        data-placeholder={t('riche.placeholder')}
        spellCheck
        onKeyDown={surTouche}
        onInput={(e) => {
          // Liste de cases : le nouvel élément (Entrée) commence aussi par une case.
          const z = zone.current
          if (!z || (e.nativeEvent as InputEvent).inputType !== 'insertParagraph') return
          const sel = window.getSelection()
          const li = sel ? liAuCurseur(z, sel) : null
          const avant = li?.previousElementSibling
          if (!li || !avant?.firstElementChild?.classList.contains('case-tache')) return
          if (li.firstElementChild?.classList.contains('case-tache')) return
          const c = nouvelleCase()
          li.prepend(c)
          const r = document.createRange()
          r.setStartAfter(c)
          r.collapse(true)
          sel!.removeAllRanges()
          sel!.addRange(r)
        }}
        onClick={(e) => {
          // Clic sur une case : cochée / décochée.
          const c = e.target instanceof Element ? e.target.closest('.case-tache') : null
          if (c && zone.current?.contains(c)) {
            c.classList.toggle('cochee')
            e.preventDefault()
          }
        }}
        onPaste={(e) => {
          // Collage (Word, Google Docs, page web) : HTML nettoyé, jamais de style ni de script.
          const html = e.clipboardData.getData('text/html')
          const texte = e.clipboardData.getData('text/plain')
          if (!html && !texte) return
          e.preventDefault()
          const sel = window.getSelection()
          if (!sel || sel.rangeCount === 0) return
          const r = sel.getRangeAt(0)
          r.deleteContents()
          let fragment: DocumentFragment
          if (html) {
            const modele = document.createElement('template')
            modele.innerHTML = nettoyerHtmlColle(html)
            fragment = modele.content
          } else {
            fragment = document.createDocumentFragment()
            texte.split(/\r?\n/).forEach((ligne, i) => {
              if (i > 0) fragment.appendChild(document.createElement('br'))
              fragment.appendChild(document.createTextNode(ligne))
            })
          }
          const dernier = fragment.lastChild
          r.insertNode(fragment)
          if (zone.current) preparerCases(zone.current)
          if (dernier) {
            const n = document.createRange()
            n.setStartAfter(dernier)
            sel.removeAllRanges()
            sel.addRange(n)
          }
        }}
        onDrop={(e) => {
          // Pas de dépôt de fichiers ou de HTML brut dans la zone.
          e.preventDefault()
        }}
      />
    </Dialogue>
  )
}
