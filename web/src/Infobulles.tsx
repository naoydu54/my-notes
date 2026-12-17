// Infobulles des boutons-icônes : un petit libellé stylé qui apparaît au survol
// (souris) ou au focus clavier de tout élément portant `data-infobulle`.
// Un seul élément flottant (position fixe, bornée à la fenêtre) : jamais coupé
// par une zone qui défile. Rien au toucher (aucune infobulle gênante sur
// téléphone ou tablette). Purement visuel (aria-hidden) : le libellé accessible
// reste l'aria-label du bouton.

import { useEffect, useRef } from 'react'

const DELAI_SURVOL_MS = 450
const MARGE = 6

/** Place la bulle sous l'élément (ou au-dessus s'il n'y a pas la place), dans la fenêtre. */
function placer(bulle: HTMLElement, cible: Element) {
  const r = cible.getBoundingClientRect()
  const b = bulle.getBoundingClientRect()
  const largeur = window.innerWidth
  const hauteur = window.innerHeight
  let haut = r.bottom + MARGE
  if (haut + b.height > hauteur - 4) haut = r.top - MARGE - b.height
  let gauche = r.left + r.width / 2 - b.width / 2
  gauche = Math.max(4, Math.min(gauche, largeur - b.width - 4))
  bulle.style.top = `${Math.max(4, haut)}px`
  bulle.style.left = `${gauche}px`
}

export function Infobulles() {
  const bulle = useRef<HTMLDivElement>(null)

  useEffect(() => {
    const el = bulle.current
    if (!el) return
    let minuteur: ReturnType<typeof setTimeout> | null = null
    let cible: Element | null = null
    /** Élément sur lequel on vient d'appuyer : pas d'infobulle tant que le pointeur y reste. */
    let ignore: Element | null = null

    const cacher = () => {
      if (minuteur) clearTimeout(minuteur)
      minuteur = null
      cible = null
      el.classList.remove('visible')
    }
    const montrer = (c: Element) => {
      const texte = c.getAttribute('data-infobulle')
      if (!texte || !c.isConnected) return
      cible = c
      el.textContent = texte
      el.classList.add('visible')
      placer(el, c)
    }
    const chercher = (t: EventTarget | null) =>
      t instanceof Element ? t.closest('[data-infobulle]') : null

    const survol = (e: PointerEvent) => {
      if (e.pointerType !== 'mouse') return
      const c = chercher(e.target)
      if (c === cible) return
      cacher()
      if (c !== ignore) ignore = null
      if (!c || c === ignore) return
      cible = c
      minuteur = setTimeout(() => montrer(c), DELAI_SURVOL_MS)
    }
    const sortie = (e: PointerEvent) => {
      if (!cible) return
      const vers = e.relatedTarget
      if (vers instanceof Node && cible.contains(vers)) return
      cacher()
    }
    const focus = (e: FocusEvent) => {
      const c = chercher(e.target)
      // Focus clavier seulement (pas après un appui au doigt ou un clic).
      if (c && e.target instanceof Element && e.target.matches(':focus-visible')) {
        cacher()
        montrer(c)
      }
    }
    const appui = (e: PointerEvent) => {
      ignore = chercher(e.target)
      cacher()
    }
    const touche = (e: KeyboardEvent) => {
      if (e.key === 'Escape') cacher()
    }
    document.addEventListener('pointermove', survol, { passive: true })
    document.addEventListener('pointerout', sortie)
    document.addEventListener('pointerdown', appui, true)
    document.addEventListener('focusin', focus)
    document.addEventListener('focusout', cacher)
    document.addEventListener('keydown', touche, true)
    window.addEventListener('scroll', cacher, true)
    window.addEventListener('blur', cacher)
    return () => {
      cacher()
      document.removeEventListener('pointermove', survol)
      document.removeEventListener('pointerout', sortie)
      document.removeEventListener('pointerdown', appui, true)
      document.removeEventListener('focusin', focus)
      document.removeEventListener('focusout', cacher)
      document.removeEventListener('keydown', touche, true)
      window.removeEventListener('scroll', cacher, true)
      window.removeEventListener('blur', cacher)
    }
  }, [])

  return <div className="infobulle" ref={bulle} aria-hidden="true" />
}
