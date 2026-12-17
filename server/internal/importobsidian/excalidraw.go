package importobsidian

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"notes-app/server/internal/liens"
	"notes-app/server/internal/lzstring"
)

// Limites de la conversion (le NAS a peu de mémoire).
const (
	// tailleMaxDessin : taille maximale d'un fichier .excalidraw.md converti.
	tailleMaxDessin = 64 << 20
	// unitesMaxScene : taille maximale de la scène décompressée (unités UTF-16).
	unitesMaxScene = 32 << 20
	// tailleMaxImage : taille maximale d'une image intégrée à un dessin.
	tailleMaxImage = 25 << 20
)

// imageLue : image trouvée dans le coffre pour un dessin.
type imageLue struct {
	chemin  string // chemin dans le coffre
	donnees []byte
	date    time.Time
}

// lecteurImage résout la cible d'un lien (écrit dans le dessin) et lit le
// fichier. Renvoie errIntrouvable si la cible ne désigne aucun fichier.
type lecteurImage func(cible string) (imageLue, error)

var (
	errIntrouvable   = errors.New("introuvable dans le coffre")
	errImageTropGros = errors.New("image trop volumineuse")
)

// dessinConverti : résultat d'une conversion réussie.
type dessinConverti struct {
	json           []byte
	elements       int
	images         int // images intégrées (ajoutées ou déjà présentes)
	avertissements []string
}

var (
	reTitreDessin = regexp.MustCompile(`^#{1,6}[ \t]+Drawing[ \t]*$`)
	reTitre       = regexp.MustCompile(`^#{1,6}[ \t]`)
	reFichierInt  = regexp.MustCompile(`^([A-Za-z0-9_-]+)[ \t]*:[ \t]*(.*)$`)
)

// lignes découpe le texte en lignes sans fin de ligne (LF ou CRLF).
func lignes(contenu []byte) []string {
	s := strings.TrimPrefix(string(contenu), "\ufeff")
	ls := strings.Split(s, "\n")
	for i, l := range ls {
		ls[i] = strings.TrimSuffix(l, "\r")
	}
	return ls
}

// extraireScene trouve le bloc de dessin et renvoie le JSON de la scène.
// Formats reconnus, sous un titre « ## Drawing » ou « # Drawing » (avec ou
// sans %% autour) : bloc ```compressed-json (LZ-String en base64, sur
// plusieurs lignes), bloc ```json, ou JSON brut (anciennes versions). À
// défaut de titre, le premier bloc ```compressed-json du fichier.
func extraireScene(ls []string) ([]byte, error) {
	// Le bloc de dessin est le dernier du fichier : on part du dernier titre.
	for i := len(ls) - 1; i >= 0; i-- {
		if !reTitreDessin.MatchString(strings.TrimSpace(ls[i])) {
			continue
		}
		if s, ok, err := blocApres(ls, i+1); ok || err != nil {
			return s, err
		}
	}
	for i, l := range ls {
		if strings.TrimSpace(l) == "```compressed-json" {
			s, _, err := blocApres(ls, i)
			return s, err
		}
	}
	return nil, errors.New("bloc « Drawing » introuvable")
}

// blocApres lit le bloc qui suit la ligne debut (lignes vides sautées).
func blocApres(ls []string, debut int) ([]byte, bool, error) {
	i := debut
	for i < len(ls) && strings.TrimSpace(ls[i]) == "" {
		i++
	}
	if i >= len(ls) {
		return nil, false, nil
	}
	l := strings.TrimSpace(ls[i])
	switch {
	case strings.HasPrefix(l, "```"):
		langue := strings.TrimSpace(strings.TrimLeft(l, "`"))
		var corps []string
		ferme := false
		for j := i + 1; j < len(ls); j++ {
			if strings.TrimSpace(ls[j]) == "```" {
				ferme = true
				break
			}
			corps = append(corps, ls[j])
		}
		if !ferme {
			return nil, true, errors.New("bloc de dessin non fermé (``` manquant)")
		}
		texte := strings.Join(corps, "\n")
		switch langue {
		case "compressed-json":
			s, err := lzstring.DecompresserBase64(texte, unitesMaxScene)
			if err != nil {
				return nil, true, fmt.Errorf("décompression impossible : %w", err)
			}
			return []byte(s), true, nil
		case "json", "":
			return []byte(texte), true, nil
		default:
			return nil, true, fmt.Errorf("format de bloc inconnu : %q", langue)
		}
	case strings.HasPrefix(l, "{"):
		var corps []string
		for j := i; j < len(ls) && strings.TrimSpace(ls[j]) != "%%"; j++ {
			corps = append(corps, ls[j])
		}
		return []byte(strings.Join(corps, "\n")), true, nil
	}
	return nil, false, nil
}

