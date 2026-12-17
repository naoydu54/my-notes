// Clés d'accès (passkeys, WebAuthn) côté navigateur : conversion des options
// reçues du serveur (JSON, octets en base64url) vers les objets attendus par
// navigator.credentials, et des réponses de l'authentificateur vers du JSON.
// Écrit à la main (sans dépendance) : PublicKeyCredential.parseCreationOptionsFromJSON
// et toJSON() ne sont pas disponibles partout (anciens Safari).

/** Décode du base64url (sans remplissage) en octets. */
export function b64urlVersOctets(s: string): Uint8Array<ArrayBuffer> {
  const b64 = s.replace(/-/g, '+').replace(/_/g, '/') + '==='.slice((s.length + 3) % 4)
  const bin = atob(b64)
  const out = new Uint8Array(bin.length)
  for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i)
  return out
}

/** Encode des octets en base64url sans remplissage. */
export function octetsVersB64url(o: ArrayBuffer | ArrayBufferView): string {
  const octets = o instanceof ArrayBuffer ? new Uint8Array(o) : new Uint8Array(o.buffer, o.byteOffset, o.byteLength)
  let bin = ''
  for (const b of octets) bin += String.fromCharCode(b)
  return btoa(bin).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '')
}

type Objet = Record<string, unknown>
const estObjet = (v: unknown): v is Objet => typeof v === 'object' && v !== null && !Array.isArray(v)

function chaine(v: unknown, nom: string): string {
  if (typeof v !== 'string' || v === '') throw new Error(`option WebAuthn invalide : ${nom}`)
  return v
}

function descripteurs(v: unknown): PublicKeyCredentialDescriptor[] | undefined {
  if (!Array.isArray(v)) return undefined
  return v.filter(estObjet).map((d) => ({
    type: 'public-key',
    id: b64urlVersOctets(chaine(d.id, 'id')),
    ...(Array.isArray(d.transports) ? { transports: d.transports as AuthenticatorTransport[] } : {}),
  }))
}

/** Options de navigator.credentials.create à partir du JSON du serveur (`publicKey`). */
export function optionsCreation(pk: Objet): PublicKeyCredentialCreationOptions {
  const user = estObjet(pk.user) ? pk.user : {}
  const exclure = descripteurs(pk.excludeCredentials)
  return {
    ...(pk as unknown as PublicKeyCredentialCreationOptions),
    challenge: b64urlVersOctets(chaine(pk.challenge, 'challenge')),
    user: {
      ...(user as unknown as PublicKeyCredentialUserEntity),
      id: b64urlVersOctets(chaine(user.id, 'user.id')),
    },
    ...(exclure ? { excludeCredentials: exclure } : {}),
  }
}

/** Options de navigator.credentials.get à partir du JSON du serveur (`publicKey`). */
export function optionsRequete(pk: Objet): PublicKeyCredentialRequestOptions {
  const autoriser = descripteurs(pk.allowCredentials)
  const res: PublicKeyCredentialRequestOptions = {
    ...(pk as unknown as PublicKeyCredentialRequestOptions),
    challenge: b64urlVersOctets(chaine(pk.challenge, 'challenge')),
  }
  if (autoriser) res.allowCredentials = autoriser
  else delete res.allowCredentials
  return res
}

/** Forme minimale d'une PublicKeyCredential (permet des essais sans navigateur). */
export interface IdentifiantCle {
  id: string
  rawId: ArrayBuffer
  type: string
  authenticatorAttachment?: string | null
  response: {
    clientDataJSON: ArrayBuffer
    attestationObject?: ArrayBuffer
    authenticatorData?: ArrayBuffer
    signature?: ArrayBuffer
    userHandle?: ArrayBuffer | null
    getTransports?: () => string[]
  }
}

function base(c: IdentifiantCle) {
  return {
    id: c.id,
    rawId: octetsVersB64url(c.rawId),
    type: c.type,
    // Aucune extension n'est demandée : rien à transmettre.
    clientExtensionResults: {},
    ...(c.authenticatorAttachment ? { authenticatorAttachment: c.authenticatorAttachment } : {}),
  }
}

/** Réponse d'enregistrement (navigator.credentials.create) en JSON pour le serveur. */
export function reponseEnregistrement(c: IdentifiantCle) {
  const r = c.response
  if (!r.attestationObject) throw new Error('réponse WebAuthn incomplète')
  let transports: string[] = []
  try {
    transports = r.getTransports?.() ?? []
  } catch {
    /* facultatif */
  }
  return {
    ...base(c),
    response: {
      clientDataJSON: octetsVersB64url(r.clientDataJSON),
      attestationObject: octetsVersB64url(r.attestationObject),
      ...(transports.length > 0 ? { transports } : {}),
    },
  }
}

/** Réponse de connexion (navigator.credentials.get) en JSON pour le serveur. */
export function reponseConnexion(c: IdentifiantCle) {
  const r = c.response
  if (!r.authenticatorData || !r.signature) throw new Error('réponse WebAuthn incomplète')
  return {
    ...base(c),
    response: {
      clientDataJSON: octetsVersB64url(r.clientDataJSON),
      authenticatorData: octetsVersB64url(r.authenticatorData),
      signature: octetsVersB64url(r.signature),
      ...(r.userHandle && r.userHandle.byteLength > 0 ? { userHandle: octetsVersB64url(r.userHandle) } : {}),
    },
  }
}

/** Le navigateur prend-il en charge les clés d'accès ? (contexte sécurisé requis) */
export function clesAccesPrisesEnCharge(): boolean {
  return (
    typeof window !== 'undefined' &&
    window.isSecureContext === true &&
    typeof window.PublicKeyCredential === 'function' &&
    typeof navigator !== 'undefined' &&
    typeof navigator.credentials?.get === 'function'
  )
}

/** Proposition automatique (remplissage du champ identifiant) disponible ? */
export async function propositionAutomatiqueDisponible(): Promise<boolean> {
  if (!clesAccesPrisesEnCharge()) return false
  const pkc = window.PublicKeyCredential as unknown as { isConditionalMediationAvailable?: () => Promise<boolean> }
  try {
    return (await pkc.isConditionalMediationAvailable?.()) === true
  } catch {
    return false
  }
}

/**
 * Annulation par l'utilisateur ou demande interrompue (NotAllowedError,
 * AbortError) : pas un vrai échec, aucun message d'erreur à afficher.
 */
export function estAnnulation(e: unknown): boolean {
  return e instanceof DOMException && (e.name === 'NotAllowedError' || e.name === 'AbortError')
}
