import { useState, type DragEvent, type KeyboardEvent } from 'react'
import { pictogrammeFichier } from './Arborescence'
import { estMarkdown, nomDe, sansExtensionMd } from './chemins'
import { BoutonIcone, Icone } from './icones'
import { useT } from './i18n'
import type { Panneau } from './ongletsNotes'

/** Type de donnée du glisser d'un onglet (distinct de celui de l'arborescence). */
export const TYPE_ONGLET = 'application/x-notes-onglet'

export const libelleOnglet = (chemin: string) => (estMarkdown(chemin) ? sansExtensionMd(nomDe(chemin)) : nomDe(chemin))

interface Props {
  panneau: Panneau
  /** Panneau actif (celui qui reçoit les ouvertures). */
  actif: boolean
  onActiver: (onglet: string) => void
  onFermer: (onglet: string) => void
  /** Double-clic sur un onglet d'aperçu (italique) : il devient permanent. */
  onEpingler?: (onglet: string) => void
  /** Dépôt d'un onglet glissé dans cette barre, à la position `index`. */
  onDeposer: (onglet: string, index: number) => void
  onDebutGlisse: (onglet: string) => void
  onFinGlisse: () => void
  /** Bouton « Scinder » (vue partagée) : absent sur téléphone ou s'il y a déjà deux panneaux. */
  onScinder?: () => void
}

const estOnglet = (e: DragEvent) => e.dataTransfer.types.includes(TYPE_ONGLET)

/** Barre d'onglets d'un panneau : onglet actif, fermeture (✕, clic molette), réordonnancement par glisser. */
export function BarreOnglets({ panneau, actif, onActiver, onFermer, onEpingler, onDeposer, onDebutGlisse, onFinGlisse, onScinder }: Props) {
  const t = useT()
  const [insertion, setInsertion] = useState<number | null>(null)

  /** Flèches, Début, Fin : d'un onglet à l'autre ; Suppr ferme l'onglet. */
  const surTouche = (e: KeyboardEvent<HTMLButtonElement>, i: number) => {
    const n = panneau.onglets.length
    let j: number | null = null
    if (e.key === 'ArrowRight') j = (i + 1) % n
    else if (e.key === 'ArrowLeft') j = (i - 1 + n) % n
    else if (e.key === 'Home') j = 0
    else if (e.key === 'End') j = n - 1
    else if (e.key === 'Delete') {
      e.preventDefault()
      onFermer(panneau.onglets[i]!.id)
      return
    }
    if (j === null) return
    e.preventDefault()
    const o = panneau.onglets[j]!
    onActiver(o.id)
    document.getElementById(`onglet-${o.id}`)?.focus()
  }

  const indexSous = (e: DragEvent<HTMLElement>, i: number) => {
    const r = e.currentTarget.getBoundingClientRect()
    return e.clientX < r.left + r.width / 2 ? i : i + 1
  }

  const deposer = (e: DragEvent, index: number) => {
    if (!estOnglet(e)) return
    e.preventDefault()
    e.stopPropagation()
    setInsertion(null)
    const id = e.dataTransfer.getData(TYPE_ONGLET)
    if (id) onDeposer(id, index)
  }

  return (
    <div
      className={`barre-onglets${actif ? ' panneau-actif' : ''}`}
      onDragOver={(e) => {
        if (!estOnglet(e)) return
        e.preventDefault()
        e.dataTransfer.dropEffect = 'move'
        if (e.target === e.currentTarget) setInsertion(panneau.onglets.length)
      }}
      onDragLeave={(e) => {
        if (!e.currentTarget.contains(e.relatedTarget as Node | null)) setInsertion(null)
      }}
      onDrop={(e) => deposer(e, panneau.onglets.length)}
    >
      <div className="liste-onglets" role="tablist" aria-label={t('onglets.titre')}>
        {panneau.onglets.map((o, i) => {
          const choisi = o.id === panneau.actif
          const nom = libelleOnglet(o.chemin)
          const classes = ['onglet', choisi && 'choisi', o.temporaire && 'temporaire', insertion === i && 'insertion-avant', insertion === i + 1 && i === panneau.onglets.length - 1 && 'insertion-apres']
            .filter(Boolean)
            .join(' ')
          return (
            <div
              key={o.id}
              className={classes}
              draggable
              onDragStart={(e) => {
                e.dataTransfer.setData(TYPE_ONGLET, o.id)
                e.dataTransfer.setData('text/plain', nom)
                e.dataTransfer.effectAllowed = 'move'
                onDebutGlisse(o.id)
              }}
              onDragEnd={() => {
                setInsertion(null)
                onFinGlisse()
              }}
              onDragOver={(e) => {
                if (!estOnglet(e)) return
                e.preventDefault()
                e.stopPropagation()
                e.dataTransfer.dropEffect = 'move'
                setInsertion(indexSous(e, i))
              }}
              onDrop={(e) => deposer(e, indexSous(e, i))}
              onMouseDown={(e) => {
                // Clic molette : pas de défilement automatique.
                if (e.button === 1) e.preventDefault()
              }}
              onAuxClick={(e) => {
                if (e.button === 1) {
                  e.preventDefault()
                  onFermer(o.id)
                }
              }}
            >
              <button
                type="button"
                role="tab"
                id={`onglet-${o.id}`}
                className="titre-onglet"
                aria-selected={choisi}
                tabIndex={choisi ? 0 : -1}
                data-infobulle={o.temporaire ? `${o.chemin} · ${t('onglets.apercu')}` : o.chemin}
                onClick={() => onActiver(o.id)}
                onDoubleClick={() => {
                  if (o.temporaire) onEpingler?.(o.id)
                }}
                onKeyDown={(e) => surTouche(e, i)}
              >
                {!estMarkdown(o.chemin) && <Icone nom={pictogrammeFichier(o.chemin)} taille={15} />}
                <span className="nom-onglet">{nom}</span>
              </button>
              <button
                type="button"
                className="fermer-onglet"
                aria-label={t('onglets.fermerNom', { nom })}
                data-infobulle={t('onglets.fermer')}
                tabIndex={choisi ? 0 : -1}
                onClick={() => onFermer(o.id)}
              >
                <Icone nom="fermer" taille={14} />
              </button>
            </div>
          )
        })}
      </div>
      {onScinder && (
        <BoutonIcone icone="scinder" libelle={t('onglets.scinder')} className="scinder-onglets" onClick={onScinder} />
      )}
    </div>
  )
}
