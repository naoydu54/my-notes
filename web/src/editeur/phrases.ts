// Textes internes de CodeMirror (panneau de recherche, aller à la ligne…),
// dans la langue de l'interface. CodeMirror les affiche en anglais par défaut ;
// les clés ci-dessous sont ses phrases d'origine.
import { t, type Cle } from '../i18n'

const PHRASES: Readonly<Record<string, Cle>> = {
  Find: 'cm.chercher',
  Replace: 'cm.remplacer',
  next: 'cm.suivant',
  previous: 'cm.precedent',
  all: 'cm.tout',
  'match case': 'cm.casse',
  'by word': 'cm.motEntier',
  regexp: 'cm.regexp',
  replace: 'cm.remplacerUn',
  'replace all': 'cm.remplacerTout',
  close: 'cm.fermer',
  'current match': 'cm.occurrenceCourante',
  'replaced $ matches': 'cm.remplacees',
  'replaced match on line $': 'cm.remplaceeLigne',
  'on line': 'cm.surLaLigne',
  'Go to line': 'cm.allerLigne',
  go: 'cm.aller',
}

/** Phrases de CodeMirror traduites dans la langue courante (EditorState.phrases). */
export function phrasesCodeMirror(): Record<string, string> {
  return Object.fromEntries(Object.entries(PHRASES).map(([anglais, cle]) => [anglais, t(cle)]))
}
