// @vitest-environment jsdom
import { afterEach, describe, expect, it } from 'vitest'
import { fixerLangueCourante } from '../i18n'
import { assainirHtml } from './assainir'
import { lireEnteteCallout, typeCallout, TYPES_CALLOUT } from './callouts'
import { rendreMarkdown } from './rendu'

/** Rendu complet (markdown-it puis DOMPurify), comme dans la vue lecture et la page publique. */
function rendre(md: string): HTMLElement {
  const el = document.createElement('div')
  el.innerHTML = assainirHtml(rendreMarkdown(md).html)
  return el
}

afterEach(() => fixerLangueCourante('fr'))

describe('encadrés (callouts) façon Obsidian', () => {
  it('« > [!warning] Titre » devient un encadré avec icône, titre et contenu', () => {
    const el = rendre('> [!warning] Attention\n> Contenu **gras**\n> suite')
    const c = el.querySelector('div.callout.callout-warning')!
    expect(c).not.toBeNull()
    expect(el.querySelector('blockquote')).toBeNull()
    expect(c.querySelector('.callout-titre .callout-icone')?.getAttribute('aria-hidden')).toBe('true')
    expect(c.querySelector('.callout-titre-texte')?.textContent).toBe('Attention')
    expect(c.querySelector('.callout-contenu strong')?.textContent).toBe('gras')
    expect(el.textContent).not.toContain('[!warning]')
  })

  it('sans titre : type traduit dans la langue de l’interface', () => {
    expect(rendre('> [!tip]\n> x').querySelector('.callout-titre-texte')?.textContent).toBe('Astuce')
    fixerLangueCourante('de')
    expect(rendre('> [!tip]\n> x').querySelector('.callout-titre-texte')?.textContent).toBe('Tipp')
  })

  it('en-tête seul : contenu vide', () => {
    const c = rendre('> [!note] Seul').querySelector('.callout-contenu')!
    expect(c.innerHTML).toBe('')
  })

  it.each([
    ['summary', 'abstract'],
    ['TLDR', 'abstract'],
    ['hint', 'tip'],
    ['important', 'tip'],
    ['check', 'success'],
    ['done', 'success'],
    ['help', 'question'],
    ['faq', 'question'],
    ['caution', 'warning'],
    ['attention', 'warning'],
    ['fail', 'failure'],
    ['missing', 'failure'],
    ['error', 'danger'],
    ['cite', 'quote'],
    ['inconnu', 'note'],
    ['constructor', 'note'],
    ['__proto__', 'note'],
  ])('alias %s → %s', (brut, attendu) => {
    expect(typeCallout(brut)).toBe(attendu)
    expect(rendre(`> [!${brut}] T\n> x`).querySelector(`.callout-${attendu}`)).not.toBeNull()
  })

  it('les 13 types ont chacun leur classe', () => {
    for (const t of TYPES_CALLOUT) expect(rendre(`> [!${t}]\n> x`).querySelector(`.callout.callout-${t}`)).not.toBeNull()
  })

  it('repli : « - » replié, « + » déplié, avec <details>/<summary>', () => {
    const replie = rendre('> [!faq]- Question ?\n> Réponse').querySelector('details.callout.callout-question')!
    expect(replie.hasAttribute('open')).toBe(false)
    expect(replie.querySelector('summary.callout-titre')?.textContent).toBe('Question ?')
    expect(replie.querySelector('.callout-contenu')?.textContent?.trim()).toBe('Réponse')
    const deplie = rendre('> [!info]+ Ouvert\n> x').querySelector('details.callout')!
    expect(deplie.hasAttribute('open')).toBe(true)
  })

  it('encadrés imbriqués', () => {
    const el = rendre('> [!note] Externe\n> texte\n> > [!bug] Interne\n> > détail\n> fin')
    const externe = el.querySelector('.callout-note')!
    const interne = externe.querySelector('.callout-contenu .callout-bug')!
    expect(interne).not.toBeNull()
    expect(interne.querySelector('.callout-titre-texte')?.textContent).toBe('Interne')
    expect(externe.querySelector(':scope > .callout-contenu')?.textContent).toContain('fin')
  })

  it('une citation ordinaire reste une citation', () => {
    const el = rendre('> simple\n> [!note] pas en tête')
    expect(el.querySelector('blockquote')).not.toBeNull()
    expect(el.querySelector('.callout')).toBeNull()
  })

  it('aucune injection : le type ne devient jamais un attribut ni du HTML', () => {
    for (const md of [
      '> [!x" onclick="alert(1)] T\n> c',
      '> [!<img src=x onerror=alert(1)>] T',
      '> [!note"><script>alert(1)</script>] T',
      '> [!note] <img src=x onerror=alert(1)>\n> <script>alert(2)</script>',
      '> [!note-x onmouseover=alert(1)] T',
    ]) {
      const el = rendre(md)
      expect(el.querySelector('script, img, [onclick], [onerror], [onmouseover]')).toBeNull()
      for (const n of Array.from(el.querySelectorAll('[class]'))) {
        for (const c of Array.from(n.classList)) {
          if (c.startsWith('callout-')) {
            expect(['callout-titre', 'callout-titre-texte', 'callout-icone', 'callout-contenu', 'callout-repliable', ...TYPES_CALLOUT.map((t) => `callout-${t}`)]).toContain(c)
          }
        }
      }
    }
  })

  it('le titre accepte le Markdown en ligne, assaini', () => {
    const el = rendre('> [!note] Voir **ceci** et [lien](javascript:alert(1))\n> x')
    expect(el.querySelector('.callout-titre strong')?.textContent).toBe('ceci')
    expect(el.querySelector('a[href]')).toBeNull() // lien javascript: laissé en texte
  })

  it('lecture de l’en-tête', () => {
    expect(lireEnteteCallout('[!WARNING]- Titre ')).toEqual({ type: 'warning', repli: '-', titre: 'Titre' })
    expect(lireEnteteCallout('[!note]')).toEqual({ type: 'note', repli: '', titre: '' })
    expect(lireEnteteCallout('texte [!note]')).toBeNull()
    expect(lireEnteteCallout('[!]')).toBeNull()
  })
})
