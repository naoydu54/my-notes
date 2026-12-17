import { Dialogue } from './Dialogue'
import type { Titre } from './sommaire'
import { useT } from './i18n'

interface Props {
  titres: Titre[]
  onChoisir: (t: Titre, rang: number) => void
  onFermer: () => void
}

/** Liste des titres de la note ; un clic y mène. */
export function Sommaire({ titres, onChoisir, onFermer }: Props) {
  const min = Math.min(...titres.map((t) => t.niveau))
  const tr = useT()
  return (
    <Dialogue
      titre={tr('sommaire.titre')}
      onFermer={onFermer}
      actions={
        <button type="button" className="secondaire" onClick={onFermer}>
          {tr('commun.fermer')}
        </button>
      }
    >
      <ul className="liste-sommaire">
        {titres.map((t, i) => (
          <li key={`${t.ligne}-${i}`} className={`niveau-${Math.min(6, t.niveau - min + 1)}`}>
            <button type="button" className="choix" onClick={() => onChoisir(t, i)}>
              {t.texte}
            </button>
          </li>
        ))}
      </ul>
    </Dialogue>
  )
}
