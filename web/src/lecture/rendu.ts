// Rendu Markdown de la vue lecture (markdown-it, HTML brut désactivé).
//
// Sécurité :
// - `html: false` : tout HTML écrit dans une note est affiché comme du texte ;
// - seuls les liens http(s)/mailto et les chemins relatifs sont acceptés ;
//   `javascript:`, `data:`, `vbscript:`… restent du texte ;
// - le HTML produit ici (greffons compris) n'est fait que de balises connues
//   dont les attributs sont échappés ; il repasse ensuite par DOMPurify (assainir.ts).
//
// Les cibles des liens et intégrations sont d'abord collectées (premier rendu),
// résolues par lot par le serveur, puis le texte est rendu avec ces résolutions.

import MarkdownIt from 'markdown-it'
import type { StateBlock, StateCore, StateInline, Token } from 'markdown-it'
import { versAncre } from '../chemins'
import { t as trad } from '../i18n'
import { greffonCallouts } from './callouts'
import { MARQUE_COMMENTAIRE, masquerCommentaires } from '../commentaires'
import { aUnSchema, decouperLien, estLienExterne, genreIntegration, largeurDemandee, nomAffiche } from '../liens'

export type Resolutions = ReadonlyMap<string, string | null>

export interface OptionsRendu {
  /**
   * Ajoute la ligne source (1 = première ligne du texte complet, frontmatter compris)
   * aux cases à cocher (qui deviennent cliquables) et aux titres.
   */
  lignesSource?: boolean
  /**
   * Page publique (note partagée) : les liens vers d'autres notes sont du simple
   * texte, les étiquettes ne sont pas actives.
   */
  public?: boolean
}

interface EnvRendu {
  [cle: string | symbol]: unknown
  resolutions: Resolutions
  cibles: Set<string>
  notes: Map<string, string>
  ordreNotes: string[]
  options: OptionsRendu
  /** Lignes retirées (frontmatter) avant le texte passé à markdown-it. */
  decalage: number
  /** Lignes du texte passé à markdown-it (calculées à la demande). */
  lignes: string[] | null
  /** Pour chaque lien Markdown ouvert : vrai s'il a été rendu en simple texte (page publique). */
  pileLiens: boolean[]
}

/** Élément de liste avec case à cocher (même motif que le serveur). */
export const LIGNE_CASE = /^\s*(?:[-*+]|\d+[.)])\s+\[( |x|X)\]/

const echapper = (s: string) =>
  s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;').replace(/'/g, '&#39;')

// --- Frontmatter ---------------------------------------------------------------------

export interface Frontmatter {
  /** Paires clé → valeur(s) ; null si le bloc n'a pas pu être lu simplement. */
  proprietes: [string, string[]][] | null
  brut: string
}

/** Sépare le frontmatter YAML (en tout début de note) du corps. */
export function separerFrontmatter(texte: string): {
  frontmatter: Frontmatter | null
  corps: string
  /** Lignes retirées avant le corps : la ligne N du corps est la ligne N + lignesRetirees du texte. */
  lignesRetirees: number
} {
  const t = texte.replace(/^\uFEFF/, '')
  const nbLignes = (s: string) => s.split('\n').length - 1
  const m = /^---[ \t]*\r?\n([\s\S]*?)\r?\n(?:---|\.\.\.)[ \t]*(?:\r?\n|$)/.exec(t)
  if (!m) {
    // Frontmatter vide : « ---\n---\n ».
    const vide = /^---[ \t]*\r?\n---[ \t]*(?:\r?\n|$)/.exec(t)
    if (vide) {
      return { frontmatter: { proprietes: [], brut: '' }, corps: t.slice(vide[0].length), lignesRetirees: nbLignes(vide[0]) }
    }
    return { frontmatter: null, corps: t, lignesRetirees: 0 }
  }
  const brut = m[1] ?? ''
  return {
    frontmatter: { proprietes: lireProprietes(brut), brut },
    corps: t.slice(m[0].length),
    lignesRetirees: nbLignes(m[0]),
  }
}

