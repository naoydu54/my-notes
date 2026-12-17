import { describe, expect, it } from 'vitest'
import { extraireTitres } from './sommaire'

describe('sommaire', () => {
  it('titres # avec leur ligne', () => {
    expect(extraireTitres('# Un\ntexte\n## Deux ##\n\n###### Six')).toEqual([
      { niveau: 1, texte: 'Un', ligne: 1 },
      { niveau: 2, texte: 'Deux', ligne: 3 },
      { niveau: 6, texte: 'Six', ligne: 5 },
    ])
  })
  it('ignore les blocs de code, le frontmatter et les étiquettes', () => {
    const t = '---\ntitre: x\n# pas un titre\n---\n```\n# code\n```\n~~~~\n# code\n```\n~~~~\n#etiquette\n# Vrai'
    expect(extraireTitres(t)).toEqual([{ niveau: 1, texte: 'Vrai', ligne: 13 }])
  })
  it('titres soulignés simples', () => {
    expect(extraireTitres('Titre un\n===\n\nTitre deux\n---\n\n- liste\n---\n\nligne 1\nligne 2\n---')).toEqual([
      { niveau: 1, texte: 'Titre un', ligne: 1 },
      { niveau: 2, texte: 'Titre deux', ligne: 4 },
    ])
  })
  it('séparateur seul : pas de titre', () => {
    expect(extraireTitres('texte\n\n---\n')).toEqual([])
  })
  it('nettoie la mise en forme', () => {
    expect(extraireTitres('## **Gras** et [[Note|alias]] `code`')[0]?.texte).toBe('Gras et alias code')
  })
  it('code indenté de 4 espaces ignoré', () => {
    expect(extraireTitres('    # code')).toEqual([])
  })
})

describe('sommaire et commentaires %%', () => {
  it('titres en commentaire ignorés, commentaire en ligne retiré', () => {
    const t = extraireTitres('# A %%caché%%\n%%\n# Masqué\n%%\n## B\n%% début\n# Aussi masqué\nfin %%\n### C `%%` x')
    expect(t.map((x) => x.texte)).toEqual(['A', 'B', 'C %% x'])
    expect(t.map((x) => x.ligne)).toEqual([1, 5, 9])
  })
})
