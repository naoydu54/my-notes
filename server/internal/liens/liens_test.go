package liens

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestAnalyser(t *testing.T) {
	type attendu struct {
		cible, titre, alias string
		genre               Genre
		integ               bool
		ligne               int
		brut                string // texte de [CibleDebut, CibleFin)
	}
	cas := []struct {
		nom, texte string
		liens      []attendu
	}{
		{"simple", "voir [[Note]] ici", []attendu{{cible: "Note", genre: Wiki, ligne: 1, brut: "Note"}}},
		{"alias", "[[Note|autre nom]]", []attendu{{cible: "Note", alias: "autre nom", ligne: 1, brut: "Note"}}},
		{"titre", "[[Note#Mon titre]]", []attendu{{cible: "Note", titre: "Mon titre", ligne: 1, brut: "Note"}}},
		{"bloc et alias", "[[Note#^abc123|vu]]", []attendu{{cible: "Note", titre: "^abc123", alias: "vu", ligne: 1, brut: "Note"}}},
		{"intégration", "a\n![[image.png]]", []attendu{{cible: "image.png", integ: true, ligne: 2, brut: "image.png"}}},
		{"chemin accentué", "[[Dossier été/Ma note (1)]]", []attendu{{cible: "Dossier été/Ma note (1)", ligne: 1, brut: "Dossier été/Ma note (1)"}}},
		{"espaces autour", "[[  Note  |x]]", []attendu{{cible: "Note", alias: "x", ligne: 1, brut: "Note"}}},
		{"tableau \\|", "| [[Note\\|alias]] |", []attendu{{cible: "Note", alias: "alias", ligne: 1, brut: "Note"}}},
		{"titre seul", "[[#Titre]]", []attendu{{cible: "", titre: "Titre", ligne: 1, brut: ""}}},
		{"markdown", "[texte](dossier/Ma%20note.md)", []attendu{{cible: "dossier/Ma note.md", genre: Markdown, ligne: 1, brut: "dossier/Ma%20note.md"}}},
		{"markdown fragment", "[t](note.md#Titre)", []attendu{{cible: "note.md", titre: "Titre", genre: Markdown, ligne: 1, brut: "note.md"}}},
		{"markdown chevrons", "[t](<Ma note.md>)", []attendu{{cible: "Ma note.md", genre: Markdown, ligne: 1, brut: "Ma note.md"}}},
		{"markdown titre", `[t](a.md "Titre")`, []attendu{{cible: "a.md", genre: Markdown, ligne: 1, brut: "a.md"}}},
		{"image markdown", "![alt](img/x.png)", []attendu{{cible: "img/x.png", genre: Markdown, integ: true, ligne: 1, brut: "img/x.png"}}},
		{"externe ignoré", "[x](https://exemple.fr/a.md) [m](mailto:a@b.c) [o](obsidian://open)", nil},
		{"ancre ignorée", "[x](#titre)", nil},
		{"bloc de code", "```\n[[Dans code]]\n```\n[[Hors]]", []attendu{{cible: "Hors", ligne: 4, brut: "Hors"}}},
		{"bloc tilde", "~~~md\n[[Dans code]]\n~~~\n", nil},
		{"bloc non fermé", "```\n[[a]]\n", nil},
		{"fence plus longue", "````\n```\n[[a]]\n```\n````\n[[b]]", []attendu{{cible: "b", ligne: 6, brut: "b"}}},
		{"code en ligne", "`[[a]]` et [[b]] et ``x [[c]] ` y``", []attendu{{cible: "b", ligne: 1, brut: "b"}}},
		{"accent grave seul", "un ` seul [[a]]", []attendu{{cible: "a", ligne: 1, brut: "a"}}},
		{"échappé", `\[[a]] et \[t](b.md)`, nil},
		{"non fermé", "[[a\n]]", nil},
		{"CRLF", "x\r\n```\r\n[[a]]\r\n```\r\n[[b]]\r\n", []attendu{{cible: "b", ligne: 5, brut: "b"}}},
		{"deux liens", "[[a]][[b]]", []attendu{{cible: "a", ligne: 1, brut: "a"}, {cible: "b", ligne: 1, brut: "b"}}},
	}
	for _, c := range cas {
		t.Run(c.nom, func(t *testing.T) {
			got := Analyser([]byte(c.texte))
			if len(got) != len(c.liens) {
				t.Fatalf("%d liens, %d attendus : %+v", len(got), len(c.liens), got)
			}
			for i, a := range c.liens {
				g := got[i]
				if g.Cible != a.cible || g.Titre != a.titre || g.Alias != a.alias || g.Genre != a.genre ||
					g.Integration != a.integ || g.Ligne != a.ligne || c.texte[g.CibleDebut:g.CibleFin] != a.brut {
					t.Errorf("lien %d : %+v (brut %q), attendu %+v", i, g, c.texte[g.CibleDebut:g.CibleFin], a)
				}
				if g.Debut < 0 || g.Fin > len(c.texte) || g.Debut >= g.Fin {
					t.Errorf("bornes invalides %d-%d", g.Debut, g.Fin)
				}
			}
		})
	}
}

