package portalgen

// Cover photos are optional. A post gets one by adding an entry here, keyed by
// the eight-character id at the end of its URL, which survives title edits.
//
// Files live in landing/static/assets/art/ with the content hash in the name,
// listed narrowest first; Width and Height describe the widest one. Only artwork
// with recorded provenance belongs here (see provenance.json beside the files),
// ideally a landscape close to 2:1. A post without an entry has no photo column.
type forumCoverFile struct {
	Path  string
	Width int
}

type forumCoverArt struct {
	Files         []forumCoverFile
	Width, Height int
	// Alt describes the photo, by portal language; pt-BR is required.
	Alt map[string]string
}

var forumCovers = map[string]forumCoverArt{
	// Etanol ou gasolina: como fazer a conta antes de abastecer.
	"3c8b784f": {
		Files: []forumCoverFile{{forumPhotoSmall, 480}, {forumPhotoLarge, 789}},
		Width: 789, Height: 426,
		Alt: map[string]string{
			"pt-BR": "Dois bicos de abastecimento em uma bomba de posto",
			"en":    "Two fuel nozzles on a pump at a filling station",
			"es":    "Dos pistolas de carga en un surtidor de una estación",
		},
	},
}

// Cover files are landing files, so the portal may link them.
func init() {
	for _, cover := range forumCovers {
		for _, file := range cover.Files {
			LandingRoutes[file.Path] = true
		}
	}
}
