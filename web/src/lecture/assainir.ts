// Assainissement (DOMPurify) du HTML de la vue lecture avant insertion dans la page.
// Défense en profondeur : le rendu Markdown n'accepte déjà aucun HTML de note.
// Utilisé aussi par la page publique de partage (même fonction afficherNote).

import DOMPurify, { type DOMPurify as InstanceDOMPurify, type UponSanitizeAttributeHookEvent } from 'dompurify'

const URI_AUTORISEES = /^(?:https?:|mailto:|#|\/api\/brut\?)/i

// Avec ALLOWED_URI_REGEXP, DOMPurify applique aussi ce filtre à la valeur des
// attributs ordinaires (hors liste « sûre » : class, alt…), ce qui retirait
// target="_blank", rel, tabindex, scope, role, title. Ces attributs ne portent
// jamais d'adresse : on les garde sans test d'URI, mais seulement avec une valeur
// attendue. href, src, xlink:href… restent soumis à URI_AUTORISEES.
const VALEURS_SURES: Record<string, (v: string) => boolean> = {
  target: (v) => v === '_blank',
  rel: (v) => /^(?:noopener|noreferrer|nofollow)(?: (?:noopener|noreferrer|nofollow))*$/.test(v),
  tabindex: (v) => /^-?\d{1,4}$/.test(v),
  scope: (v) => /^(?:row|col|rowgroup|colgroup)$/.test(v),
  role: (v) => /^(?:link|checkbox|img|note|button)$/.test(v),
  start: (v) => /^\d{1,9}$/.test(v),
  // Texte libre (info-bulle) : ni adresse ni code, rendu comme texte par le navigateur.
  title: () => true,
}

function garderAttributsSurs(_noeud: Element, d: UponSanitizeAttributeHookEvent) {
  const test = VALEURS_SURES[d.attrName]
  if (!test) return
  if (test(d.attrValue)) d.forceKeepAttr = true
  else d.keepAttr = false
}

// Instance dédiée : le crochet ne s'applique pas aux autres usages de DOMPurify.
let instance: InstanceDOMPurify | null = null
function purificateur(): InstanceDOMPurify {
  if (!instance) {
    instance = DOMPurify(window)
    instance.addHook('uponSanitizeAttribute', garderAttributsSurs)
  }
  return instance
}

/** HTML de la vue lecture : aucune balise active, aucun style, aucun gestionnaire d'événement. */
export function assainirHtml(html: string): string {
  return purificateur().sanitize(html, {
    ALLOWED_URI_REGEXP: URI_AUTORISEES,
    FORBID_TAGS: ['style', 'form', 'iframe', 'object', 'embed', 'svg', 'math', 'button', 'textarea', 'select'],
    FORBID_ATTR: ['style', 'srcset', 'action', 'formaction'],
    ADD_ATTR: ['target'],
    ALLOW_DATA_ATTR: true,
  })
}
