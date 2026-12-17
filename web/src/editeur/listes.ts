// Touche Entrée dans une liste : suite de la liste (commande de @codemirror/lang-markdown),
// réglée comme Obsidian. Sur un élément vide, Entrée remonte d'un niveau (ou sort de la
// liste) au lieu d'insérer une ligne d'espaces qui rendrait la liste « aérée ».
// Seule la ligne de l'élément vide est modifiée ; le reste du texte n'est jamais touché.

import { insertNewlineContinueMarkupCommand } from '@codemirror/lang-markdown'

export const commandeSuiteListe = insertNewlineContinueMarkupCommand({ nonTightLists: false })