/** Lecture simple de YAML « clé: valeur » et listes « - élément » (sinon null). */
function lireProprietes(brut: string): [string, string[]][] | null {
  const res: [string, string[]][] = []
  const sansGuillemets = (v: string) => v.trim().replace(/^(['"])(.*)\1$/, '$2')
  for (const ligne of brut.split(/\r?\n/)) {
    if (ligne.trim() === '' || ligne.trim().startsWith('#')) continue
    const cle = /^([^\s:#][^:]*):(?:\s+(.*)|\s*)$/.exec(ligne)
    if (cle) {
      const valeur = (cle[2] ?? '').trim()
      let valeurs: string[] = []
      if (valeur.startsWith('[') && valeur.endsWith(']')) {
        valeurs = valeur
          .slice(1, -1)
          .split(',')
          .map(sansGuillemets)
          .filter((v) => v !== '')
      } else if (valeur !== '') {
        valeurs = [sansGuillemets(valeur)]
      }
      res.push([(cle[1] ?? '').trim(), valeurs])
      continue
    }
    const element = /^\s+-\s+(.*)$/.exec(ligne) ?? /^-\s+(.*)$/.exec(ligne)
    const dernier = res[res.length - 1]
    if (element && dernier) {
      dernier[1].push(sansGuillemets(element[1] ?? ''))
      continue
    }
    return null
  }
  return res
}

function rendreFrontmatter(f: Frontmatter): string {
  if (f.proprietes === null) {
    return `<pre class="frontmatter-brut"><code>${echapper(f.brut)}</code></pre>\n`
  }
  if (f.proprietes.length === 0) return ''
  const lignes = f.proprietes
    .map(([c, v]) => `<tr><th scope="row">${echapper(c)}</th><td>${v.map(echapper).join(', ')}</td></tr>`)
    .join('')
  return `<table class="proprietes"><tbody>${lignes}</tbody></table>\n`
}

// --- Greffons markdown-it ----------------------------------------------------------------

const env = (state: { env: unknown }) => state.env as EnvRendu

// Longueur maximale examinée par les règles maison (temps linéaire garanti,
// même sur une note piégée de plusieurs Mo).
const PORTEE_LIEN = 1024
const PORTEE_SURLIGNAGE = 1024
const PORTEE_TAG = 256
const PORTEE_RENVOI = 256

/** Cherche « ]] » sur la même ligne, sans « [[ » intermédiaire (recherche bornée). */
function finLienWiki(src: string, debut: number, max: number): number {
  const limite = Math.min(max - 1, debut + PORTEE_LIEN)
  for (let i = debut; i < limite; i++) {
    const c = src.charCodeAt(i)
    if (c === 0x0a) return -1
    if (c === 0x5b /* [ */ && src.charCodeAt(i + 1) === 0x5b) return -1
    if (c === 0x5d /* ] */ && src.charCodeAt(i + 1) === 0x5d) return i
  }
  return -1
}

function regleWiki(state: StateInline, silent: boolean): boolean {
  const debut = state.pos
  const integration = state.src.charCodeAt(debut) === 0x21 /* ! */
  const ouvre = integration ? debut + 1 : debut
  if (state.src.charCodeAt(ouvre) !== 0x5b || state.src.charCodeAt(ouvre + 1) !== 0x5b) return false
  const fin = finLienWiki(state.src, ouvre + 2, state.posMax)
  if (fin < 0) return false
  const interieur = state.src.slice(ouvre + 2, fin)
  if (interieur.trim() === '') return false
  if (!silent) {
    const lien = decouperLien(interieur)
    const jeton = state.push(integration ? 'integration_wiki' : 'lien_wiki', '', 0)
    jeton.meta = { ...lien }
    jeton.content = interieur
    if (lien.cible !== '') env(state).cibles.add(lien.cible)
  }
  state.pos = fin + 2
  return true
}

function regleSurlignage(state: StateInline, silent: boolean): boolean {
  const debut = state.pos
  if (state.src.charCodeAt(debut) !== 0x3d || state.src.charCodeAt(debut + 1) !== 0x3d) return false
  if (state.src.charCodeAt(debut + 2) === 0x3d) return false
  const fenetre = state.src.slice(debut + 2, Math.min(state.posMax, debut + 2 + PORTEE_SURLIGNAGE))
  const rel = fenetre.indexOf('==')
  const fin = rel < 0 ? -1 : debut + 2 + rel
  if (fin < 0 || fin > state.posMax - 2 || fin === debut + 2) return false
  const interieur = state.src.slice(debut + 2, fin)
  if (/^\s|\s$/.test(interieur) || interieur.includes('\n\n')) return false
  if (!silent) {
    state.push('surligne_open', 'mark', 1)
    const ancienMax = state.posMax
    state.pos = debut + 2
    state.posMax = fin
    state.md.inline.tokenize(state)
    state.posMax = ancienMax
    state.push('surligne_close', 'mark', -1)
  }
  state.pos = fin + 2
  return true
}

const TAG = new RegExp(`#([\\p{L}\\p{N}_\\-/]{1,${PORTEE_TAG}})`, 'uy')

function regleTag(state: StateInline, silent: boolean): boolean {
  const debut = state.pos
  if (state.src.charCodeAt(debut) !== 0x23 /* # */) return false
  if (debut > 0 && !/\s/.test(state.src[debut - 1] ?? '')) return false
  // Expression « collante » appliquée en place (pas de copie du texte), bornée.
  TAG.lastIndex = debut
  const m = TAG.exec(state.src)
  if (!m || debut + m[0].length > state.posMax) return false
  const nom = m[1] ?? ''
  if (/^[\d/_-]+$/.test(nom)) return false // « #123 » n'est pas une étiquette.
  if (!silent) {
    const j = state.push('etiquette', '', 0)
    j.content = nom
  }
  state.pos = debut + m[0].length
  return true
}

function regleRenvoi(state: StateInline, silent: boolean): boolean {
  const debut = state.pos
  if (state.src.charCodeAt(debut) !== 0x5b || state.src.charCodeAt(debut + 1) !== 0x5e /* ^ */) return false
  const fenetre = state.src.slice(debut + 2, Math.min(state.posMax, debut + 2 + PORTEE_RENVOI))
  const rel = fenetre.indexOf(']')
  if (rel < 0) return false
  const fin = debut + 2 + rel
  const id = fenetre.slice(0, rel)
  if (!/^[^\s\][]+$/.test(id) || !env(state).notes.has(id)) return false
  if (!silent) {
    const e = env(state)
    if (!e.ordreNotes.includes(id)) e.ordreNotes.push(id)
    const j = state.push('renvoi', '', 0)
    j.content = id
  }
  state.pos = fin + 1
  return true
}

// --- Commentaires Obsidian « %% … %% » : masqués (lecture, impression, partage) ---
//
// Repérés AVANT l'analyse Markdown, par la définition commune à l'éditeur et
// au serveur (../commentaires.ts) : leur texte est remplacé par une marque
// invisible (une par ligne, « > » des citations conservés), retirée du HTML
// produit. Le moteur Markdown ne voit donc jamais le texte d'un commentaire.

const MARQUES = new RegExp(MARQUE_COMMENTAIRE, 'g')

/**
 * Paragraphes réduits à des marques de commentaire (commentaire seul sur ses
 * lignes) : retirés. Souligné par « --- », un tel paragraphe redevient le
 * séparateur qu'il serait sans le commentaire.
 */
function regleParagraphesCommentaires(state: StateCore) {
  const t = state.tokens
  const vide = (j: Token | undefined) =>
    j?.type === 'inline' && j.content.includes(MARQUE_COMMENTAIRE) && j.content.replace(MARQUES, '').trim() === ''
  for (let i = t.length - 3; i >= 0; i--) {
    const o = t[i]!
    if (!vide(t[i + 1])) continue
    if (o.type === 'paragraph_open' && t[i + 2]?.type === 'paragraph_close') t.splice(i, 3)
    else if (o.type === 'heading_open' && (o.markup === '-' || o.markup === '=') && t[i + 2]?.type === 'heading_close') {
      const hr = new state.Token('hr', 'hr', 0)
      hr.map = o.map
      hr.block = true
      t.splice(i, 3, ...(o.markup === '-' ? [hr] : []))
    }
  }
}

/** Définition de note de bas de page sur une ligne : « [^id]: texte ». */
function regleDefinitionNote(state: StateBlock, debut: number, _fin: number, silent: boolean): boolean {
  if (state.sCount[debut]! - state.blkIndent >= 4) return false
  const pos = state.bMarks[debut]! + state.tShift[debut]!
  const max = state.eMarks[debut]!
  const ligne = state.src.slice(pos, max)
  const m = /^\[\^([^\s\]]+)\]:\s?(.*)$/.exec(ligne)
  if (!m) return false
  if (silent) return true
  env(state).notes.set(m[1] ?? '', m[2] ?? '')
  state.line = debut + 1
  return true
}

/** Cases à cocher « - [ ] » / « - [x] » en début d'élément de liste. */
function regleCases(state: StateCore) {
  const t = state.tokens
  for (let i = 2; i < t.length; i++) {
    const jeton = t[i]!
    if (jeton.type !== 'inline' || t[i - 1]?.type !== 'paragraph_open' || t[i - 2]?.type !== 'list_item_open') continue
    const premier = jeton.children?.[0]
    if (!premier || premier.type !== 'text') continue
    const m = /^\[([ xX])\](?:\s|$)/.exec(premier.content)
    if (!m) continue
    premier.content = premier.content.slice(m[0].length)
    const caseJ = new state.Token('case_tache', '', 0)
    const e = env(state)
    let ligne: number | null = null
    const carte = t[i - 2]!.map
    if (e.options.lignesSource && carte && !state.inlineMode) {
      e.lignes ??= state.src.split('\n')
      // Seule une ligne de liste « - [ ] » directe est cochable (pas dans une citation, par ex.).
      if (LIGNE_CASE.test(e.lignes[carte[0]] ?? '')) ligne = e.decalage + carte[0] + 1
    }
    caseJ.meta = { cochee: m[1] !== ' ', ligne }
    jeton.children!.unshift(caseJ)
    t[i - 2]!.attrJoin('class', 'tache')
  }
}

/** Ligne source des titres (sommaire de la vue lecture). */
function regleLignesTitres(state: StateCore) {
  const e = env(state)
  if (!e.options.lignesSource || state.inlineMode) return
  for (const j of state.tokens) {
    if (j.type === 'heading_open' && j.map) j.attrSet('data-ligne', String(e.decalage + j.map[0] + 1))
  }
}

/**
 * Repères de lignes source sur les blocs (paragraphes, listes, citations,
 * tableaux, code…) : passage de la vue lecture à l'éditeur à la même position.
 */
function regleReperesLignes(state: StateCore) {
  const e = env(state)
  if (!e.options.lignesSource || state.inlineMode) return
  for (const j of state.tokens) {
    if (j.block && j.map && j.nesting !== -1 && j.type !== 'inline' && j.tag !== '') {
      j.attrSet('data-source-ligne', String(e.decalage + j.map[0] + 1))
    }
  }
}

/** Section « Notes » en fin de document, si des renvois ont été utilisés. */
function regleSectionNotes(state: StateCore) {
  const e = env(state)
  // renderInline (texte des notes) repasse par les règles : pas de section imbriquée.
  if (state.inlineMode || e.ordreNotes.length === 0) return
  const j = new state.Token('section_notes', '', 0)
  state.tokens.push(j)
}

// --- Rendu des jetons ------------------------------------------------------------------

function rendreLienInterne(cible: string, sousPartie: string, texte: string, e: EnvRendu): string {
  const attrsSous = sousPartie ? ` data-sous="${echapper(sousPartie)}"` : ''
  if (e.options.public && cible !== '') return `<span class="lien-texte">${echapper(texte)}</span>`
  if (cible === '') {
    return `<a class="lien-interne" role="link" tabindex="0" data-titre="${echapper(sousPartie)}">${echapper(texte)}</a>`
  }
  const chemin = e.resolutions.get(cible)
  if (chemin) {
    return `<a class="lien-interne" href="${echapper(versAncre(chemin))}" data-cible="${echapper(cible)}" data-chemin="${echapper(chemin)}"${attrsSous}>${echapper(texte)}</a>`
  }
  return `<a class="lien-interne absent" role="link" tabindex="0" data-cible="${echapper(cible)}"${attrsSous} title="${echapper(trad('lecture.noteIntrouvableCreer'))}">${echapper(texte)}</a>`
}

function rendreIntegration(cible: string, sousPartie: string, alias: string | null, e: EnvRendu): string {
  const chemin = e.resolutions.get(cible)
  if (!chemin && e.options.public) {
    // Page publique : seules les images et PDF sont disponibles.
    return `<span class="lien-texte">${echapper(alias ?? nomAffiche(cible))}</span>`
  }
  if (!chemin) {
    return `<span class="integration-absente">${echapper(trad('commun.introuvable', { cible: cible + (sousPartie ? '#' + sousPartie : '') }))}</span>`
  }
  const genre = genreIntegration(chemin)
  const largeur = largeurDemandee(alias)
  const legende = alias !== null && largeur === null ? alias : ''
  return (
    `<span class="integration integration-${genre}" data-chemin="${echapper(chemin)}" data-genre="${genre}"` +
    (sousPartie ? ` data-sous="${echapper(sousPartie)}"` : '') +
    (largeur ? ` data-largeur="${largeur}"` : '') +
    (legende ? ` data-legende="${echapper(legende)}"` : '') +
    `>${echapper(nomAffiche(chemin))}</span>`
  )
}

/** Cible d'un lien Markdown relatif ([t](Dossier/Note.md)), décodée, sans ancre. */
function cibleRelative(href: string): { cible: string; ancre: string } | null {
  if (aUnSchema(href) || href.startsWith('#')) return null
  const [chemin = '', ancre = ''] = href.split('#', 2)
  let cible = chemin
  try {
    cible = decodeURIComponent(chemin)
  } catch {
    // Pas encodé : gardé tel quel.
  }
  cible = cible.replace(/^\.\//, '')
  return cible.trim() === '' ? null : { cible, ancre }
}

function creerMoteur(): InstanceType<typeof MarkdownIt> {
  // breaks: true : un retour à la ligne simple est affiché comme tel, comme dans Obsidian
  // (réglage « sauts de ligne stricts » désactivé par défaut) et comme dans l'éditeur.
  const md = new MarkdownIt({ html: false, linkify: true, typographer: false, breaks: true })

  // Seuls http(s), mailto et les chemins relatifs sont des liens ; le reste reste du texte.
  md.validateLink = (url: string) => estLienExterne(url) || !aUnSchema(url)

  md.inline.ruler.before('link', 'wiki', regleWiki)
  md.inline.ruler.before('emphasis', 'surlignage', regleSurlignage)
  md.inline.ruler.push('etiquette', regleTag)
  md.inline.ruler.before('link', 'renvoi', regleRenvoi)
  md.block.ruler.before('reference', 'definition_note', regleDefinitionNote, { alt: ['paragraph', 'reference'] })
  greffonCallouts(md)
  md.core.ruler.after('inline', 'cases', regleCases)
  md.core.ruler.after('block', 'paragraphes_commentaires', regleParagraphesCommentaires)
  md.core.ruler.push('section_notes', regleSectionNotes)
  md.core.ruler.push('lignes_titres', regleLignesTitres)
  md.core.ruler.push('reperes_lignes', regleReperesLignes)

  // Les cibles relatives des liens et images Markdown sont aussi à résoudre.
  md.core.ruler.after('inline', 'cibles_markdown', (state) => {
    const parcourir = (jetons: Token[]) => {
      for (const j of jetons) {
        if (j.children) parcourir(j.children)
        const attr = j.type === 'link_open' ? 'href' : j.type === 'image' ? 'src' : null
        if (!attr) continue
        const r = cibleRelative(String(j.attrGet(attr) ?? ''))
        if (r) env(state).cibles.add(r.cible)
      }
    }
    parcourir(state.tokens)
  })

  const regles = md.renderer.rules
  regles.lien_wiki = (t, i, _o, e) => {
    const m = t[i]!.meta as unknown as ReturnType<typeof decouperLien>
    const texte = m.alias ?? (m.cible === '' ? m.sousPartie : m.sousPartie ? `${m.cible} › ${m.sousPartie}` : m.cible)
    return rendreLienInterne(m.cible, m.sousPartie, texte, e as unknown as EnvRendu)
  }
  regles.integration_wiki = (t, i, _o, e) => {
    const m = t[i]!.meta as unknown as ReturnType<typeof decouperLien>
    if (m.cible === '') return echapper(`![[${t[i]!.content}]]`)
    return rendreIntegration(m.cible, m.sousPartie, m.alias, e as unknown as EnvRendu)
  }
  regles.etiquette = (t, i, _o, e) => {
    const nom = echapper(t[i]!.content)
    if ((e as unknown as EnvRendu).options.public) return `<span class="etiquette">#${nom}</span>`
    return `<span class="etiquette" role="link" tabindex="0" data-etiquette="${nom}" title="${echapper(trad('lecture.notesEtiquette'))}">#${nom}</span>`
  }
  regles.surligne_open = () => '<mark>'
  regles.surligne_close = () => '</mark>'
  // Alignement des colonnes de tableau : une classe plutôt que l'attribut style
  // (interdit par la CSP et retiré par l'assainissement).
  const ALIGNEMENTS: Record<string, string> = { left: 'gauche', center: 'centre', right: 'droite' }
  for (const nom of ['th_open', 'td_open']) {
    regles[nom] = (t, i, o, _e, self) => {
      const j = t[i]!
      const style = j.attrGet('style')
      if (style !== null) {
        j.attrs = (j.attrs ?? []).filter(([n]) => n !== 'style')
        const al = ALIGNEMENTS[/text-align:\s*(\w+)/.exec(String(style))?.[1] ?? '']
        if (al) j.attrJoin('class', `aligne-${al}`)
      }
      return self.renderToken(t, i, o)
    }
  }
  // Case dessinée en CSS (pas de champ de formulaire dans le rendu).
  regles.case_tache = (t, i) => {
    const { cochee, ligne } = t[i]!.meta as { cochee: boolean; ligne: number | null }
    if (ligne !== null) {
      return `<span class="case-tache cliquable${cochee ? ' cochee' : ''}" role="checkbox" tabindex="0" aria-checked="${cochee}" aria-label="${echapper(trad(cochee ? 'lecture.tacheFaiteDecocher' : 'lecture.tacheAFaireCocher'))}" data-ligne="${ligne}"></span>`
    }
    return `<span class="case-tache${cochee ? ' cochee' : ''}" role="img" aria-label="${echapper(trad(cochee ? 'lecture.tacheFaite' : 'lecture.tacheAFaire'))}"></span>`
  }
  regles.renvoi = (t, i, _o, e) => {
    const id = t[i]!.content
    const n = (e as unknown as EnvRendu).ordreNotes.indexOf(id) + 1
    return `<sup class="renvoi"><a role="link" tabindex="0" data-renvoi="${echapper(id)}">${n}</a></sup>`
  }
  regles.section_notes = (_t, _i, _o, e) => {
    const en = e as unknown as EnvRendu
    const items = en.ordreNotes
      .map((id) => `<li data-note="${echapper(id)}">${md.renderInline(en.notes.get(id) ?? '', en)}</li>`)
      .join('')
    return `<section class="notes-bas-de-page"><hr><ol>${items}</ol></section>\n`
  }

  const lienParDefaut =
    regles.link_open ?? ((t, i, o, _e, self) => self.renderToken(t, i, o))
  const finLienParDefaut = regles.link_close ?? ((t, i, o, _e, self) => self.renderToken(t, i, o))
  regles.link_close = (t, i, o, e, self) =>
    (e as unknown as EnvRendu).pileLiens.pop() ? '</span>' : finLienParDefaut(t, i, o, e, self)
  regles.link_open = (t, i, o, e, self) => {
    const j = t[i]!
    const href = String(j.attrGet('href') ?? '')
    const en0 = e as unknown as EnvRendu
    const texteSeul = en0.options.public === true && !estLienExterne(href) && !href.startsWith('#')
    en0.pileLiens.push(texteSeul)
    if (texteSeul) return '<span class="lien-texte">'
    if (estLienExterne(href)) {
      j.attrSet('target', '_blank')
      j.attrSet('rel', 'noopener noreferrer')
      j.attrJoin('class', 'lien-externe')
      return lienParDefaut(t, i, o, e, self)
    }
    const r = cibleRelative(href)
    const en = e as unknown as EnvRendu
    if (r) {
      const chemin = en.resolutions.get(r.cible)
      const sous = r.ancre ? ` data-sous="${echapper(r.ancre)}"` : ''
      if (chemin) {
        return `<a class="lien-interne" href="${echapper(versAncre(chemin))}" data-cible="${echapper(r.cible)}" data-chemin="${echapper(chemin)}"${sous}>`
      }
      return `<a class="lien-interne absent" role="link" tabindex="0" data-cible="${echapper(r.cible)}"${sous}>`
    }
    if (href.startsWith('#')) {
      let titre = href.slice(1)
      try {
        titre = decodeURIComponent(titre)
      } catch {
        // gardé tel quel
      }
      return `<a class="lien-interne" role="link" tabindex="0" data-titre="${echapper(titre)}">`
    }
    // Ne devrait pas arriver (validateLink) : lien neutralisé.
    return '<a>'
  }

  regles.image = (t, i, _o, e) => {
    const j = t[i]!
    const src = String(j.attrGet('src') ?? '')
    const alt = j.children ? md.renderer.renderInlineAsText(j.children, md.options, e) : j.content
    const r = cibleRelative(src)
    if (r) {
      const largeur = largeurDemandee(alt.includes('|') ? alt.slice(alt.lastIndexOf('|') + 1) : null)
      return rendreIntegration(r.cible, '', largeur ? String(largeur) : null, e as unknown as EnvRendu)
    }
    // Image externe : jamais chargée (aucune requête vers Internet), lien à la place.
    if (estLienExterne(src)) {
      return `<a class="lien-externe image-externe" href="${echapper(src)}" target="_blank" rel="noopener noreferrer">${echapper(alt ? trad('lecture.imageExterneAlt', { alt }) : trad('lecture.imageExterne'))}</a>`
    }
    return echapper(alt)
  }
  return md
}

let moteur: InstanceType<typeof MarkdownIt> | null = null
const obtenirMoteur = () => (moteur ??= creerMoteur())

export interface ResultatRendu {
  html: string
  /** Cibles de liens et d'intégrations trouvées (à résoudre par le serveur). */
  cibles: string[]
}

/** Rend le texte d'une note en HTML (non encore assaini : voir assainir.ts). */
export function rendreMarkdown(
  texte: string,
  resolutions: Resolutions = new Map(),
  options: OptionsRendu = {},
): ResultatRendu {
  const { frontmatter, corps, lignesRetirees } = separerFrontmatter(masquerCommentaires(texte))
  const e: EnvRendu = {
    resolutions,
    cibles: new Set(),
    notes: new Map(),
    ordreNotes: [],
    options,
    decalage: lignesRetirees,
    lignes: null,
    pileLiens: [],
  }
  const html = (frontmatter ? rendreFrontmatter(frontmatter) : '') + obtenirMoteur().render(corps, e)
  return { html: html.replace(MARQUES, ''), cibles: [...e.cibles] }
}

// --- Extraits pour les intégrations « ![[Note#Titre]] » -------------------------------------

/**
 * Partie d'une note désignée par « #Titre » (du titre jusqu'au titre suivant de
 * même niveau ou supérieur) ou « #^bloc » (le paragraphe portant cet identifiant).
 * Renvoie null si elle est introuvable.
 */
export function extraireSection(texte: string, sousPartie: string): string | null {
  const lignes = texte.split(/\r?\n/)
  const voulu = sousPartie.trim().toLowerCase()
  let dansCode = false
  if (voulu.startsWith('^')) {
    const id = voulu.slice(1)
    for (let i = 0; i < lignes.length; i++) {
      const l = lignes[i]!
      if (/^\s*(```|~~~)/.test(l)) dansCode = !dansCode
      if (dansCode) continue
      if (l.trimEnd().toLowerCase().endsWith(` ^${id}`) || l.trim().toLowerCase() === `^${id}`) {
        let debut = i
        while (debut > 0 && lignes[debut - 1]!.trim() !== '' && !/^\s*(#{1,6}\s|```|~~~)/.test(lignes[debut - 1]!)) debut--
        return lignes
          .slice(debut, i + 1)
          .join('\n')
          .replace(new RegExp(`\\s*\\^${id.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')}\\s*$`, 'i'), '')
      }
    }
    return null
  }
  let debut = -1
  let niveau = 0
  dansCode = false
  for (let i = 0; i < lignes.length; i++) {
    const l = lignes[i]!
    if (/^\s*(```|~~~)/.test(l)) dansCode = !dansCode
    if (dansCode) continue
    const m = /^(#{1,6})\s+(.*?)\s*#*\s*$/.exec(l)
    if (!m) continue
    const n = (m[1] ?? '').length
    if (debut < 0) {
      if ((m[2] ?? '').toLowerCase() === voulu) {
        debut = i
        niveau = n
      }
    } else if (n <= niveau) {
      return lignes.slice(debut, i).join('\n')
    }
  }
  return debut < 0 ? null : lignes.slice(debut).join('\n')
}
