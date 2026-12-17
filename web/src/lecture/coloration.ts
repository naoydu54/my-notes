// Coloration du code de la vue lecture, avec le même moteur que l'éditeur
// (grammaires Lezer de @codemirror/language-data, chargées à la demande).

import { LanguageDescription } from '@codemirror/language'
import { languages } from '@codemirror/language-data'
import { classHighlighter, highlightCode } from '@lezer/highlight'

/** Colore un élément <code class="language-xxx"> (le texte n'est jamais interprété comme du HTML). */
export async function colorer(code: HTMLElement): Promise<void> {
  const m = /(?:^|\s)language-(\S+)/.exec(code.className)
  if (!m?.[1]) return
  const desc = LanguageDescription.matchLanguageName(languages, m[1], true)
  if (!desc) return
  const support = await desc.load()
  const texte = code.textContent ?? ''
  const arbre = support.language.parser.parse(texte)
  const doc = code.ownerDocument
  const fragment = doc.createDocumentFragment()
  highlightCode(
    texte,
    arbre,
    classHighlighter,
    (morceau, classes) => {
      if (!classes) {
        fragment.append(morceau)
        return
      }
      const span = doc.createElement('span')
      span.className = classes
      span.textContent = morceau
      fragment.append(span)
    },
    () => fragment.append('\n'),
  )
  code.replaceChildren(fragment)
}