var fichiersTest = []string{
	"Accueil.md",
	"Projets/Plan.md",
	"Projets/Réunion été.md",
	"Archives/Plan.md",
	"Archives/2020/Plan.md",
	"Archives/2020/Bilan.md",
	"img/photo.png",
	"Projets/img/photo.png",
	"Notes/README",
}

func TestResoudre(t *testing.T) {
	r := NouveauResolveur(fichiersTest)
	cas := []struct {
		cible, depuis, attendu string
	}{
		{"Accueil", "Projets/Plan.md", "Accueil.md"},
		{"accueil", "x.md", "Accueil.md"},
		{"Accueil.md", "x.md", "Accueil.md"},
		{"réunion ÉTÉ", "x.md", ""},                     // casse ASCII/Unicode : « É » → « é » ok, mais vérifions ci-dessous
		{"Plan", "Projets/Autre.md", "Projets/Plan.md"}, // même dossier
		{"Plan", "Archives/2020/Bilan.md", "Archives/2020/Plan.md"},
		{"Plan", "Accueil.md", "Projets/Plan.md"}, // même profondeur : le plus court
		{"Plan", "Archives/2020/x/y.md", "Projets/Plan.md"},
		{"photo.png", "Projets/Plan.md", "img/photo.png"}, // le moins profond
		{"photo.png", "Projets/img/x.md", "Projets/img/photo.png"},
		{"photo.png", "Accueil.md", "img/photo.png"},
		{"photo", "Accueil.md", ""}, // extension obligatoire hors .md
		{"Archives/2020/Plan", "Accueil.md", "Archives/2020/Plan.md"},
		{"2020/Plan", "Accueil.md", "Archives/2020/Plan.md"}, // suffixe
		{"2020/Plan", "Archives/x.md", "Archives/2020/Plan.md"},
		{"./Plan", "Projets/x.md", "Projets/Plan.md"},
		{"../Accueil", "Projets/x.md", "Accueil.md"},
		{"../../Accueil", "Projets/x.md", ""},
		{"/Projets/Plan", "Archives/x.md", "Projets/Plan.md"},
		{"Projets/Plan.md", "x.md", "Projets/Plan.md"},
		{"README", "x.md", "Notes/README"},
		{"Absent", "x.md", ""},
		{"", "x.md", ""},
	}
	for _, c := range cas {
		got, ok := r.Resoudre(c.cible, c.depuis)
		if c.cible == "réunion ÉTÉ" {
			// strings.ToLower gère la casse Unicode.
			if got != "Projets/Réunion été.md" {
				t.Errorf("casse Unicode : %q", got)
			}
			continue
		}
		if (c.attendu == "") == ok || got != c.attendu {
			t.Errorf("Resoudre(%q depuis %q) = %q, %v ; attendu %q", c.cible, c.depuis, got, ok, c.attendu)
		}
	}
}

func renommer(paires map[string]string) func(string) string {
	return func(p string) string {
		if n, ok := paires[p]; ok {
			return n
		}
		return p
	}
}

