// Mini-éditeur de texte enrichi : conversion HTML → Markdown, et nettoyage du
// HTML collé (Word, Google Docs, pages web).
//
// Sans dépendance : on parcourt l'arbre DOM (DOMParser du navigateur, ou jsdom
// dans les tests). Le Markdown produit suit les conventions de l'application :
// - un <br> devient un simple retour à la ligne (le moteur de rendu utilise
//   `breaks: true`, comme Obsidian) ;
// - listes compactes, sous-listes indentées de 4 espaces (unité de l'éditeur) ;
// - `**gras**`, `*italique*`, `~~barré~~`, `==surligné==`, `` `code` `` ;
// - liens internes de l'application (`a.lien-interne`) → `[[cible|texte]]`,
//   intégrations (`span.integration`) → `![[chemin]]`.
// Le texte ordinaire est échappé juste assez pour ne pas devenir de la syntaxe.

const BLOCS = new Set([
  'p', 'div', 'h1', 'h2', 'h3', 'h4', 'h5', 'h6', 'ul', 'ol', 'li', 'pre', 'blockquote', 'hr', 'table',
  'section', 'article', 'header', 'footer', 'main', 'aside', 'nav', 'figure', 'figcaption', 'details',
  'summary', 'dl', 'dt', 'dd', 'address', 'form', 'fieldset', 'center',
])
const IGNORES = new Set([
  'script', 'style', 'meta', 'link', 'title', 'head', 'xml', 'template', 'noscript', 'iframe', 'object',
  'embed', 'svg', 'math', 'button', 'select', 'textarea', 'o:p', 'colgroup', 'col',
])
/** Balises de mise en forme fusionnables quand deux voisines se suivent. */
const FUSIONNABLES = new Set(['strong', 'b', 'em', 'i', 's', 'del', 'strike', 'mark', 'code'])

const nomDe = (n: Node) => (n.nodeType === 1 ? (n as Element).tagName.toLowerCase() : '')
const estElement = (n: Node | null | undefined): n is Element => !!n && n.nodeType === 1
const estBloc = (n: Node) => BLOCS.has(nomDe(n))

/** Lien autorisé : web, e-mail, ancre ou chemin relatif (jamais javascript:, data:…). */
function hrefSur(href: string): boolean {
  const h = href.trim()
  if (/^(?:https?:|mailto:)/i.test(h)) return true
  return !/^[a-z][a-z0-9+.-]*:/i.test(h) && !/^\/\//.test(h)
}

function analyser(html: string): HTMLElement {
  return new DOMParser().parseFromString(html, 'text/html').body
}

// --- Styles en ligne (collage) ------------------------------------------------------

interface StylesEnLigne {
  gras: boolean
  pasGras: boolean
  italique: boolean
  barre: boolean
}

function lireStyle(el: Element): StylesEnLigne {
  const s = (el.getAttribute('style') ?? '').toLowerCase()
  const poids = /font-weight\s*:\s*([a-z0-9]+)/.exec(s)?.[1]
  const gras = poids !== undefined && (poids === 'bold' || poids === 'bolder' || (/^\d+$/.test(poids) && Number(poids) >= 600))
  const pasGras = poids !== undefined && !gras
  return {
    gras,
    pasGras,
    italique: /font-style\s*:\s*(?:italic|oblique)/.test(s),
    barre: /text-decoration(?:-line)?\s*:[^;]*line-through/.test(s),
  }
}

// --- Échappement du texte ---------------------------------------------------------------

const alnum = (c: string | undefined) => c !== undefined && /[\p{L}\p{N}]/u.test(c)

