// Préparation des tests (vitest) : interface en français, quelle que soit la
// langue de la machine qui les exécute. Un test peut changer de langue ensuite.
import { fixerLangueCourante } from './index'

fixerLangueCourante('fr')