func apresDeplacement(fichiers []string, f func(string) string) []string {
	out := make([]string, len(fichiers))
	for i, p := range fichiers {
		out[i] = f(p)
	}
	return out
}

func TestMettreAJour(t *testing.T) {
	fichiers := []string{"Accueil.md", "Projets/Plan.md", "Archives/Plan.md", "Projets/Note.md", "img/photo.png", "Unique.md"}
	cas := []struct {
		nom      string
		de, vers string
		note     string // chemin de la note
		texte    string
		attendu  string
		n        int
	}{
		{"simple nom, nom unique gardé", "Unique.md", "Dossier/Renommée.md", "Accueil.md",
			"voir [[Unique]] et [[Unique|alias]] et [[Unique#Titre]] et [[Unique#^bloc|x]] et ![[Unique]]",
			"voir [[Renommée]] et [[Renommée|alias]] et [[Renommée#Titre]] et [[Renommée#^bloc|x]] et ![[Renommée]]", 5},
		{"déplacement sans renommage : lien simple inchangé", "Unique.md", "Dossier/Unique.md", "Accueil.md",
			"[[Unique]]", "[[Unique]]", 0},
		{"nouveau nom unique", "Projets/Note.md", "Projets/Plan2.md", "Accueil.md",
			"[[Note]]", "[[Plan2]]", 1},
		{"nouveau nom ambigu", "Unique.md", "Autre/Plan.md", "Accueil.md",
			"[[Unique]]", "[[Autre/Plan]]", 1},
		{"chemin complet conservé en chemin", "Projets/Plan.md", "Travail/Plan.md", "Accueil.md",
			"[[Projets/Plan|p]]", "[[Travail/Plan|p]]", 1},
		{"extension .md conservée si présente", "Unique.md", "Seul.md", "Accueil.md",
			"[[Unique.md]]", "[[Seul.md]]", 1},
		{"pièce jointe", "img/photo.png", "img/vacances.png", "Accueil.md",
			"![[photo.png|300]]", "![[vacances.png|300]]", 1},
		{"lien markdown encodé", "Unique.md", "Dossier/Ma note.md", "Accueil.md",
			"[t](Unique.md#Titre)", "[t](Ma%20note.md#Titre)", 1},
		{"lien markdown relatif", "Projets/Plan.md", "Archives/2021/Plan.md", "Projets/Note.md",
			"[t](./Plan.md)", "[t](../Archives/2021/Plan.md)", 1},
		{"lien markdown chevrons", "Unique.md", "Ma note.md", "Accueil.md",
			"[t](<Unique.md>)", "[t](<Ma note.md>)", 1},
		{"liens dans du code non touchés", "Unique.md", "Seul.md", "Accueil.md",
			"```\n[[Unique]]\n```\n`[[Unique]]` [[Unique]]\r\n~~~\r\n![[Unique]]\r\n~~~\r\n",
			"```\n[[Unique]]\n```\n`[[Unique]]` [[Seul]]\r\n~~~\r\n![[Unique]]\r\n~~~\r\n", 1},
		{"autres liens non touchés", "Unique.md", "Seul.md", "Accueil.md",
			"[[Accueil]] [[Absent]] [[Unique]]", "[[Accueil]] [[Absent]] [[Seul]]", 1},
		{"note déplacée : lien relatif réécrit", "Projets/Note.md", "Archives/Note.md", "Projets/Note.md",
			"[t](./Plan.md) [[Plan]]", "[t](../Projets/Plan.md) [[Projets/Plan]]", 2},
	}
	for _, c := range cas {
		t.Run(c.nom, func(t *testing.T) {
			f := renommer(map[string]string{c.de: c.vers})
			avant := NouveauResolveur(fichiers)
			apres := NouveauResolveur(apresDeplacement(fichiers, f))
			got, n, err := MettreAJour([]byte(c.texte), c.note, f(c.note), avant, apres, f)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != c.attendu || n != c.n {
				t.Errorf("obtenu %q (%d), attendu %q (%d)", got, n, c.attendu, c.n)
			}
		})
	}
}

