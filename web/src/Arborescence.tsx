import { useEffect, useRef, useState, type DragEvent } from 'react'
import { Icone, type NomIcone } from './icones'
import type { Noeud } from './api'
import { depotPossible } from './arbre'
import { estMarkdown, parentDe, sansExtensionMd } from './chemins'
import { useT } from './i18n'

/** Type de donnée propre à l'application : les fichiers glissés depuis l'ordinateur ne sont pas concernés. */
const TYPE_GLISSE = 'application/x-notes-chemin'
/** Délai de survol avant de déplier un dossier fermé pendant un glisser. */
const DELAI_DEPLIER = 700

interface Props {
  racine: Noeud
  deplies: Set<string>
  ouvert: string | null
  dossierSel: string
  onBasculer: (chemin: string) => void
  onDeplier: (chemin: string) => void
  /** `nouvelOnglet` : Ctrl/Cmd + clic ou clic molette. */
  onOuvrir: (chemin: string, nouvelOnglet?: boolean) => void
  /** Double-clic sur un fichier : son onglet devient permanent (onglets façon VS Code). */
  onOuvrirPermanent?: (chemin: string) => void
  onMenu: (n: Noeud) => void
  /**
   * Glisser-déposer : mettre `source` dans `dossier`, éventuellement juste
   * avant ou après l'élément `position.reference` (ordre manuel).
   */
  onDeposer: (source: string, dossier: string, position?: Position) => void
}

export interface Position {
  reference: string
  avant: boolean
}

/** Où le dépôt aurait lieu : dans un dossier, ou avant/après un élément. */
interface Cible {
  dossier: string
  /** Chemin de l'élément de référence (dépôt avant/après), absent pour « dans le dossier ». */
  reference?: string
  avant?: boolean
}

interface Glisse {
  source: string | null
  cible: Cible | null
  setSource: (s: string | null) => void
  setCible: (c: Cible | null) => void
  /** Prend en charge un survol : renvoie vrai si le dépôt est accepté. */
  survoler: (e: DragEvent, c: Cible) => boolean
  deposer: (e: DragEvent, c: Cible) => void
}

/** Dépôt accepté ? Dans le même dossier, seul un changement de place a du sens. */
function acceptable(source: string, c: Cible): boolean {
  if (c.reference !== undefined && c.dossier === parentDe(source)) return c.reference !== source
  return depotPossible(source, c.dossier)
}

/** Pictogramme d'un fichier autre qu'une note. */
export function pictogrammeFichier(chemin: string): NomIcone {
  const c = chemin.toLowerCase()
  if (c.endsWith('.excalidraw')) return 'dessin'
  if (c.endsWith('.drawio.svg')) return 'diagramme'
  if (/\.(png|jpe?g|gif|webp|svg|avif|bmp)$/.test(c)) return 'image'
  return 'fichier'
}

const estNotreGlisse = (e: DragEvent) => e.dataTransfer.types.includes(TYPE_GLISSE)

export function Arborescence(p: Props) {
  const [source, setSource] = useState<string | null>(null)
  const [cible, setCible] = useState<Cible | null>(null)
  const t = useT()

  // Si le glisser se termine hors de la fenêtre, « dragend » remet tout à zéro.
  useEffect(() => {
    if (source === null) return
    const fin = () => {
      setSource(null)
      setCible(null)
    }
    window.addEventListener('dragend', fin)
    window.addEventListener('drop', fin)
    return () => {
      window.removeEventListener('dragend', fin)
      window.removeEventListener('drop', fin)
    }
  }, [source])

  const g: Glisse = {
    source,
    cible,
    setSource,
    setCible,
    survoler: (e, c) => {
      if (!estNotreGlisse(e) || source === null) return false
      e.preventDefault()
      e.stopPropagation()
      const ok = acceptable(source, c)
      e.dataTransfer.dropEffect = ok ? 'move' : 'none'
      setCible((avant) =>
        !ok ? null : avant && avant.dossier === c.dossier && avant.reference === c.reference && avant.avant === c.avant ? avant : c,
      )
      return ok
    },
    deposer: (e, c) => {
      if (!estNotreGlisse(e)) return
      e.preventDefault()
      e.stopPropagation()
      const s = source ?? e.dataTransfer.getData(TYPE_GLISSE)
      setSource(null)
      setCible(null)
      if (!s || !acceptable(s, c)) return
      p.onDeposer(s, c.dossier, c.reference !== undefined ? { reference: c.reference, avant: c.avant ?? true } : undefined)
    },
  }

  const enfants = p.racine.enfants ?? []
  return (
    <div
      className={`zone-arbre${cible?.dossier === '' && cible.reference === undefined ? ' cible-depot' : ''}`}
      onDragOver={(e) => g.survoler(e, { dossier: '' })}
      onDragLeave={(e) => {
        if (!e.currentTarget.contains(e.relatedTarget as Node | null)) setCible(null)
      }}
      onDrop={(e) => g.deposer(e, { dossier: '' })}
    >
      {enfants.length === 0 ? (
        <p className="discret vide">{t('arbre.vide')}</p>
      ) : (
        <ul className="arbre">
          {enfants.map((n) => (
            <Element key={n.chemin} n={n} p={p} g={g} />
          ))}
        </ul>
      )}
      {source !== null && parentDe(source) !== '' && (
        <p className="aide-depot discret">{t('arbre.deposerRacine')}</p>
      )}
    </div>
  )
}