/** Échappe le texte ordinaire (hors code), sans traiter les débuts de ligne. */
function echapperTexte(t: string, tableau: boolean): string {
  let r = ''
  for (let i = 0; i < t.length; i++) {
    const c = t[i]!
    const av = t[i - 1]
    const ap = t[i + 1]
    switch (c) {
      case '\\':
      case '*':
      case '`':
      case '[':
      case ']':
        r += '\\' + c
        break
      case '_':
        // Au milieu d'un mot (snake_case), « _ » n'est jamais une emphase.
        r += alnum(av) && alnum(ap) ? c : '\\_'
        break
      case '<':
        r += ap !== undefined && /[A-Za-z/!?]/.test(ap) ? '\\<' : c
        break
      case '&':
        r += /^&(?:#\d{1,7}|#x[0-9a-f]{1,6}|[a-z][a-z0-9]{1,31});/i.test(t.slice(i)) ? '\\&' : c
        break
      case '~':
      case '=':
      case '%':
        // Doublés : barré, surligné, commentaire Obsidian.
        r += av === c || ap === c ? '\\' + c : c
        break
      case '|':
        r += tableau ? '\\|' : c
        break
      default:
        r += c
    }
  }
  return r
}

/** Échappe ce qui, en début de ligne, serait lu comme un bloc (titre, liste, citation…). */
function echapperDebutLigne(ligne: string): string {
  let m: RegExpExecArray | null
  if ((m = /^(#{1,6})(?=\s|$)/.exec(ligne))) return '\\' + ligne
  if (/^[>]/.test(ligne)) return '\\' + ligne
  if (/^[-+*](?=\s|$)/.test(ligne)) return '\\' + ligne
  if ((m = /^(\d{1,9})([.)])(?=\s|$)/.exec(ligne))) return m[1] + '\\' + ligne.slice(m[1]!.length)
  if (/^(?:-+|=+)\s*$/.test(ligne)) return '\\' + ligne
  if (/^([-_*])(?:\s*\1){2,}\s*$/.test(ligne)) return '\\' + ligne
  return ligne
}

// --- Inline ----------------------------------------------------------------------------------

interface Contexte {
  tableau: boolean
  /** Titre ou cellule : pas de retour à la ligne possible. */
  uneLigne: boolean
}

/** Entoure `contenu` d'une marque, espaces de bord sortis ; rien si vide. */
function entourer(contenu: string, ouvre: string, ferme = ouvre): string {
  const m = /^(\s*)([\s\S]*?)(\s*)$/.exec(contenu)!
  if (m[2] === '') return contenu
  return `${m[1]}${ouvre}${m[2]}${ferme}${m[3]}`
}

function codeEnLigne(texte: string): string {
  const t = texte.replace(/\n/g, ' ')
  if (t === '') return ''
  const plusLong = Math.max(0, ...(t.match(/`+/g) ?? []).map((s) => s.length))
  const marque = '`'.repeat(plusLong + 1)
  const espace = t.startsWith('`') || t.endsWith('`') || (t.startsWith(' ') && t.endsWith(' ') && t.trim() !== '') ? ' ' : ''
  return `${marque}${espace}${t}${espace}${marque}`
}

/** Texte par défaut d'un lien wiki rendu par l'application (voir lecture/rendu.ts). */
const texteWikiParDefaut = (cible: string, sous: string) => (cible === '' ? sous : sous ? `${cible} › ${sous}` : cible)

function lienWiki(el: Element, ctx: Contexte): string {
  const cible = el.getAttribute('data-cible') ?? ''
  const sous = el.getAttribute('data-sous') ?? el.getAttribute('data-titre') ?? ''
  const texte = (el.textContent ?? '').replace(/\s+/g, ' ').trim()
  const interieur = cible + (sous ? '#' + sous : '')
  const alias = texte !== '' && texte !== texteWikiParDefaut(cible, sous) ? '|' + texte : ''
  const r = `[[${interieur}${alias}]]`
  return ctx.tableau ? r.replace(/\|/g, '\\|') : r
}

function urlMarkdown(href: string): string {
  if (/[\s()<>]/.test(href)) return '<' + href.replace(/</g, '%3C').replace(/>/g, '%3E') + '>'
  return href
}

function decoder(s: string): string {
  try {
    return decodeURI(s)
  } catch {
    return s
  }
}

function lien(el: Element, ctx: Contexte): string {
  if (el.classList.contains('lien-interne') && (el.hasAttribute('data-cible') || el.hasAttribute('data-titre'))) {
    return lienWiki(el, ctx)
  }
  const href = (el.getAttribute('href') ?? '').trim()
  const texte = enLigne(el, ctx)
  if (href === '' || !hrefSur(href)) return texte
  const brut = (el.textContent ?? '').trim()
  // Autolien : le texte affiché est l'adresse elle-même.
  if (/^(?:https?:\/\/|mailto:)/i.test(href) && (brut === href || decoder(brut) === decoder(href) || 'mailto:' + brut === href)) {
    return /^https?:\/\/[^\s<>]+[^\s<>.,;:!?)'"]$/i.test(href) ? href : `<${href.replace(/^mailto:/i, '')}>`
  }
  const m = /^(\s*)([\s\S]*?)(\s*)$/.exec(texte)!
  return `${m[1]}[${m[2] === '' ? echapperTexte(href, ctx.tableau) : m[2]}](${urlMarkdown(href)})${m[3]}`
}

/** Chemin d'une image servie par l'application (/api/brut?chemin=…), sinon null. */
function cheminBrut(src: string): string | null {
  if (!src.startsWith('/api/brut?')) return null
  try {
    return new URLSearchParams(src.slice('/api/brut?'.length)).get('chemin')
  } catch {
    return null
  }
}

function image(el: Element): string {
  const src = el.getAttribute('src') ?? ''
  const alt = el.getAttribute('alt') ?? ''
  const chemin = cheminBrut(src)
  if (chemin) return `![[${chemin}]]`
  if (src === '' || !hrefSur(src) || /^data:/i.test(src)) return ''
  return `![${echapperTexte(alt, false)}](${urlMarkdown(src)})`
}

function integration(el: Element): string {
  const chemin = el.getAttribute('data-chemin') ?? ''
  const sous = el.getAttribute('data-sous')
  const opt = el.getAttribute('data-largeur') ?? el.getAttribute('data-legende')
  return `![[${chemin}${sous ? '#' + sous : ''}${opt ? '|' + opt : ''}]]`
}

/** Contenu en ligne des enfants de `el`. */
function enLigne(el: Node, ctx: Contexte): string {
  let r = ''
  for (const n of Array.from(el.childNodes)) r += noeudEnLigne(n, ctx)
  return r
}

function noeudEnLigne(n: Node, ctx: Contexte): string {
  if (n.nodeType === 3) {
    const t = (n.nodeValue ?? '').replace(/ /g, ' ').replace(/[ \t\r\n\f]+/g, ' ')
    return echapperTexte(t, ctx.tableau)
  }
  if (!estElement(n)) return ''
  const nom = nomDe(n)
  if (IGNORES.has(nom)) return ''
  switch (nom) {
    case 'br':
      return ctx.uneLigne ? ' ' : '\n'
    case 'strong':
    case 'b':
      return lireStyle(n).pasGras ? enLigne(n, ctx) : entourer(enLigne(n, ctx), '**')
    case 'em':
    case 'i':
    case 'cite':
    case 'dfn':
      return entourer(enLigne(n, ctx), '*')
    case 's':
    case 'del':
    case 'strike':
      return entourer(enLigne(n, ctx), '~~')
    case 'mark':
      return entourer(enLigne(n, ctx), '==')
    case 'code':
    case 'kbd':
    case 'samp':
    case 'tt':
      return codeEnLigne((n.textContent ?? '').replace(/ /g, ' '))
    case 'a':
      return lien(n, ctx)
    case 'img':
      return image(n)
    case 'input':
      return ''
    case 'span': {
      if (n.classList.contains('case-tache')) return ''
      if (n.classList.contains('etiquette')) return (n.textContent ?? '').trim()
      if (n.classList.contains('integration') && n.hasAttribute('data-chemin')) return integration(n)
      if (n.classList.contains('callout-icone')) return ''
      let r = enLigne(n, ctx)
      const st = lireStyle(n)
      if (st.barre) r = entourer(r, '~~')
      if (st.italique) r = entourer(r, '*')
      if (st.gras) r = entourer(r, '**')
      return r
    }
    default:
      // Bloc rencontré en ligne (ex. <p> dans une cellule) : son contenu, séparé.
      if (estBloc(n)) return (ctx.uneLigne ? ' ' : '\n') + enLigne(n, ctx) + (ctx.uneLigne ? ' ' : '\n')
      return enLigne(n, ctx)
  }
}

/** Nettoie un texte en ligne devenu paragraphe : lignes rognées, débuts de ligne échappés. */
function paragraphe(texte: string): string {
  return texte
    .split('\n')
    .map((l) => echapperDebutLigne(l.trim()))
    .join('\n')
    .replace(/\n{3,}/g, '\n\n') // deux <br> de suite : nouveau paragraphe
    .replace(/^\n+|\n+$/g, '')
}

// --- Blocs -------------------------------------------------------------------------------------

/** Blocs Markdown du contenu de `el` (texte en ligne regroupé en paragraphes). */
function blocsDe(el: Node): string[] {
  const blocs: string[] = []
  let tampon: Node[] = []
  const vider = () => {
    if (tampon.length === 0) return
    let t = ''
    for (const n of tampon) t += noeudEnLigne(n, { tableau: false, uneLigne: false })
    tampon = []
    const p = paragraphe(t)
    if (p !== '') blocs.push(p)
  }
  for (const n of Array.from(el.childNodes)) {
    if (estElement(n) && IGNORES.has(nomDe(n))) continue
    if (estBloc(n)) {
      vider()
      blocs.push(...blocElement(n as Element))
    } else tampon.push(n)
  }
  vider()
  return blocs.filter((b) => b !== '')
}

function blocElement(el: Element): string[] {
  const nom = nomDe(el)
  switch (nom) {
    case 'h1':
    case 'h2':
    case 'h3':
    case 'h4':
    case 'h5':
    case 'h6': {
      const t = enLigne(el, { tableau: false, uneLigne: true }).replace(/\s+/g, ' ').trim()
      if (t === '') return []
      return [`${'#'.repeat(Number(nom[1]))} ${t.replace(/(\s)(#+)$/, '$1\\$2')}`]
    }
    case 'ul':
    case 'ol':
      return [liste(el)].filter((x) => x !== '')
    case 'pre':
      return [blocCode(el)]
    case 'blockquote': {
      const interieur = blocsDe(el).join('\n\n')
      if (interieur === '') return []
      return [prefixer(interieur, '>')]
    }
    case 'hr':
      return ['---']
    case 'table':
      return [tableau(el)].filter((x) => x !== '')
    case 'li':
      // Élément de liste hors liste : traité comme une puce.
      return [elementListe(el, '- ')]
    case 'div':
    case 'details':
      if (el.classList.contains('callout')) return [callout(el)]
      return blocsDe(el)
    default:
      return blocsDe(el)
  }
}

/** Préfixe chaque ligne (« > » : citation ; ligne vide → « > » seul). */
function prefixer(texte: string, marque: string): string {
  return texte
    .split('\n')
    .map((l) => (l === '' ? marque : `${marque} ${l}`))
    .join('\n')
}

function blocCode(el: Element): string {
  const code = el.querySelector('code')
  const classe = (code ?? el).getAttribute('class') ?? ''
  const langage = /(?:^|\s)language-([\w+#-]+)/.exec(classe)?.[1] ?? ''
  const texte = (el.textContent ?? '').replace(/ /g, ' ').replace(/\r\n?/g, '\n').replace(/\n$/, '')
  const plusLong = Math.max(0, ...(texte.match(/^ {0,3}`{3,}/gm) ?? []).map((s) => s.trim().length))
  const cloture = '`'.repeat(Math.max(3, plusLong + 1))
  return `${cloture}${langage}\n${texte}\n${cloture}`
}

function callout(el: Element): string {
  const classes = Array.from(el.classList)
  const type = classes.map((c) => /^callout-(.+)$/.exec(c)?.[1]).find((c) => c && c !== 'repliable') ?? 'note'
  const repli = nomDe(el) === 'details' ? (el.hasAttribute('open') ? '+' : '-') : ''
  const titreEl = el.querySelector(':scope > .callout-titre .callout-titre-texte') ?? el.querySelector(':scope > .callout-titre')
  const titre = titreEl ? enLigne(titreEl, { tableau: false, uneLigne: true }).replace(/\s+/g, ' ').trim() : ''
  const contenuEl = el.querySelector(':scope > .callout-contenu')
  const contenu = contenuEl ? blocsDe(contenuEl).join('\n\n') : ''
  const entete = `[!${type}]${repli}${titre ? ' ' + titre : ''}`
  return prefixer(contenu ? `${entete}\n${contenu}` : entete, '>')
}

const INDENTATION = '    '

function liste(el: Element): string {
  const ordonnee = nomDe(el) === 'ol'
  let numero = ordonnee ? Number(el.getAttribute('start') ?? '1') : 0
  if (!Number.isFinite(numero) || numero < 0) numero = 1
  const lignes: string[] = []
  for (const n of Array.from(el.children)) {
    if (nomDe(n) === 'li') {
      const item = elementListe(n, ordonnee ? `${numero}. ` : '- ')
      if (item !== '') lignes.push(item)
      numero++
    } else if (nomDe(n) === 'ul' || nomDe(n) === 'ol') {
      // Sous-liste mal placée (directement dans la liste) : rattachée à l'élément précédent.
      const sous = liste(n)
      if (sous !== '') lignes.push(prefixerIndentation(sous))
    }
  }
  return lignes.join('\n')
}

const prefixerIndentation = (t: string) =>
  t
    .split('\n')
    .map((l) => (l === '' ? '' : INDENTATION + l))
    .join('\n')

/** Case à cocher en tête d'un élément de liste : « [ ] » / « [x] », ou null. */
function caseDe(li: Element): string | null {
  for (const n of Array.from(li.childNodes)) {
    if (n.nodeType === 3 && (n.nodeValue ?? '').trim() === '') continue
    if (!estElement(n)) return null
    if (n.classList.contains('case-tache')) return n.classList.contains('cochee') ? '[x] ' : '[ ] '
    if (nomDe(n) === 'input' && (n.getAttribute('type') ?? '').toLowerCase() === 'checkbox') {
      return n.hasAttribute('checked') || (n as HTMLInputElement).checked ? '[x] ' : '[ ] '
    }
    // <p><input> … : case dans le premier paragraphe.
    if (nomDe(n) === 'p' || nomDe(n) === 'label') return caseDe(n)
    return null
  }
  return null
}

function elementListe(li: Element, marque: string): string {
  const cocher = caseDe(li)
  const blocs = blocsDe(li)
  const premier = blocs.length > 0 && !/^(?:[-+*]|\d+[.)]) /.test(blocs[0]!) ? blocs.shift()! : ''
  let r = marque + (cocher ?? '') + premier.split('\n').join('\n' + INDENTATION)
  if (premier === '' && cocher === null && blocs.length === 0) return marque.trimEnd()
  for (const b of blocs) {
    const sousListe = /^(?:[-+*]|\d+[.)])(?: |$)/.test(b)
    r += (sousListe ? '\n' : '\n\n') + prefixerIndentation(b)
  }
  return r.replace(/ +$/gm, '')
}

function tableau(el: Element): string {
  const lignes = Array.from(el.querySelectorAll('tr')).filter((tr) => tr.closest('table') === el)
  if (lignes.length === 0) return ''
  const ctx: Contexte = { tableau: true, uneLigne: true }
  const cellules = lignes.map((tr) =>
    Array.from(tr.children)
      .filter((c) => nomDe(c) === 'td' || nomDe(c) === 'th')
      .map((c) => enLigne(c, ctx).replace(/\s+/g, ' ').trim()),
  )
  const largeur = Math.max(...cellules.map((c) => c.length))
  if (largeur === 0) return ''
  const premiere = Array.from(lignes[0]!.children).filter((c) => nomDe(c) === 'td' || nomDe(c) === 'th')
  const alignements = Array.from({ length: largeur }, (_, i) => {
    const c = premiere[i]
    if (!c) return '---'
    if (c.classList.contains('aligne-centre')) return ':-:'
    if (c.classList.contains('aligne-droite')) return '--:'
    if (c.classList.contains('aligne-gauche')) return ':--'
    return '---'
  })
  const ligne = (c: string[]) => '| ' + Array.from({ length: largeur }, (_, i) => c[i] ?? '').join(' | ') + ' |'
  return [ligne(cellules[0]!), ligne(alignements), ...cellules.slice(1).map(ligne)].join('\n')
}

/** Fusionne les voisins identiques (`<b>a</b><b>b</b>` → `<b>ab</b>`) sur une copie de l'arbre. */
function fusionnerVoisins(racine: Node) {
  for (const n of Array.from(racine.childNodes)) fusionnerVoisins(n)
  let n = racine.firstChild
  while (n) {
    const suivant = n.nextSibling
    if (
      suivant &&
      estElement(n) &&
      estElement(suivant) &&
      FUSIONNABLES.has(nomDe(n)) &&
      nomDe(n) === nomDe(suivant) &&
      n.attributes.length === 0 &&
      suivant.attributes.length === 0
    ) {
      while (suivant.firstChild) n.appendChild(suivant.firstChild)
      suivant.remove()
      continue
    }
    n = suivant
  }
}

/**
 * HTML (texte ou nœud) → Markdown propre : fins de ligne LF, blocs séparés par
 * une ligne vide, sans ligne vide au début ni à la fin.
 */
export function htmlVersMarkdown(source: string | Node): string {
  const racine = typeof source === 'string' ? analyser(source) : source.cloneNode(true)
  fusionnerVoisins(racine)
  return blocsDe(racine)
    .join('\n\n')
    .replace(/[ \t]+$/gm, '')
    .replace(/\n{3,}/g, '\n\n')
    .replace(/^\n+|\n+$/g, '')
}

// --- Nettoyage du HTML collé ------------------------------------------------------------

const GARDES = new Set(['p', 'br', 'strong', 'em', 's', 'mark', 'code', 'pre', 'h1', 'h2', 'h3', 'ul', 'ol', 'li', 'blockquote', 'a', 'hr', 'table', 'thead', 'tbody', 'tr', 'th', 'td', 'img', 'span'])
const RENOMMES: Record<string, string> = {
  b: 'strong',
  i: 'em',
  cite: 'em',
  del: 's',
  strike: 's',
  kbd: 'code',
  samp: 'code',
  tt: 'code',
  h4: 'h3',
  h5: 'h3',
  h6: 'h3',
  tfoot: 'tbody',
}

const estListeWord = (el: Element) =>
  nomDe(el) === 'p' && (/MsoList/i.test(el.getAttribute('class') ?? '') || /mso-list\s*:\s*l\d+/i.test(el.getAttribute('style') ?? ''))

/** Identifiant de liste Word (« l0 », « l1 »…) : deux listes voisines restent séparées. */
const idListeWord = (el: Element) => /mso-list\s*:\s*(l\d+)/i.exec(el.getAttribute('style') ?? '')?.[1] ?? ''

function niveauWord(el: Element): number {
  const m = /level(\d+)/i.exec(el.getAttribute('style') ?? '')
  return m ? Math.max(1, Math.min(9, Number(m[1]))) : 1
}

/** Retire la puce ou le numéro écrit par Word (span « mso-list:Ignore ») ; renvoie s'il était numéroté. */
function retirerPuceWord(el: Element): boolean {
  let numerote = false
  for (const s of Array.from(el.querySelectorAll('span'))) {
    if (/mso-list\s*:\s*ignore/i.test(s.getAttribute('style') ?? '')) {
      numerote ||= /^\s*(?:\d+|[a-z]|[ivxlc]+)[.)]/i.test((s.textContent ?? '').replace(/ /g, ' '))
      s.remove()
    }
  }
  return numerote
}

/** Copie nettoyée des enfants de `source` dans `cible`. */
function copierNettoye(source: Node, cible: Node, doc: Document) {
  const enfants = Array.from(source.childNodes)
  for (let i = 0; i < enfants.length; i++) {
    const n = enfants[i]!
    if (n.nodeType === 3) {
      cible.appendChild(doc.createTextNode(n.nodeValue ?? ''))
      continue
    }
    if (!estElement(n)) continue // commentaires (y compris conditionnels de Word)
    // Suite de paragraphes de liste Word → vraie liste imbriquée.
    if (estListeWord(n)) {
      const groupe: Element[] = []
      while (i < enfants.length) {
        const e = enfants[i]!
        if (estElement(e) && estListeWord(e) && (groupe.length === 0 || idListeWord(e) === idListeWord(groupe[0]!))) groupe.push(e)
        else if (!(e.nodeType === 3 && (e.nodeValue ?? '').trim() === '') && e.nodeType !== 8) break
        i++
      }
      i--
      cible.appendChild(listeWord(groupe, doc))
      continue
    }
    copierElement(n, cible, doc)
  }
}

function listeWord(groupe: Element[], doc: Document): Element {
  const pile: { niveau: number; liste: Element }[] = []
  let racine: Element | null = null
  for (const p of groupe) {
    const niveau = niveauWord(p)
    const copie = p.cloneNode(true) as Element
    const numerote = retirerPuceWord(copie)
    while (pile.length > 0 && pile[pile.length - 1]!.niveau > niveau) pile.pop()
    let haut = pile[pile.length - 1]
    if (!haut || haut.niveau < niveau) {
      const l = doc.createElement(numerote ? 'ol' : 'ul')
      if (!haut) racine = l
      else (haut.liste.lastElementChild ?? haut.liste).appendChild(l)
      haut = { niveau, liste: l }
      pile.push(haut)
    }
    const li = doc.createElement('li')
    copierNettoye(copie, li, doc)
    haut.liste.appendChild(li)
  }
  return racine ?? doc.createElement('ul')
}

function copierElement(el: Element, cible: Node, doc: Document) {
  let nom = nomDe(el)
  if (IGNORES.has(nom) || nom.includes(':')) return
  if (nom === 'input') {
    if ((el.getAttribute('type') ?? '').toLowerCase() === 'checkbox') {
      const s = doc.createElement('span')
      s.className = el.hasAttribute('checked') ? 'case-tache cochee' : 'case-tache'
      cible.appendChild(s)
    }
    return
  }
  nom = RENOMMES[nom] ?? nom
  if (nom === 'div' || nom === 'section' || nom === 'article') {
    // Bloc générique : paragraphe s'il ne contient que du texte, sinon transparent.
    nom = Array.from(el.querySelectorAll('*')).some((d) => estBloc(d)) ? '' : 'p'
  }
  let nouveau: Element | null = null
  const st = lireStyle(el)
  if (nom === 'strong' && st.pasGras) nom = '' // enveloppe Google Docs (<b style="font-weight:normal">)
  if (nom === 'img') {
    const src = el.getAttribute('src') ?? ''
    if (!src.startsWith('/api/brut?')) return
    nouveau = doc.createElement('img')
    nouveau.setAttribute('src', src)
    const alt = el.getAttribute('alt')
    if (alt) nouveau.setAttribute('alt', alt)
    cible.appendChild(nouveau)
    return
  }
  if (nom === 'a') {
    const href = (el.getAttribute('href') ?? '').trim()
    const cibleWiki = el.classList.contains('lien-interne') ? el.getAttribute('data-cible') ?? el.getAttribute('data-titre') : null
    if (cibleWiki !== null) {
      nouveau = doc.createElement('a')
      nouveau.className = 'lien-interne'
      for (const a of ['data-cible', 'data-titre', 'data-sous']) {
        const v = el.getAttribute(a)
        if (v !== null) nouveau.setAttribute(a, v)
      }
    } else if (/^(?:https?:|mailto:)/i.test(href)) {
      nouveau = doc.createElement('a')
      nouveau.setAttribute('href', href)
    }
  } else if (nom === 'span') {
    if (el.classList.contains('case-tache')) {
      const s = doc.createElement('span')
      s.className = el.classList.contains('cochee') ? 'case-tache cochee' : 'case-tache'
      cible.appendChild(s)
      return
    }
    if (el.classList.contains('etiquette')) {
      cible.appendChild(doc.createTextNode(el.textContent ?? ''))
      return
    }
  } else if (GARDES.has(nom)) {
    nouveau = doc.createElement(nom)
    if (nom === 'code' || nom === 'pre') {
      const classe = (el.getAttribute('class') ?? '') + ' ' + (el.querySelector('code')?.getAttribute('class') ?? '')
      const l = /(?:^|\s)language-([\w+#-]+)/.exec(classe)?.[1]
      if (l) nouveau.className = `language-${l}`
    }
    if (nom === 'ol') {
      const s = el.getAttribute('start')
      if (s && /^\d{1,9}$/.test(s)) nouveau.setAttribute('start', s)
    }
  }
  // Styles en ligne (Word, Google Docs) → balises de mise en forme.
  let interieur: Node = nouveau ?? doc.createDocumentFragment()
  const enveloppes: Element[] = []
  if (st.gras && nom !== 'strong' && !/^h\d$/.test(nom)) enveloppes.push(doc.createElement('strong'))
  if (st.italique && nom !== 'em') enveloppes.push(doc.createElement('em'))
  if (st.barre && nom !== 's') enveloppes.push(doc.createElement('s'))
  let feuille: Node = interieur
  for (const e of enveloppes) {
    feuille.appendChild(e)
    feuille = e
  }
  if (nom === 'pre' || nom === 'code') {
    feuille.appendChild(doc.createTextNode(el.textContent ?? ''))
  } else {
    copierNettoye(el, feuille, doc)
  }
  // Mise en forme vide : supprimée.
  if (nouveau && FUSIONNABLES.has(nom) && (nouveau.textContent ?? '').trim() === '' && !nouveau.querySelector('br, img')) {
    while (nouveau.firstChild) cible.appendChild(nouveau.firstChild)
    return
  }
  cible.appendChild(interieur)
}

/**
 * HTML collé (Word, Google Docs, page web) → HTML réduit aux balises que le
 * mini-éditeur sait convertir, sans style, classe, identifiant ni gestionnaire
 * d'événement ; liens web et e-mail seulement, aucune image externe.
 */
export function nettoyerHtmlColle(html: string): string {
  const doc = new DOMParser().parseFromString(html, 'text/html')
  const sortie = doc.createElement('div')
  copierNettoye(doc.body, sortie, doc)
  fusionnerVoisins(sortie)
  return sortie.innerHTML
}