// fichiersIntegres lit la section « Embedded Files » : identifiant → valeur
// (« [[image.png]] », « [[image.png|100]] », « ![](data:…) », adresse, LaTeX…).
func fichiersIntegres(ls []string) map[string]string {
	m := map[string]string{}
	dans := false
	for _, l := range ls {
		t := strings.TrimSpace(l)
		switch {
		case reTitre.MatchString(t):
			dans = strings.Contains(t, "Embedded Files")
		case t == "%%" || strings.HasPrefix(t, "```"):
			dans = false
		case dans:
			if sm := reFichierInt.FindStringSubmatch(t); sm != nil {
				m[sm[1]] = strings.TrimSpace(sm[2])
			}
		}
	}
	return m
}

// convertirDessin convertit le contenu d'un fichier *.excalidraw.md en scène
// Excalidraw standard. lire sert à charger les images intégrées.
func convertirDessin(contenu []byte, lire lecteurImage) (dessinConverti, error) {
	var res dessinConverti
	ls := lignes(contenu)
	brut, err := extraireScene(ls)
	if err != nil {
		return res, err
	}
	var scene map[string]json.RawMessage
	dec := json.NewDecoder(bytes.NewReader(brut))
	if err := dec.Decode(&scene); err != nil {
		return res, fmt.Errorf("JSON du dessin invalide : %v", err)
	}
	if scene == nil {
		return res, errors.New("JSON du dessin invalide : objet attendu")
	}
	if t, ok := scene["type"]; ok {
		var typ string
		if json.Unmarshal(t, &typ) != nil || typ != "excalidraw" {
			return res, errors.New("JSON du dessin invalide : « type » différent de « excalidraw »")
		}
	}
	var elements []json.RawMessage
	if err := json.Unmarshal(scene["elements"], &elements); err != nil || scene["elements"] == nil {
		return res, errors.New("JSON du dessin invalide : liste « elements » absente ou incorrecte")
	}
	res.elements = len(elements)

	// Images utilisées par les éléments.
	var ids []string
	vus := map[string]bool{}
	for _, e := range elements {
		var el struct {
			Type      string `json:"type"`
			FileID    string `json:"fileId"`
			IsDeleted bool   `json:"isDeleted"`
		}
		if json.Unmarshal(e, &el) != nil {
			return res, errors.New("JSON du dessin invalide : élément incorrect")
		}
		if el.Type == "image" && el.FileID != "" && !el.IsDeleted && !vus[el.FileID] {
			vus[el.FileID] = true
			ids = append(ids, el.FileID)
		}
	}

	fichiers := map[string]json.RawMessage{}
	if f, ok := scene["files"]; ok && !bytes.Equal(bytes.TrimSpace(f), []byte("null")) {
		if err := json.Unmarshal(f, &fichiers); err != nil {
			return res, errors.New("JSON du dessin invalide : « files » incorrect")
		}
	}
	integres := fichiersIntegres(ls)
	for _, id := range ids {
		if _, deja := fichiers[id]; deja {
			res.images++
			continue
		}
		donnee, avert := chargerImage(id, integres[id], lire)
		if avert != "" {
			res.avertissements = append(res.avertissements, avert)
			continue
		}
		fichiers[id] = donnee
		res.images++
	}

	// Scène de sortie : clés connues dans l'ordre d'Excalidraw, puis les autres.
	sortie := map[string]json.RawMessage{}
	for k, v := range scene {
		sortie[k] = v
	}
	sortie["type"] = json.RawMessage(`"excalidraw"`)
	if _, ok := sortie["version"]; !ok {
		sortie["version"] = json.RawMessage(`2`)
	}
	if _, ok := sortie["source"]; !ok {
		sortie["source"] = json.RawMessage(`"obsidian-excalidraw-plugin"`)
	}
	if a, ok := sortie["appState"]; !ok || bytes.Equal(bytes.TrimSpace(a), []byte("null")) {
		sortie["appState"] = json.RawMessage(`{}`)
	}
	fj, err := json.Marshal(fichiers)
	if err != nil {
		return res, err
	}
	sortie["files"] = fj

	ordre := []string{"type", "version", "source", "elements", "appState", "files"}
	connus := map[string]bool{}
	for _, k := range ordre {
		connus[k] = true
	}
	var autres []string
	for k := range sortie {
		if !connus[k] {
			autres = append(autres, k)
		}
	}
	sort.Strings(autres)
	var b bytes.Buffer
	b.WriteByte('{')
	for i, k := range append(ordre, autres...) {
		if i > 0 {
			b.WriteByte(',')
		}
		kj, _ := json.Marshal(k)
		b.Write(kj)
		b.WriteByte(':')
		b.Write(sortie[k])
	}
	b.WriteByte('}')
	var joli bytes.Buffer
	if err := json.Indent(&joli, b.Bytes(), "", "  "); err != nil {
		return res, fmt.Errorf("JSON du dessin invalide : %v", err)
	}
	joli.WriteByte('\n')
	res.json = joli.Bytes()
	return res, nil
}

