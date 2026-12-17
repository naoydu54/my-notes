// Règles de focus de la vue partagée (deux panneaux de notes).
//
// Un élément qui prend le focus « de lui-même » (éditeur qui se monte, dialogue
// ouvert après une opération asynchrone, retour du focus à la fermeture d'un
// dialogue…) ne doit jamais le voler à un champ où l'utilisateur est en train
// d'écrire dans un autre panneau : ses frappes partiraient au mauvais endroit.
// Logique sans dépendance à React, testée avec jsdom.

/** Élément qui a réellement le focus, en descendant dans les shadow DOM (éditeur CodeMirror). */
export function elementActifProfond(doc: Document = document): Element | null {
  let actif: Element | null = doc.activeElement
  while (actif?.shadowRoot?.activeElement) actif = actif.shadowRoot.activeElement
  return actif
}

/** Remonte d'un élément vers son hôte quand il est dans un shadow DOM. */
function versDocument(el: Element): Element {
  let n: Element = el
  for (;;) {
    const racine = n.getRootNode()
    if (racine instanceof ShadowRoot) n = racine.host
    else return n
  }
}

/** Vrai pour un champ où l'on écrit (texte, zone de texte, éditeur). */
export function estChampSaisie(el: Element | null): boolean {
  if (!el) return false
  if (el instanceof HTMLTextAreaElement || el instanceof HTMLSelectElement) return true
  if (el instanceof HTMLInputElement) {
    return !['button', 'submit', 'reset', 'checkbox', 'radio', 'file', 'image', 'range', 'color'].includes(el.type)
  }
  return el instanceof HTMLElement && (el.isContentEditable || el.getAttribute('contenteditable') === 'true')
}

/** Panneau de la vue partagée qui contient l'élément (shadow DOM compris), ou null. */
export function panneauDe(el: Element | null): HTMLElement | null {
  if (!el) return null
  return versDocument(el).closest<HTMLElement>('[data-panneau]')
}

/** Identifiant du panneau qui a réellement le focus (raccourcis clavier), ou null. */
export function panneauDuFocus(doc: Document = document): string | null {
  return panneauDe(elementActifProfond(doc))?.dataset.panneau ?? null
}

/**
 * `cible` peut-elle prendre le focus sans action de l'utilisateur ? Non si un
 * champ de saisie situé ailleurs (autre panneau, barre de recherche, dialogue…)
 * a le focus. Oui si rien n'a le focus, si c'est un bouton ou un lien, ou si le
 * champ est dans le même panneau que `cible` (ou dans `cible` elle-même).
 */
export function peutPrendreFocus(cible: Element, doc: Document = document): boolean {
  const actif = elementActifProfond(doc)
  if (!actif || actif === doc.body || actif === doc.documentElement || !actif.isConnected) return true
  if (cible.contains(actif) || versDocument(actif) === versDocument(cible) || cible.contains(versDocument(actif))) return true
  if (!estChampSaisie(actif)) return true
  const p = panneauDe(cible)
  return p !== null && p === panneauDe(actif)
}
