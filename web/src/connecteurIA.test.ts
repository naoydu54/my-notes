import { describe, expect, it } from 'vitest'
import {
  commandeClaudeCode,
  configurationJSON,
  descriptionConnecteur,
  nettoyerDossierConnecteur,
  urlAvecCle,
  verifierDossierConnecteur,
  verifierNomConnecteur,
} from './connecteurIA'

const cle = 'AbCdEf0123456789_-AbCdEf0123456789_-abcdefg'

describe('connecteur IA', () => {
  it('adresse avec la clé', () => {
    expect(urlAvecCle('https://notes.exemple.fr/mcp', cle)).toBe(`https://notes.exemple.fr/mcp/${cle}`)
    expect(urlAvecCle('https://notes.exemple.fr/mcp/', cle)).toBe(`https://notes.exemple.fr/mcp/${cle}`)
  })
  it('configuration JSON', () => {
    const c = JSON.parse(configurationJSON('https://notes.exemple.fr/mcp', cle))
    expect(c).toEqual({
      mcpServers: { notes: { type: 'http', url: 'https://notes.exemple.fr/mcp', headers: { Authorization: `Bearer ${cle}` } } },
    })
  })
  it('commande', () => {
    expect(commandeClaudeCode('https://n.fr/mcp', cle)).toBe(
      `claude mcp add --transport http notes https://n.fr/mcp --header "Authorization: Bearer ${cle}"`,
    )
  })
  it.each([
    ['', true],
    ['   ', true],
    ['Assistant', false],
    ['é'.repeat(80), false],
    ['é'.repeat(81), true],
    ['a\u0007b', true],
  ])('nom %j → erreur %s', (nom, erreur) => {
    expect(verifierNomConnecteur(nom) !== '').toBe(erreur)
  })
  it.each([
    ['', false],
    ['Inbox', false],
    ['Inbox/', false],
    ['Projets/Été 2026', false],
    ['/Inbox', true],
    ['../x', true],
    ['.notes-app', true],
    ['a//b', true],
  ])('dossier %j → erreur %s', (d, erreur) => {
    expect(verifierDossierConnecteur(d) !== '').toBe(erreur)
  })
  it('dossier nettoyé', () => {
    expect(nettoyerDossierConnecteur('  Inbox/ ')).toBe('Inbox')
  })
  it('description avec dossier', () => {
    const d = descriptionConnecteur({
      id: '1', nom: 'x', droits: 'ecriture', cree: '2026-12-15T10:00:00Z', derniereUtilisation: null, dossier: 'Inbox',
    })
    expect(d).toMatch(/^Lecture et écriture \(dossier « Inbox »\) · /)
  })
  it('description', () => {
    const d = descriptionConnecteur({ id: '1', nom: 'x', droits: 'lecture', cree: '2026-12-15T10:00:00Z', derniereUtilisation: null })
    expect(d).toMatch(/^Lecture seule · créée le .* · jamais utilisée$/)
    const e = descriptionConnecteur({
      id: '1', nom: 'x', droits: 'ecriture', cree: '2026-12-15T10:00:00Z', derniereUtilisation: '2026-12-15T11:00:00Z',
    })
    expect(e).toMatch(/^Lecture et écriture · .* dernière utilisation le /)
  })
})
