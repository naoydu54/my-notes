import { useEffect, useRef, useState } from 'react'
import { Icone } from './icones'
import { listerEtiquettes, rechercher, type Etiquette, type ResultatRecherche } from './api'
import { estMarkdown, parentDe, sansExtensionMd } from './chemins'
import {
  dateRelative,
  effacerFiltre,
  estTri,
  FILTRES_VIDES,
  filtresActifs,
  LIBELLES_TRI,
  parametresRecherche,
  rechercheLancable,
  trierParNom,
  type FiltresRecherche,
} from './rechercheFiltres'
import { formaterDate, useLangue, useT } from './i18n'

interface Props {
  /** `nouvelOnglet` : Ctrl/Cmd + clic ou clic molette sur un résultat. */
  onOuvrir: (chemin: string, nouvelOnglet?: boolean) => void
  /** Dossiers existants (sans la racine), pour le filtre « Dans le dossier ». */
  dossiers: readonly string[]
}

/** Champ de recherche de la barre du haut, avec ses filtres et la liste des résultats en dessous. */
export function Recherche({ onOuvrir, dossiers }: Props) {
  const [q, setQ] = useState('')
  const [filtres, setFiltres] = useState<FiltresRecherche>(FILTRES_VIDES)
  const [panneau, setPanneau] = useState(false)
  const [etiquettes, setEtiquettes] = useState<Etiquette[] | null>(null)
  const [resultats, setResultats] = useState<ResultatRecherche[] | null>(null)
  const [erreur, setErreur] = useState('')
  const [visible, setVisible] = useState(false)
  const numero = useRef(0)
  const liste = useRef<HTMLUListElement>(null)
  const racine = useRef<HTMLDivElement>(null)
  const t = useT()
  const langue = useLangue()

  useEffect(() => {
    const n = ++numero.current
    if (!rechercheLancable(q, filtres)) {
      setResultats(null)
      setErreur('')
      return
    }
    setResultats(null)
    // Anti-rebond, puis annulation de la requête précédente dès que le terme
    // ou un filtre change : le serveur n'exécute qu'une recherche à la fois.
    const annulation = new AbortController()
    const minuteur = setTimeout(() => {
      rechercher(q.trim(), undefined, annulation.signal, parametresRecherche(q, filtres))
        .then((r) => {
          if (n !== numero.current) return
          setResultats(r)
          setErreur('')
        })
        .catch((e: unknown) => {
          if (annulation.signal.aborted || n !== numero.current) return
          setErreur(e instanceof Error ? e.message : String(e))
        })
    }, 250)
    return () => {
      clearTimeout(minuteur)
      annulation.abort()
    }
  }, [q, filtres])

  // Liste des étiquettes, relue à chaque ouverture du panneau.
  useEffect(() => {
    if (!panneau) return
    let annule = false
    listerEtiquettes()
      .then((e) => {
        if (!annule) setEtiquettes(e)
      })
      .catch(() => {
        if (!annule) setEtiquettes((x) => x ?? [])
      })
    return () => {
      annule = true
    }
  }, [panneau])

  const fermer = () => setVisible(false)

  // Fermeture quand on clique ou passe le focus ailleurs. Pas de voile plein écran :
  // le clic atteint directement ce qui est visé (ex. « Aujourd'hui » en un seul clic).
  useEffect(() => {
    if (!visible) return
    const dehors = (e: Event) => {
      const cible = e.target
      if (cible instanceof Node && racine.current?.contains(cible)) return
      setVisible(false)
    }
    document.addEventListener('pointerdown', dehors, true)
    document.addEventListener('focusin', dehors, true)
    return () => {
      document.removeEventListener('pointerdown', dehors, true)
      document.removeEventListener('focusin', dehors, true)
    }
  }, [visible])
  const terme = q.trim()
  const actifs = filtresActifs(filtres)
  const lancable = rechercheLancable(q, filtres)
  const maintenant = new Date()
  const affiches = resultats && (filtres.tri === 'nom' ? trierParNom(resultats, langue) : resultats)
  const modifier = (m: Partial<FiltresRecherche>) => setFiltres((f) => ({ ...f, ...m }))
  // Une étiquette ou un dossier choisi qui n'existe plus reste proposé (sinon le choix serait invisible).
  const optionsDossiers = filtres.dossier && !dossiers.includes(filtres.dossier) ? [filtres.dossier, ...dossiers] : dossiers
  const nomsEtiquettes = (etiquettes ?? []).map((e) => e.nom)
  const optionsEtiquettes =
    filtres.etiquette && !nomsEtiquettes.some((n) => n.toLowerCase() === filtres.etiquette.toLowerCase())
      ? [filtres.etiquette, ...nomsEtiquettes]
      : nomsEtiquettes

  return (
    <div className="recherche" ref={racine}>
      <div className="champ-recherche">
        <input
          id="champ-recherche"
          type="search"
          title={t('recherche.titreChamp')}
          placeholder={t('recherche.placeholder')}
          aria-label={t('recherche.ariaChamp')}
          enterKeyHint="search"
          autoComplete="off"
          autoCorrect="off"
          spellCheck={false}
          value={q}
          onChange={(e) => {
            setQ(e.target.value)
            setVisible(true)
          }}
          onFocus={() => setVisible(true)}
          onKeyDown={(e) => {
            if (e.key === 'Escape') {
              setQ('')
              setPanneau(false)
              fermer()
            } else if (e.key === 'Enter' && visible && affiches && affiches.length > 0) {
              // Entrée : ouvre le premier résultat.
              e.preventDefault()
              fermer()
              onOuvrir(affiches[0]!.chemin)
            } else if (e.key === 'ArrowDown' && visible) {
              // Flèche bas : passe dans la liste des résultats.
              const premier = liste.current?.querySelector<HTMLButtonElement>('button.resultat')
              if (premier) {
                e.preventDefault()
                premier.focus()
              }
            }
          }}
        />
        <button
          type="button"
          className={`secondaire bouton-filtres${actifs.length > 0 ? ' actif' : ''}`}
          aria-expanded={panneau && visible}
          aria-controls="panneau-filtres"
          data-infobulle={t('recherche.filtres')}
          aria-label={actifs.length > 0 ? t('recherche.filtresActifsNombre', { n: actifs.length }) : t('recherche.filtres')}
          onClick={() => {
            const ouvrir = !(panneau && visible)
            setPanneau(ouvrir)
            setVisible(true)
          }}
        >
          <Icone nom="filtres" />
          {actifs.length > 0 && <span className="nombre-filtres">{actifs.length}</span>}
        </button>
      </div>
      {visible && (terme.length > 0 || panneau || actifs.length > 0) && (
        <>
          <div className="resultats" role="region" aria-label={t('recherche.resultats')}>
            {panneau && (
              <div className="panneau-filtres" id="panneau-filtres">
                <label>
                  <span>{t('recherche.dansDossier')}</span>
                  <select value={filtres.dossier} onChange={(e) => modifier({ dossier: e.target.value })}>
                    <option value="">{t('recherche.partout')}</option>
                    {optionsDossiers.map((d) => (
                      <option key={d} value={d}>
                        {d}
                      </option>
                    ))}
                  </select>
                </label>
                <label>
                  <span>{t('recherche.etiquette')}</span>
                  <select value={filtres.etiquette} onChange={(e) => modifier({ etiquette: e.target.value })}>
                    <option value="">{etiquettes === null ? t('commun.chargement') : t('recherche.toutes')}</option>
                    {optionsEtiquettes.map((n) => (
                      <option key={n} value={n}>
                        #{n}
                      </option>
                    ))}
                  </select>
                </label>
                <label>
                  <span>{t('recherche.trierPar')}</span>
                  <select
                    value={filtres.tri}
                    onChange={(e) => {
                      if (estTri(e.target.value)) modifier({ tri: e.target.value })
                    }}
                  >
                    {Object.entries(LIBELLES_TRI).map(([v, l]) => (
                      <option key={v} value={v}>
                        {t(l)}
                      </option>
                    ))}
                  </select>
                </label>
              </div>
            )}
            {actifs.length > 0 && (
              <div className="filtres-actifs" aria-label={t('recherche.filtresActifs')}>
                {actifs.map((a) => (
                  <button
                    key={a.cle}
                    type="button"
                    className="secondaire puce-filtre"
                    title={t('recherche.retirerCeFiltre')}
                    aria-label={t('recherche.retirerFiltre', { filtre: a.libelle })}
                    onClick={() => setFiltres((f) => effacerFiltre(f, a.cle))}
                  >
                    {a.libelle} <Icone nom="fermer" taille={14} />
                  </button>
                ))}
                {actifs.length > 1 && (
                  <button type="button" className="lien" onClick={() => setFiltres(FILTRES_VIDES)}>
                    {t('recherche.toutEffacer')}
                  </button>
                )}
              </div>
            )}
            {!lancable ? (
              terme.length > 0 ? (
                <p className="discret">{t('recherche.deuxCaracteres')}</p>
              ) : (
                <p className="discret">{t('recherche.tapez')}</p>
              )
            ) : erreur ? (
              <p className="erreur">{erreur}</p>
            ) : resultats === null ? (
              <p className="discret">{t('recherche.enCours')}</p>
            ) : resultats.length === 0 ? (
              <p className="discret">{t('recherche.aucunResultat')}</p>
            ) : (
              <ul
                ref={liste}
                onKeyDown={(e) => {
                  // Flèches haut/bas : d'un résultat à l'autre (haut depuis le premier : retour au champ).
                  if (e.key !== 'ArrowDown' && e.key !== 'ArrowUp') return
                  const boutons = [...(liste.current?.querySelectorAll<HTMLButtonElement>('button.resultat') ?? [])]
                  const i = boutons.indexOf(document.activeElement as HTMLButtonElement)
                  if (i < 0) return
                  e.preventDefault()
                  if (e.key === 'ArrowDown') boutons[Math.min(i + 1, boutons.length - 1)]?.focus()
                  else if (i === 0) document.getElementById('champ-recherche')?.focus()
                  else boutons[i - 1]?.focus()
                }}
              >
                {(affiches ?? []).map((r) => (
                  <li key={r.chemin}>
                    <button
                      type="button"
                      className="resultat"
                      onClick={(e) => {
                        fermer()
                        onOuvrir(r.chemin, e.ctrlKey || e.metaKey)
                      }}
                      onMouseDown={(e) => {
                        if (e.button === 1) e.preventDefault()
                      }}
                      onAuxClick={(e) => {
                        if (e.button !== 1) return
                        fermer()
                        onOuvrir(r.chemin, true)
                      }}
                    >
                      <span className="nom-resultat">{estMarkdown(r.chemin) ? sansExtensionMd(r.nom) : r.nom}</span>
                      {(parentDe(r.chemin) || (filtres.tri === 'date' && r.modifie)) && (
                        <span className="discret dossier-resultat">
                          {parentDe(r.chemin)}
                          {parentDe(r.chemin) && filtres.tri === 'date' && r.modifie ? ' · ' : ''}
                          {filtres.tri === 'date' && r.modifie && (
                            <time dateTime={r.modifie} title={t('recherche.modifieLe', { date: formaterDate(r.modifie, { dateStyle: 'medium', timeStyle: 'short' }) })}>
                              {dateRelative(r.modifie, maintenant)}
                            </time>
                          )}
                        </span>
                      )}
                      {r.extraits.map((x) => (
                        <span key={x.ligne} className="extrait">
                          <span className="discret">{t('recherche.ligne', { ligne: String(x.ligne) })}</span> {x.texte}
                        </span>
                      ))}
                    </button>
                  </li>
                ))}
              </ul>
            )}
          </div>
        </>
      )}
    </div>
  )
}