func TestMettreAJourDossier(t *testing.T) {
	fichiers := []string{"Accueil.md", "Projets/Plan.md", "Projets/sous/Détail.md", "Archives/Plan.md"}
	f := func(p string) string {
		if strings.HasPrefix(p, "Projets/") {
			return "Travail/" + strings.TrimPrefix(p, "Projets/")
		}
		return p
	}
	avant := NouveauResolveur(fichiers)
	apres := NouveauResolveur(apresDeplacement(fichiers, f))
	texte := "[[Projets/Plan]] [[Détail]] [[Projets/sous/Détail#T|a]] [[Archives/Plan]]"
	got, n, err := MettreAJour([]byte(texte), "Accueil.md", "Accueil.md", avant, apres, f)
	if err != nil {
		t.Fatal(err)
	}
	attendu := "[[Travail/Plan]] [[Détail]] [[Travail/sous/Détail#T|a]] [[Archives/Plan]]"
	if string(got) != attendu || n != 2 {
		t.Errorf("obtenu %q (%d)", got, n)
	}
}

func TestReecrireIgnoreChevauchements(t *testing.T) {
	got := Reecrire([]byte("abcdef"), []Remplacement{{3, 4, "X"}, {0, 1, "Y"}, {0, 2, "Z"}, {5, 9, "W"}})
	if string(got) != "YbcXef" {
		t.Errorf("%q", got)
	}
}

func TestRelatif(t *testing.T) {
	for _, c := range [][3]string{
		{".", "a.md", "./a.md"},
		{"a", "a/b.md", "./b.md"},
		{"a/b", "c/d.md", "../../c/d.md"},
		{"a/b", "a/c/d.md", "../c/d.md"},
	} {
		if got := relatif(c[0], c[1]); got != c[2] {
			t.Errorf("relatif(%q, %q) = %q", c[0], c[1], got)
		}
	}
}

// Un renommage vers un nom contenant des caractères de la syntaxe des liens ne
// doit jamais produire de lien cassé ni modifier le sens d'autres octets : soit
// la réécriture est sûre, soit la note est laissée intacte (erreur).
func TestMettreAJourNomsPieges(t *testing.T) {
	cas := []struct {
		vers, contenu string
		erreur        bool
	}{
		{"a#b.md", "voir [[a]] fin", true},
		{"c|d.md", "voir [[a|alias]] fin", true},
		{"x]]y [[z.md", "voir [[a]] et [[autre]] fin", true},
		{"p>q.md", "voir [t](<a.md>) fin", true},
		{"g`h.md", "voir [[a]] `code` fin", true},
		{"x]]y.md", "voir [[a]]", true},
		{"Été (1).md", "voir [[a]] et [t](a.md)", false},
	}
	for _, c := range cas {
		avant := NouveauResolveur([]string{"a.md", "n.md", "autre.md"})
		apres := NouveauResolveur([]string{c.vers, "n.md", "autre.md"})
		nc := func(p string) string {
			if p == "a.md" {
				return c.vers
			}
			return p
		}
		out, n, err := MettreAJour([]byte(c.contenu), "n.md", "n.md", avant, apres, nc)
		if c.erreur {
			if !errors.Is(err, ErrReecritureIncertaine) || string(out) != c.contenu || n != 0 {
				t.Errorf("%q : erreur attendue, obtenu %q %d %v", c.vers, out, n, err)
			}
			continue
		}
		if err != nil || n == 0 {
			t.Errorf("%q : %v", c.vers, err)
		}
		for _, l := range Analyser(out) {
			if f, ok := apres.Resoudre(l.Cible, "n.md"); !ok || f != c.vers {
				t.Errorf("%q : lien %q non résolu (%q)", c.vers, l.Cible, out)
			}
		}
	}
}

