// Génère les données compressées versionnées du dépôt, avec la VRAIE
// bibliothèque LZ-String (celle qu'utilise le greffon Obsidian Excalidraw) :
//
//   - server/internal/lzstring/testdata/vecteurs.json : vecteurs de test de la
//     décompression Go (texte d'origine + compressToBase64) ;
//   - testdata/coffre-exemple/Dessins/*.excalidraw.md : dessins du coffre
//     d'exemple, au format du greffon (bloc « compressed-json » coupé en
//     morceaux de 256 caractères séparés par une ligne vide, comme le greffon).
//
// À ne relancer que pour modifier ces données (les résultats sont versionnés).
// La bibliothèque n'est PAS une dépendance du projet : l'installer à part,
// hors du dépôt, puis lancer depuis la racine du dépôt, par exemple :
//
//   mkdir -p /tmp/lz && (cd /tmp/lz && npm init -y && npm install lz-string@1.5.0)
//   NODE_PATH=/tmp/lz/node_modules node testdata/generer.js
//
// Le script est déterministe (aucune date ni valeur aléatoire réelle).
"use strict";
const fs = require("fs");
const path = require("path");
const LZString = require("lz-string");

const racine = path.resolve(__dirname, "..");

// --- Vecteurs de test -------------------------------------------------------

// Générateur pseudo-aléatoire déterministe (LCG).
function alea(graine) {
  let s = graine >>> 0;
  return () => {
    s = (Math.imul(s, 1664525) + 1013904223) >>> 0;
    return s;
  };
}

function texteLong() {
  const mots = ["note", "été", "lien", "[[Projet]]", "dessin", "Noël", "😀", "\n", "  ", "élément", "{\"x\":1}"];
  const r = alea(42);
  let t = "";
  while (t.length < 20000) t += mots[r() % mots.length] + " ";
  return t;
}

function unitesAleatoires() {
  // Unités UTF-16 quelconques (hors demi-paires), dont beaucoup > 255 :
  // oblige l'emploi des littéraux 16 bits.
  const r = alea(7);
  let t = "";
  for (let i = 0; i < 3000; i++) {
    let u = r() % 0xffff;
    if (u >= 0xd800 && u <= 0xdfff) u = 0x41;
    t += String.fromCharCode(u);
  }
  return t;
}

