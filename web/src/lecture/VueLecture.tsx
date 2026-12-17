import { useEffect, useRef, type RefObject } from 'react'
import { lireFichier, resoudreLiens } from '../api'
import { useThemeAffiche } from '../apparence'
import { afficherNote } from './integrations'
import { defilementPourLigne } from './positionLecture'
import { t, useLangue } from '../i18n'

interface Props {
  /** Note affichée (pour résoudre ses liens). */
  chemin: string
  texte: string
  /** Ouvre un fichier existant dans l'application. */
  onOuvrir: (chemin: string) => void
  /** Ctrl/Cmd + clic ou clic molette sur un lien de note : nouvel onglet de l'application (sinon : du navigateur). */
  onOuvrirNouvelOnglet?: (chemin: string) => void
  /** Lien vers une note absente : propose de la créer. */
  onLienAbsent: (cible: string) => void
  /** Clic sur une case à cocher : `ligne` = ligne source (1 = première), `cochee` = état voulu. Sans lui, cases inactives. */
  onCase?: (ligne: number, cochee: boolean) => void
  /** Clic sur une étiquette (#mot). */
  onEtiquette?: (nom: string) => void
  /** Reçoit l'élément du contenu rendu (sommaire). */
  conteneurRef?: RefObject<HTMLDivElement | null>
  /** Appelé quand le rendu (intégrations comprises) est terminé (impression). */
  onRendu?: () => void
  /** Aperçus des dessins sur fond clair quel que soit le thème (impression, PDF). */
  clair?: boolean
  /** Défilement à retrouver une fois le premier rendu terminé (retour d'un dessin…). */
  defilementInitial?: number
  /**
   * Ligne source (1 = première) à amener en haut une fois le premier rendu terminé
   * (passage depuis l'éditeur) ; prime sur defilementInitial.
   */
  ligneInitiale?: number
  /** Appelé quand l'utilisateur fait défiler la note (position à mémoriser). */
  onDefilement?: (haut: number) => void
}

/**
 * Remet le défilement à `haut`, puis encore à chaque image chargée pendant
 * quelques secondes (leur hauteur n'est connue qu'au chargement), tant que
 * l'utilisateur n'a pas fait défiler lui-même.
 */
function restaurerDefilement(el: HTMLElement, cible: number | (() => number | null)) {
  const valeur = () => (typeof cible === 'number' ? cible : cible())
  const premier = valeur()
  if (premier !== null) el.scrollTop = premier
  const fin = Date.now() + 4000
  const arreter = () => {
    el.removeEventListener('load', reprendre, true)
    for (const t of ['wheel', 'touchstart', 'keydown', 'pointerdown'] as const) el.removeEventListener(t, arreter)
  }
  function reprendre() {
    if (Date.now() > fin || !el.isConnected) arreter()
    else {
      const haut = valeur()
      if (haut !== null) el.scrollTop = haut
    }
  }
  el.addEventListener('load', reprendre, true)
  for (const t of ['wheel', 'touchstart', 'keydown', 'pointerdown'] as const) el.addEventListener(t, arreter, { passive: true })
  setTimeout(arreter, 4000)
}

const lire = async (chemin: string) => {
  const f = await lireFichier(chemin)
  if (!f.modifiable) throw new Error(t('lecture.fichierNonUtf8'))
  return f.contenu
}

const apercuDessin = (sombre: boolean) => async (contenu: string) => {
  const { creerApercu } = await import('../dessin/apercu')
  return creerApercu(contenu, sombre)
}