// Analyser doit rester linéaire sur des lignes piégées de 1 Mio.
func TestAnalyserLineaire(t *testing.T) {
	const taille = 1 << 20
	motifs := map[string]string{
		"[a": "[a", "[x](": "[x](", "[[": "[[", "[": "[", "[[a": "[[a", "](": "](",
		"[x](<": "[x](<", "[x](a \"": "[x](a \"", "backticks": "`` x", "backticks croissants": "",
		"[x](()": "[x](()", "!": "![[",
	}
	for nom, m := range motifs {
		var b []byte
		if nom == "backticks croissants" {
			for lg := 1; len(b) < taille; lg++ {
				b = append(b, bytes.Repeat([]byte("`"), lg)...)
				b = append(b, 'x')
			}
		} else {
			b = bytes.Repeat([]byte(m), taille/len(m))
		}
		debut := time.Now()
		Analyser(b)
		if d := time.Since(debut); d > time.Second {
			t.Errorf("%s : %v pour %d octets", nom, d, len(b))
		}
	}
}

func TestResoudreNFCetNFD(t *testing.T) {
	nfd := "Été.md"              // « Été.md » écrit en NFD (macOS)
	dossierNFD := "Réunions/a.md" // dossier en NFD
	r := NouveauResolveur([]string{nfd, dossierNFD, "Café.md"})
	cas := []struct{ cible, depuis, attendu string }{
		{"Été", "x.md", nfd},
		{"été", "x.md", nfd},
		{"Été", "x.md", nfd},
		{"Réunions/a", "x.md", dossierNFD},
		{"./Réunions/a.md", "x.md", dossierNFD},
		{"Café", "x.md", "Café.md"},
	}
	for _, c := range cas {
		if got, ok := r.Resoudre(c.cible, c.depuis); !ok || got != c.attendu {
			t.Errorf("Resoudre(%q) = %q, %v ; attendu %q", c.cible, got, ok, c.attendu)
		}
	}
}

func TestNouvelleCibleMarkdown(t *testing.T) {
	r := NouveauResolveur([]string{"Dessins/Schéma.excalidraw", "Autre/Schéma.excalidraw", "Sous/n.md", "n.md"})
	cas := []struct {
		texte, depuis, dest, attendu string
	}{
		// Style d'encodage d'origine conservé.
		{"[a](Sch%C3%A9ma.excalidraw.md)", "Dessins/n.md", "Dessins/Schéma.excalidraw", "./Sch%C3%A9ma.excalidraw"},
		{"[a](Schéma.excalidraw.md)", "n.md", "Dessins/Schéma.excalidraw", "Dessins/Schéma.excalidraw"},
		{"[a](Dessins/Sch%C3%A9ma%20x.md)", "n.md", "Dessins/Schéma.excalidraw", "Dessins/Sch%C3%A9ma.excalidraw"},
		// Note dans un sous-dossier : chemin relatif à la note.
		{"[a](Dessins/Schéma.excalidraw.md)", "Sous/n.md", "Dessins/Schéma.excalidraw", "../Dessins/Schéma.excalidraw"},
		{"[a](Dessins/Sch%C3%A9ma.excalidraw.md)", "Sous/n.md", "Dessins/Schéma.excalidraw", "../Dessins/Sch%C3%A9ma.excalidraw"},
		// Lien wiki : chemin depuis la racine.
		{"[[Dessins/Schéma.excalidraw.md]]", "Sous/n.md", "Dessins/Schéma.excalidraw", "Dessins/Schéma.excalidraw"},
	}
	for _, c := range cas {
		l := Analyser([]byte(c.texte))[0]
		got := r.NouvelleCible(l, c.depuis, c.dest)
		if got != c.attendu {
			t.Errorf("%s depuis %s : %q, attendu %q", c.texte, c.depuis, got, c.attendu)
		}
		// Le texte produit se résout bien vers la destination.
		l2 := Analyser([]byte(strings.Replace(c.texte, l.Brut, got, 1)))[0]
		if f, ok := r.Resoudre(l2.Cible, c.depuis); !ok || f != c.dest {
			t.Errorf("%s : %q ne se résout pas vers %s (%q)", c.texte, got, c.dest, f)
		}
	}
}
