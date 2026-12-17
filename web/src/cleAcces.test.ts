import { describe, expect, it } from 'vitest'
import { b64urlVersOctets, octetsVersB64url, optionsCreation, optionsRequete, reponseConnexion, reponseEnregistrement } from './cleAcces'

const octets = (...v: number[]) => new Uint8Array(v)

describe('base64url', () => {
  it.each([
    [octets(), ''],
    [octets(0), 'AA'],
    [octets(0xfb, 0xff), '-_8'],
    [octets(1, 2, 3), 'AQID'],
    [octets(0xff, 0xfe, 0xfd, 0xfc), '__79_A'],
  ])('%s ↔ %s', (o, s) => {
    expect(octetsVersB64url(o)).toBe(s)
    expect(Array.from(b64urlVersOctets(s))).toEqual(Array.from(o))
  })

  it('aller-retour sur des octets quelconques', () => {
    const o = new Uint8Array(257).map((_, i) => (i * 37) & 0xff)
    expect(Array.from(b64urlVersOctets(octetsVersB64url(o.buffer)))).toEqual(Array.from(o))
  })
})

describe('options WebAuthn', () => {
  it('création : défi, identifiant du compte et exclusions décodés', () => {
    const o = optionsCreation({
      rp: { name: 'Notes', id: 'notes.exemple.fr' },
      user: { name: 'moi', displayName: 'moi', id: 'AQID' },
      challenge: '__79_A',
      pubKeyCredParams: [{ type: 'public-key', alg: -7 }],
      excludeCredentials: [{ type: 'public-key', id: 'AA', transports: ['internal'] }],
      authenticatorSelection: { residentKey: 'required', userVerification: 'required' },
      timeout: 120000,
    })
    expect(Array.from(new Uint8Array(o.challenge as ArrayBuffer))).toEqual([0xff, 0xfe, 0xfd, 0xfc])
    expect(Array.from(new Uint8Array(o.user.id as ArrayBuffer))).toEqual([1, 2, 3])
    expect(o.user.name).toBe('moi')
    expect(o.rp.id).toBe('notes.exemple.fr')
    expect(o.excludeCredentials?.[0]?.transports).toEqual(['internal'])
    expect(o.authenticatorSelection?.userVerification).toBe('required')
  })

  it('connexion : défi décodé, pas de liste de clés', () => {
    const o = optionsRequete({ challenge: 'AQID', rpId: 'notes.exemple.fr', userVerification: 'required' })
    expect(Array.from(new Uint8Array(o.challenge as ArrayBuffer))).toEqual([1, 2, 3])
    expect('allowCredentials' in o).toBe(false)
    expect(o.userVerification).toBe('required')
  })

  it('option invalide refusée', () => {
    expect(() => optionsRequete({ rpId: 'x' })).toThrow()
    expect(() => optionsCreation({ challenge: 'AA', user: {} })).toThrow()
  })
})

describe('réponses de l’authentificateur', () => {
  const tampon = (...v: number[]) => octets(...v).buffer

  it('enregistrement', () => {
    const r = reponseEnregistrement({
      id: 'AQID',
      rawId: tampon(1, 2, 3),
      type: 'public-key',
      authenticatorAttachment: 'platform',
      response: { clientDataJSON: tampon(123), attestationObject: tampon(1), getTransports: () => ['internal', 'hybrid'] },
    })
    expect(r).toEqual({
      id: 'AQID',
      rawId: 'AQID',
      type: 'public-key',
      clientExtensionResults: {},
      authenticatorAttachment: 'platform',
      response: { clientDataJSON: 'ew', attestationObject: 'AQ', transports: ['internal', 'hybrid'] },
    })
  })

  it('connexion (userHandle vide omis)', () => {
    const r = reponseConnexion({
      id: 'AQID',
      rawId: tampon(1, 2, 3),
      type: 'public-key',
      response: { clientDataJSON: tampon(123), authenticatorData: tampon(5), signature: tampon(6), userHandle: tampon() },
    })
    expect(r.response).toEqual({ clientDataJSON: 'ew', authenticatorData: 'BQ', signature: 'Bg' })
    expect(() =>
      reponseConnexion({ id: 'x', rawId: tampon(1), type: 'public-key', response: { clientDataJSON: tampon(1) } }),
    ).toThrow()
  })
})