const entrees = [
  { nom: "vide", texte: "" },
  { nom: "un caractère", texte: "a" },
  { nom: "court", texte: "hello" },
  { nom: "répétitions", texte: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" },
  { nom: "accents", texte: "Bonjour l'été à Noël : ça, où, Œuvre, naïve, ÀÉÎÕÜ" },
  { nom: "emoji et paires de substitution", texte: "😀👍🏽 ✏️ 🇫🇷 𝄞 — fin" },
  { nom: "demi-paire isolée", texte: "a\ud800b" },
  { nom: "CJK", texte: "日本語のテキスト、中文文本、한국어 텍스트" },
  { nom: "long", texte: texteLong() },
  { nom: "unités aléatoires", texte: unitesAleatoires() },
  {
    nom: "scène Excalidraw",
    texte: JSON.stringify({ type: "excalidraw", version: 2, source: "test", elements: [{ id: "a", type: "rectangle", x: 1, y: 2 }], appState: { gridSize: null }, files: {} }),
  },
];
const vecteurs = entrees.map((e) => ({ nom: e.nom, texte: e.texte, compresse: LZString.compressToBase64(e.texte) }));
for (const v of vecteurs) {
  if (LZString.decompressFromBase64(v.compresse) !== v.texte) throw new Error("aller-retour en échec : " + v.nom);
}
const fichierVecteurs = path.join(racine, "server/internal/lzstring/testdata/vecteurs.json");
fs.mkdirSync(path.dirname(fichierVecteurs), { recursive: true });
fs.writeFileSync(fichierVecteurs, JSON.stringify(vecteurs, null, 1) + "\n");

// --- Dessins du coffre d'exemple --------------------------------------------

const AVERTISSEMENT =
  "==⚠  Switch to EXCALIDRAW VIEW in the MORE OPTIONS menu of this document. ⚠== " +
  "You can decompress Drawing data with the command palette: 'Decompress current Excalidraw file'. " +
  "For more info check in plugin settings under 'Saving'";
const SOURCE = "https://github.com/zsviczian/obsidian-excalidraw-plugin/releases/tag/2.6.3";

// Compression comme le greffon : morceaux de 256 caractères + ligne vide.
function compresser(json) {
  const c = LZString.compressToBase64(json);
  let r = "";
  for (let i = 0; i < c.length; i += 256) r += c.slice(i, i + 256) + "\n\n";
  return r.trim();
}

function base(id, type, x, y, w, h, extra) {
  return Object.assign(
    {
      id, type, x, y, width: w, height: h, angle: 0,
      strokeColor: "#1e1e1e", backgroundColor: "transparent", fillStyle: "solid",
      strokeWidth: 2, strokeStyle: "solid", roughness: 1, opacity: 100,
      groupIds: [], frameId: null, roundness: null, seed: 1000 + x, version: 3,
      versionNonce: 2000 + y, isDeleted: false, boundElements: null,
      updated: 1734000000000, link: null, locked: false,
    },
    extra,
  );
}

function texte(id, x, y, t) {
  return base(id, "text", x, y, 10 * t.length, 25, {
    text: t, rawText: t, originalText: t, fontSize: 20, fontFamily: 5,
    textAlign: "left", verticalAlign: "top", containerId: null,
    autoResize: true, lineHeight: 1.25,
  });
}

function image(id, x, y, fileId) {
  return base(id, "image", x, y, 200, 150, { status: "saved", fileId, scale: [1, 1], crop: null });
}

function scene(elements) {
  return JSON.stringify({
    type: "excalidraw", version: 2, source: SOURCE, elements,
    appState: { theme: "light", viewBackgroundColor: "#ffffff", currentItemFontFamily: 5, gridSize: 20 },
    files: {},
  }, null, "\t");
}

function enTete() {
  return "---\n\nexcalidraw-plugin: parsed\ntags: [excalidraw]\n\n---\n" + AVERTISSEMENT + "\n\n\n# Excalidraw Data\n\n";
}

const ID_CROQUIS = "7d8e9f0a1b2c3d4e5f60718293a4b5c6d7e8f901";
const ID_PHOTO = "0a1b2c3d4e5f60718293a4b5c6d7e8f90a1b2c3d";
const ID_ABSENTE = "f0e1d2c3b4a5968778695a4b3c2d1e0f12345678";
const ID_NOTE = "aa11bb22cc33dd44ee55ff6677889900aabbccdd";

const dessins = {
  // Format actuel du greffon : %% autour de « ## Drawing », compressed-json.
  "Schéma.excalidraw.md":
    enTete() +
    "## Text Elements\nBonjour l'été ✏️ ^txt1Ab2C\n\nVoir [[Projet Été]] ^txt3De4F\n\n" +
    "## Embedded Files\n" + ID_CROQUIS + ": [[croquis.png]]\n\n" +
    "%%\n## Drawing\n```compressed-json\n" +
    compresser(scene([
      base("rect1", "rectangle", 0, 0, 300, 200, { roundness: { type: 3 } }),
      texte("txt1Ab2C", 20, 20, "Bonjour l'été ✏️"),
      texte("txt3De4F", 20, 60, "Voir [[Projet Été]]"),
      base("fleche1", "arrow", 300, 100, 100, 0, { points: [[0, 0], [100, 0]], startArrowhead: null, endArrowhead: "arrow" }),
      image("img1", 420, 20, ID_CROQUIS),
    ])) +
    "\n```\n%%",

  // Variante plausible : pas de %%, plusieurs images (dont une absente du
  // coffre), une note intégrée (non convertible) et « |100 » sur une image.
  "Croquis rapide.excalidraw.md":
    enTete() +
    "## Text Elements\nIdée rapide ^idee0001\n\n" +
    "## Embedded Files\n" +
    ID_PHOTO + ": [[photo été.png|100]]\n\n" +
    ID_ABSENTE + ": [[image absente.png]]\n\n" +
    ID_NOTE + ": [[Projet Été]]\n\n" +
    "## Drawing\n```compressed-json\n" +
    compresser(scene([
      texte("idee0001", 0, 0, "Idée rapide"),
      image("img2", 0, 50, ID_PHOTO),
      image("img3", 250, 50, ID_ABSENTE),
      image("img4", 500, 50, ID_NOTE),
    ])) +
    "\n```\n",

  // Dessin reconnu par son frontmatter, sans l'extension .excalidraw.md
  // (réglage du greffon « useExcalidrawExtension » désactivé : nom par défaut).
  "Drawing 2024-01-01 10.00.00.md":
    enTete() +
    "## Text Elements\nPlan du jardin ^jardin01\n\n" +
    "%%\n## Drawing\n```compressed-json\n" +
    compresser(scene([
      texte("jardin01", 0, 0, "Plan du jardin"),
      base("potager", "rectangle", 0, 40, 200, 100, { backgroundColor: "#b2f2bb" }),
    ])) +
    "\n```\n%%",
};
for (const [nom, contenu] of Object.entries(dessins)) {
  fs.writeFileSync(path.join(racine, "testdata/coffre-exemple/Dessins", nom), contenu);
}
console.log("vecteurs :", vecteurs.length, "— dessins :", Object.keys(dessins).join(", "));