function Element({ n, p, g }: { n: Noeud; p: Props; g: Glisse }) {
  const t = useT()
  const dossier = n.type === 'dossier'
  const deplie = dossier && p.deplies.has(n.chemin)
  const actif = !dossier && p.ouvert === n.chemin
  const libelle = !dossier && estMarkdown(n.chemin) ? sansExtensionMd(n.nom) : n.nom
  const parent = parentDe(n.chemin)
  /**
   * Zone survolée : haut de la ligne = avant, bas = après ; pour un dossier,
   * le milieu = dedans (et le bas aussi s'il est déplié, ses enfants suivant).
   */
  const cibleSous = (e: DragEvent): Cible => {
    const r = e.currentTarget.getBoundingClientRect()
    const y = (e.clientY - r.top) / Math.max(1, r.height)
    if (!dossier) return { dossier: parent, reference: n.chemin, avant: y < 0.5 }
    if (y < 0.25) return { dossier: parent, reference: n.chemin, avant: true }
    if (y > 0.75 && !deplie) return { dossier: parent, reference: n.chemin, avant: false }
    return { dossier: n.chemin }
  }
  const dedans = dossier && g.cible?.dossier === n.chemin && g.cible.reference === undefined
  const insertion = g.cible?.reference === n.chemin ? (g.cible.avant ? 'insertion-avant' : 'insertion-apres') : null
  const minuterie = useRef<ReturnType<typeof setTimeout> | null>(null)

  const arreterMinuterie = () => {
    if (minuterie.current) clearTimeout(minuterie.current)
    minuterie.current = null
  }
  useEffect(() => arreterMinuterie, [])

  const classes = [
    'ligne',
    actif && 'actif',
    dossier && p.dossierSel === n.chemin && 'dossier-sel',
    dedans && 'cible-depot',
    insertion,
    g.source === n.chemin && 'en-glisse',
  ]
    .filter(Boolean)
    .join(' ')

  return (
    <li className={dedans ? 'dossier-cible' : undefined}>
      <div
        className={classes}
        draggable
        onDragStart={(e) => {
          e.dataTransfer.setData(TYPE_GLISSE, n.chemin)
          e.dataTransfer.setData('text/plain', libelle)
          e.dataTransfer.effectAllowed = 'move'
          g.setSource(n.chemin)
        }}
        onDragEnd={() => {
          arreterMinuterie()
          g.setSource(null)
          g.setCible(null)
        }}
        onDragOver={(e) => {
          const c = cibleSous(e)
          const ok = g.survoler(e, c)
          // Un dossier fermé survolé un moment (au milieu) s'ouvre, pour atteindre ses sous-dossiers.
          if (!(ok && c.reference === undefined)) arreterMinuterie()
          else if (dossier && !deplie && !minuterie.current) {
            minuterie.current = setTimeout(() => {
              minuterie.current = null
              p.onDeplier(n.chemin)
            }, DELAI_DEPLIER)
          }
        }}
        onDragLeave={arreterMinuterie}
        onDrop={(e) => {
          arreterMinuterie()
          g.deposer(e, cibleSous(e))
        }}
      >
        <button
          type="button"
          className={`element ${dossier ? 'est-dossier' : 'est-fichier'}`}
          onClick={(e) => (dossier ? p.onBasculer(n.chemin) : p.onOuvrir(n.chemin, e.ctrlKey || e.metaKey))}
          onMouseDown={(e) => {
            if (e.button === 1 && !dossier) e.preventDefault()
          }}
          onAuxClick={(e) => {
            if (e.button === 1 && !dossier) p.onOuvrir(n.chemin, true)
          }}
          onDoubleClick={() => {
            if (!dossier) p.onOuvrirPermanent?.(n.chemin)
          }}
          title={n.chemin}
          aria-expanded={dossier ? deplie : undefined}
          aria-current={actif ? 'page' : undefined}
        >
          <span className="pictogramme" aria-hidden="true">
            {dossier ? (
              <Icone nom={deplie ? 'chevron-bas' : 'chevron-droite'} taille={16} />
            ) : estMarkdown(n.chemin) ? null : (
              <Icone nom={pictogrammeFichier(n.chemin)} taille={15} />
            )}
          </span>
          <span className="nom">{libelle}</span>
        </button>
        <button
          type="button"
          className="plus"
          aria-label={t('arbre.actionsPour', { nom: libelle })}
          data-infobulle={t('arbre.actions')}
          onClick={() => p.onMenu(n)}
        >
          <Icone nom="plus-horizontal" />
        </button>
      </div>
      {deplie && n.enfants && n.enfants.length > 0 && (
        <ul>
          {n.enfants.map((e) => (
            <Element key={e.chemin} n={e} p={p} g={g} />
          ))}
        </ul>
      )}
    </li>
  )
}