// chargerImage prépare l'entrée « files[id] » d'une image. En cas
// d'impossibilité, renvoie un avertissement (le dessin reste converti, l'image
// apparaîtra comme manquante dans Excalidraw).
func chargerImage(id, valeur string, lire lecteurImage) (json.RawMessage, string) {
	type fichierScene struct {
		MimeType string `json:"mimeType"`
		ID       string `json:"id"`
		DataURL  string `json:"dataURL"`
		Created  int64  `json:"created"`
	}
	if valeur == "" {
		return nil, fmt.Sprintf("image %s : absente de la section « Embedded Files »", id)
	}
	// Image déjà intégrée sous forme de data URL : ![](data:…) ou data:…
	if k := strings.Index(valeur, "data:"); k >= 0 && (k == 0 || strings.HasPrefix(valeur, "![")) {
		url := strings.TrimSuffix(valeur[k:], ")")
		mime, _, ok := strings.Cut(strings.TrimPrefix(url, "data:"), ";")
		if !ok || !strings.HasPrefix(mime, "image/") {
			return nil, fmt.Sprintf("image %s : adresse « data: » non reconnue", id)
		}
		j, _ := json.Marshal(fichierScene{MimeType: mime, ID: id, DataURL: url})
		return j, ""
	}
	ls := liens.Analyser([]byte(valeur))
	if len(ls) == 0 || ls[0].Cible == "" {
		switch {
		case strings.HasPrefix(valeur, "$$"):
			return nil, fmt.Sprintf("image %s : formule LaTeX non convertible (%s)", id, abreger(valeur))
		case strings.Contains(valeur, "://"):
			return nil, fmt.Sprintf("image %s : image distante non intégrée (%s)", id, abreger(valeur))
		}
		return nil, fmt.Sprintf("image %s : référence non reconnue (%s)", id, abreger(valeur))
	}
	cible := ls[0].Cible
	img, err := lire(cible)
	switch {
	case errors.Is(err, errIntrouvable):
		return nil, fmt.Sprintf("image introuvable dans le coffre : %s", cible)
	case err != nil:
		return nil, fmt.Sprintf("image %s illisible : %v", cible, err)
	}
	if estMarkdown(img.chemin) {
		return nil, fmt.Sprintf("note ou dessin intégré non convertible : %s", img.chemin)
	}
	mime, ok := typeMIMEImage(img.chemin)
	if !ok {
		return nil, fmt.Sprintf("format d'image non pris en charge par Excalidraw : %s", img.chemin)
	}
	j, err := json.Marshal(fichierScene{
		MimeType: mime,
		ID:       id,
		DataURL:  "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(img.donnees),
		Created:  img.date.UnixMilli(),
	})
	if err != nil {
		return nil, fmt.Sprintf("image %s : %v", cible, err)
	}
	return j, ""
}

// abreger coupe un texte pour le rapport.
func abreger(s string) string {
	const max = 80
	if len(s) <= max {
		return s
	}
	k := max
	for k > 0 && (s[k]&0xC0) == 0x80 {
		k--
	}
	return s[:k] + "…"
}
