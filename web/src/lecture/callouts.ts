// Encadrés façon Obsidian (« callouts ») : une citation dont la première ligne
// est « [!type] Titre » devient un encadré coloré avec icône et titre.
//
//   > [!warning] Attention
//   > Contenu…
//
// « [!type]- » : replié (<details>), « [!type]+ » : déplié mais repliable.
// Les encadrés peuvent être imbriqués (citation dans la citation).
//
// Sécurité : le type écrit dans la note n'est JAMAIS recopié dans le HTML ; il
// est ramené à l'un des types connus ci-dessous (type inconnu → « note »), qui
// seul sert à construire la classe. Le titre est du Markdown en ligne ordinaire
// (même rendu et même assainissement que le reste de la note).

import type MarkdownIt from 'markdown-it'
import type { StateCore, Token } from 'markdown-it'
import { t as trad, type Cle } from '../i18n'

/** Types d'encadrés reconnus (forme canonique). */
export const TYPES_CALLOUT = [
  'note',
  'abstract',
  'info',
  'todo',
  'tip',
  'success',
  'question',
  'warning',
  'failure',
  'danger',
  'bug',
  'example',
  'quote',
] as const

export type TypeCallout = (typeof TYPES_CALLOUT)[number]

/** Alias acceptés (comme Obsidian), vers la forme canonique. */
const ALIAS: Readonly<Record<string, TypeCallout>> = {
  note: 'note',
  abstract: 'abstract',
  summary: 'abstract',
  tldr: 'abstract',
  info: 'info',
  todo: 'todo',
  tip: 'tip',
  hint: 'tip',
  important: 'tip',
  success: 'success',
  check: 'success',
  done: 'success',
  question: 'question',
  help: 'question',
  faq: 'question',
  warning: 'warning',
  caution: 'warning',
  attention: 'warning',
  failure: 'failure',
  fail: 'failure',
  missing: 'failure',
  danger: 'danger',
  error: 'danger',
  bug: 'bug',
  example: 'example',
  quote: 'quote',
  cite: 'quote',
}

/** Titres par défaut (traduits) quand la note n'en donne pas. */
const TITRES: Readonly<Record<TypeCallout, Cle>> = {
  note: 'callout.note',
  abstract: 'callout.abstract',
  info: 'callout.info',
  todo: 'callout.todo',
  tip: 'callout.tip',
  success: 'callout.success',
  question: 'callout.question',
  warning: 'callout.warning',
  failure: 'callout.failure',
  danger: 'callout.danger',
  bug: 'callout.bug',
  example: 'callout.example',
  quote: 'callout.quote',
}

/** Forme canonique d'un type écrit dans une note (inconnu → « note »). */
export function typeCallout(brut: string): TypeCallout {
  const cle = brut.trim().toLowerCase()
  return Object.prototype.hasOwnProperty.call(ALIAS, cle) ? ALIAS[cle]! : 'note'
}

/** Titre par défaut (traduit) d'un type. */
export const titreCallout = (type: TypeCallout) => trad(TITRES[type])

export interface EnteteCallout {
  type: TypeCallout
  /** '' : non repliable ; '-' : replié ; '+' : déplié (repliable). */
  repli: '' | '-' | '+'
  /** Titre écrit (peut être vide). */
  titre: string
}

/** Première ligne d'un encadré, sans le « > » : « [!type]± Titre ». */
const ENTETE = /^\[!([\p{L}\p{N}_-]{1,64})\]([+-]?)(?:[ \t]+(.*))?$/u

/** Analyse la première ligne d'une citation (sans « > ») ; null si ce n'est pas un encadré. */
export function lireEnteteCallout(ligne: string): EnteteCallout | null {
  const m = ENTETE.exec(ligne.trim())
  if (!m) return null
  return { type: typeCallout(m[1] ?? ''), repli: (m[2] ?? '') as EnteteCallout['repli'], titre: (m[3] ?? '').trim() }
}

const echapper = (s: string) => s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;')

/** Règle « core » : transforme les citations-encadrés avant l'analyse en ligne. */
function regleCallouts(state: StateCore) {
  const jetons = state.tokens
  for (let i = 0; i < jetons.length; i++) {
    const ouvre = jetons[i]!
    if (ouvre.type !== 'blockquote_open') continue
    const para = jetons[i + 1]
    const enLigne = jetons[i + 2]
    if (para?.type !== 'paragraph_open' || enLigne?.type !== 'inline') continue
    const contenu = enLigne.content
    const nl = contenu.indexOf('\n')
    const entete = lireEnteteCallout(nl < 0 ? contenu : contenu.slice(0, nl))
    if (!entete) continue
    // Fermeture correspondante (même niveau d'imbrication).
    let j = i + 1
    while (j < jetons.length && !(jetons[j]!.type === 'blockquote_close' && jetons[j]!.level === ouvre.level)) j++
    if (j >= jetons.length) continue
    const meta = { type: entete.type, repli: entete.repli }
    ouvre.type = 'callout_open'
    ouvre.tag = entete.repli ? 'details' : 'div'
    ouvre.meta = meta
    jetons[j]!.type = 'callout_close'
    jetons[j]!.tag = ouvre.tag
    jetons[j]!.meta = meta

    const titreOuvre = new state.Token('callout_titre_open', '', 1)
    titreOuvre.meta = meta
    const titre = new state.Token('inline', '', 0)
    titre.content = entete.titre !== '' ? entete.titre : titreCallout(entete.type)
    titre.children = []
    titre.map = enLigne.map
    titre.level = ouvre.level + 1
    const titreFerme = new state.Token('callout_titre_close', '', -1)
    titreFerme.meta = meta

    if (nl < 0) {
      // Le paragraphe ne contenait que l'en-tête : il disparaît.
      jetons.splice(i + 1, 3, titreOuvre, titre, titreFerme)
    } else {
      enLigne.content = contenu.slice(nl + 1)
      jetons.splice(i + 1, 0, titreOuvre, titre, titreFerme)
    }
  }
}

/** Greffon markdown-it des encadrés (sans dépendance). */
export function greffonCallouts(md: InstanceType<typeof MarkdownIt>) {
  md.core.ruler.before('inline', 'callouts', regleCallouts)
  const r = md.renderer.rules
  const lireMeta = (j: Token) => j.meta as { type: TypeCallout; repli: EnteteCallout['repli'] }
  r.callout_open = (t, i) => {
    const { type, repli } = lireMeta(t[i]!)
    // Le type vient d'une liste fermée : jamais du texte de la note.
    const classe = `callout callout-${echapper(typeCallout(type))}${repli ? ' callout-repliable' : ''}`
    if (repli) return `<details class="${classe}"${repli === '+' ? ' open' : ''}>\n`
    return `<div class="${classe}">\n`
  }
  r.callout_titre_open = (t, i) => {
    const { repli } = lireMeta(t[i]!)
    const balise = repli ? 'summary' : 'div'
    return `<${balise} class="callout-titre"><span class="callout-icone" aria-hidden="true"></span><span class="callout-titre-texte">`
  }
  r.callout_titre_close = (t, i) => {
    const { repli } = lireMeta(t[i]!)
    return `</span></${repli ? 'summary' : 'div'}>\n<div class="callout-contenu">`
  }
  r.callout_close = (t, i) => {
    const { repli } = lireMeta(t[i]!)
    return `</div></${repli ? 'details' : 'div'}>\n`
  }
}
