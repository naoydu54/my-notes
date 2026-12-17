import { describe, expect, it } from 'vitest'
import { CATALOGUES, LANGUES } from './i18n'
import {
  appliquerModele,
  cheminNoteDuJour,
  contenuJourParDefaut,
  dateIso,
  dossierJournal,
  dossierModeles,
  formaterDate,
  verifierCheminReglage,
} from './modeles'

// 5 mars 2026, 9 h 07, heure locale.
const d = new Date(2026, 2, 5, 9, 7)

describe('variables des modèles', () => {
  it('remplace titre, date et heure', () => {
    expect(appliquerModele('# {{title}}\n{{titre}} — {{date}} {{time}} {{heure}}', { titre: 'Réunion', date: d })).toBe(
      '# Réunion\nRéunion — 2026-03-05 09:07 09:07',
    )
  })
  it('accepte un format de date', () => {
    expect(appliquerModele('{{date:DD/MM/YYYY}} à {{date:HH[h]mm}}', { titre: '', date: d })).toBe('05/03/2026 à 09[h]07')
    expect(appliquerModele('{{time:HH:mm}}', { titre: '', date: d })).toBe('09:07')
  })
  it('laisse le reste tel quel, fins de ligne comprises', () => {
    const m = '---\r\ntags: [x]\r\n---\r\n{{inconnu}} {{ titre }} {titre} {{date:}}\r\n'
    expect(appliquerModele(m, { titre: 'T', date: d })).toBe('---\r\ntags: [x]\r\n---\r\n{{inconnu}} T {titre} \r\n')
  })
  it('ne réinterprète pas un titre contenant des accolades ou « $ »', () => {
    expect(appliquerModele('{{titre}}', { titre: '{{date}} $& $1', date: d })).toBe('{{date}} $& $1')
  })
  it('formate les jetons, MM (mois) et mm (minutes) distingués', () => {
    expect(formaterDate(d, 'YYYY-MM-DD HH:mm')).toBe('2026-03-05 09:07')
  })
})

describe('note du jour', () => {
  it('chemin AAAA-MM-JJ.md en date locale', () => {
    expect(cheminNoteDuJour('Journal', d)).toBe('Journal/2026-03-05.md')
    expect(cheminNoteDuJour('Perso/Journal', new Date(2026, 11, 31, 23, 59))).toBe('Perso/Journal/2026-12-31.md')
    expect(dateIso(new Date(2026, 0, 1, 0, 0))).toBe('2026-01-01')
  })
  it('dossiers par défaut', () => {
    expect(dossierJournal(undefined)).toBe('Journal')
    expect(dossierJournal('  ')).toBe('Journal')
    expect(dossierJournal('/Notes/Jour/')).toBe('Notes/Jour')
    expect(dossierModeles('')).toBe('Modèles')
  })
  it('contenu par défaut : date en toutes lettres', () => {
    expect(contenuJourParDefaut(d)).toBe('# Jeudi 5 mars 2026\n\n')
  })
})

describe('vérification des chemins des réglages', () => {
  it.each([
    ['', false, ''],
    ['Journal', false, ''],
    ['Perso/Modèles', false, ''],
    ['/abs', false, 'relatif'],
    ['a/../b', false, 'invalide'],
    ['.cache', false, 'cachés'],
    ['Modèles/Jour', true, '.md'],
    ['Modèles/Jour.md', true, ''],
  ])('%s', (c, note, attendu) => {
    const r = verifierCheminReglage(c, note)
    if (attendu === '') expect(r).toBe('')
    else expect(r).toContain(attendu)
  })
})

describe('aide des modèles : exacte et identique dans les 4 langues', () => {
  it.each(LANGUES)('%s cite les variables acceptées par appliquerModele', (langue) => {
    const aide = String(CATALOGUES[langue]['reglages.aideModeles'])
    for (const v of ['{{title}}', '{{titre}}', '{{date}}', '{{time}}', '{{heure}}', '{{date:', '{{time:']) expect(aide).toContain(v)
    // Chaque variable citée est bien remplacée.
    const exemple = aide.match(/\{\{[^}]+\}\}/g) ?? []
    for (const v of exemple) expect(appliquerModele(v, { titre: 'T', date: new Date(2026, 0, 2, 3, 4) })).not.toBe(v)
  })
})