/** Vue lecture d'une note : Markdown rendu et assaini, liens et intégrations actifs. */
export function VueLecture({
  chemin,
  texte,
  onOuvrir,
  onOuvrirNouvelOnglet,
  onLienAbsent,
  onCase,
  onEtiquette,
  conteneurRef,
  onRendu,
  clair = false,
  defilementInitial,
  ligneInitiale,
  onDefilement,
}: Props) {
  const conteneurLocal = useRef<HTMLDivElement>(null)
  const conteneur = conteneurRef ?? conteneurLocal
  const rappels = useRef({ onOuvrir, onOuvrirNouvelOnglet, onLienAbsent, onCase, onEtiquette, onRendu, onDefilement })
  rappels.current = { onOuvrir, onOuvrirNouvelOnglet, onLienAbsent, onCase, onEtiquette, onRendu, onDefilement }
  const defilement = useRef<HTMLDivElement>(null)
  // Défilement initial appliqué une seule fois, après le premier rendu complet.
  const aRestaurer = useRef(defilementInitial)
  const ligneARestaurer = useRef(ligneInitiale)
  const casesActives = onCase !== undefined
  // Changement de thème : les aperçus des dessins sont refaits dans les bonnes couleurs.
  const sombre = useThemeAffiche().sombre && !clair
  // Changement de langue : rendu refait (infobulles, textes des intégrations).
  const langue = useLangue()

  useEffect(() => {
    const el = conteneur.current
    if (!el) return
    let annule = false
    const nettoyages: (() => void)[] = []
    void afficherNote(el, texte, {
      depuis: chemin,
      profondeur: 0,
      ancetres: new Set([chemin]),
      lire,
      resoudre: resoudreLiens,
      apercuDessin: apercuDessin(sombre),
      estAnnule: () => annule,
      nettoyages,
      options: { lignesSource: casesActives },
    })
      .catch(() => {})
      .then(() => {
        if (annule) return
        const haut = aRestaurer.current
        const ligne = ligneARestaurer.current
        aRestaurer.current = undefined
        ligneARestaurer.current = undefined
        const d = defilement.current
        if (d && ligne !== undefined) restaurerDefilement(d, () => defilementPourLigne(d, ligne))
        else if (haut !== undefined && d) restaurerDefilement(d, haut)
        rappels.current.onRendu?.()
      })
    return () => {
      annule = true
      for (const f of nettoyages) f()
    }
  }, [chemin, texte, casesActives, conteneur, sombre, langue])

  const activer = (cible: EventTarget | null, e: { preventDefault: () => void; ctrlKey: boolean; metaKey: boolean }) => {
    const el = conteneur.current
    if (!el || !(cible instanceof Element)) return
    const caseT = cible.closest<HTMLElement>('.case-tache[data-ligne]')
    if (caseT && el.contains(caseT)) {
      e.preventDefault()
      const ligne = Number(caseT.dataset.ligne)
      if (Number.isInteger(ligne) && ligne > 0) {
        rappels.current.onCase?.(ligne, !caseT.classList.contains('cochee'))
      }
      return
    }
    const etiquette = cible.closest<HTMLElement>('.etiquette[data-etiquette]')
    if (etiquette && el.contains(etiquette) && rappels.current.onEtiquette) {
      e.preventDefault()
      rappels.current.onEtiquette(etiquette.dataset.etiquette ?? '')
      return
    }
    const renvoi = cible.closest<HTMLElement>('[data-renvoi]')
    if (renvoi) {
      e.preventDefault()
      const id = renvoi.dataset.renvoi ?? ''
      const note = Array.from(el.querySelectorAll<HTMLElement>('li[data-note]')).find((li) => li.dataset.note === id)
      note?.scrollIntoView({ block: 'center' })
      return
    }
    const lien = cible.closest<HTMLElement>('a.lien-interne')
    if (!lien || !el.contains(lien)) return
    if (lien.dataset.titre !== undefined) {
      e.preventDefault()
      const voulu = lien.dataset.titre.trim().toLowerCase()
      const titre = Array.from(el.querySelectorAll<HTMLElement>('h1, h2, h3, h4, h5, h6')).find(
        (h) => (h.textContent ?? '').trim().toLowerCase() === voulu,
      )
      titre?.scrollIntoView({ block: 'start' })
      return
    }
    // Ctrl/Cmd + clic sur un lien résolu : nouvel onglet de l'application si les onglets
    // sont activés, sinon nouvel onglet du navigateur (comportement par défaut).
    if (lien.dataset.chemin && (e.ctrlKey || e.metaKey)) {
      const nouvel = rappels.current.onOuvrirNouvelOnglet
      if (nouvel) {
        e.preventDefault()
        nouvel(lien.dataset.chemin)
      }
      return
    }
    e.preventDefault()
    if (lien.dataset.chemin) rappels.current.onOuvrir(lien.dataset.chemin)
    else if (lien.dataset.cible) rappels.current.onLienAbsent(lien.dataset.cible)
  }

  return (
    <div
      className="lecture"
      ref={defilement}
      onScroll={(e) => rappels.current.onDefilement?.(e.currentTarget.scrollTop)}
      onClick={(e) => activer(e.target, e)}
      onMouseDown={(e) => {
        // Clic molette sur un lien de note : pas de défilement automatique.
        if (e.button === 1 && rappels.current.onOuvrirNouvelOnglet && e.target instanceof Element && e.target.closest('a.lien-interne[data-chemin]')) {
          e.preventDefault()
        }
      }}
      onAuxClick={(e) => {
        if (e.button !== 1 || !(e.target instanceof Element)) return
        const lien = e.target.closest<HTMLElement>('a.lien-interne[data-chemin]')
        const nouvel = rappels.current.onOuvrirNouvelOnglet
        if (!lien || !nouvel || !conteneur.current?.contains(lien)) return
        e.preventDefault()
        nouvel(lien.dataset.chemin ?? '')
      }}
      onKeyDown={(e) => {
        if (!(e.target instanceof HTMLElement)) return
        const role = e.target.getAttribute('role')
        if ((e.key === 'Enter' && role === 'link') || ((e.key === ' ' || e.key === 'Enter') && role === 'checkbox')) {
          activer(e.target, e)
        }
      }}
    >
      <div className="contenu-lecture" ref={conteneur} />
    </div>
  )
}
