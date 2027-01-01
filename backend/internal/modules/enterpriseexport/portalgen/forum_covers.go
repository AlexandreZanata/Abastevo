package portalgen

// Cover photos are optional. A post gets one by adding an entry here, keyed by
// the eight-character id at the end of its URL, which survives title edits.
//
// Files live in landing/static/assets/art/ with the content hash in the name,
// listed narrowest first; Width and Height describe the widest one. Only artwork
// with recorded provenance belongs here (see provenance.json beside the files),
// ideally a landscape close to 2:1. Row thumbnails may also reuse this art by
// topic. An optional article cover still requires an explicit assignment.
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
	"b5ce58d8": {
		Files: []forumCoverFile{
			{"/assets/art/forum-mistura-320w.c9c2ff8a.webp", 320},
			{"/assets/art/forum-mistura-640w.043e6087.webp", 640},
			{"/assets/art/forum-mistura-1280w.0dd0a2f0.webp", 1280},
		}, Width: 1280, Height: 720,
		Alt: map[string]string{
			"pt-BR": "Bicos verde e amarelo na bomba de combustível",
			"en":    "Green and yellow nozzles on a fuel pump",
			"es":    "Pistolas verde y amarilla en un surtidor",
		},
	},
	"94f1c3d0": {
		Files: []forumCoverFile{
			{"/assets/art/forum-imposto-320w.df85c170.webp", 320},
			{"/assets/art/forum-imposto-640w.02b2d3f6.webp", 640},
			{"/assets/art/forum-imposto-1280w.aa2e4b83.webp", 1280},
		}, Width: 1280, Height: 720,
		Alt: map[string]string{
			"pt-BR": "Cupom fiscal e calculadora no balcão de um posto",
			"en":    "Receipt and calculator on a filling station counter",
			"es":    "Recibo y calculadora en el mostrador de una estación de servicio",
		},
	},
	"fca5bec9": {
		Files: []forumCoverFile{
			{"/assets/art/forum-semana-320w.62c5fb9a.webp", 320},
			{"/assets/art/forum-semana-640w.3287d57a.webp", 640},
			{"/assets/art/forum-semana-1280w.f58505aa.webp", 1280},
		}, Width: 1280, Height: 720,
		Alt: map[string]string{
			"pt-BR": "Posto de combustíveis em uma rua arborizada",
			"en":    "Filling station on a tree-lined street",
			"es":    "Estación de servicio en una calle arbolada",
		},
	},
	"871c9a4a": {
		Files: []forumCoverFile{
			{"/assets/art/forum-corrida-320w.82e6e73d.webp", 320},
			{"/assets/art/forum-corrida-640w.8a2df7b5.webp", 640},
			{"/assets/art/forum-corrida-1280w.cf7b6736.webp", 1280},
		}, Width: 1280, Height: 720,
		Alt: map[string]string{
			"pt-BR": "Celular com rota no painel de um carro",
			"en":    "Phone showing a route on a car dashboard",
			"es":    "Teléfono con una ruta en el tablero de un auto",
		},
	},
	"26a6e158": {
		Files: []forumCoverFile{
			{"/assets/art/forum-viagem-320w.02ae6db1.webp", 320},
			{"/assets/art/forum-viagem-640w.d7a9caa1.webp", 640},
			{"/assets/art/forum-viagem-1280w.314e566b.webp", 1280},
		}, Width: 1280, Height: 720,
		Alt: map[string]string{
			"pt-BR": "Carro em uma estrada cercada por mata",
			"en":    "Car on a road through a forest",
			"es":    "Auto en una carretera rodeada de bosque",
		},
	},
	"d7131e26": {
		Files: []forumCoverFile{
			{"/assets/art/forum-manutencao-320w.2b55f919.webp", 320},
			{"/assets/art/forum-manutencao-640w.6749e068.webp", 640},
			{"/assets/art/forum-manutencao-1280w.f5f48003.webp", 1280},
		}, Width: 1280, Height: 720,
		Alt: map[string]string{
			"pt-BR": "Medição da pressão de um pneu",
			"en":    "Checking tire pressure",
			"es":    "Medición de la presión de un neumático",
		},
	},
	"5f1b90de": {
		Files: []forumCoverFile{
			{"/assets/art/forum-pane-320w.b3e8121d.webp", 320},
			{"/assets/art/forum-pane-640w.7320908d.webp", 640},
			{"/assets/art/forum-pane-1280w.fb6656f2.webp", 1280},
		}, Width: 1280, Height: 720,
		Alt: map[string]string{
			"pt-BR": "Galão de combustível ao lado de um carro parado",
			"en":    "Fuel can next to a parked car",
			"es":    "Bidón de combustible junto a un auto detenido",
		},
	},
	"04be5d5d": {
		Files: []forumCoverFile{
			{"/assets/art/forum-eletrico-320w.63c6b9ac.webp", 320},
			{"/assets/art/forum-eletrico-640w.0a831ebe.webp", 640},
			{"/assets/art/forum-eletrico-1280w.a378f18d.webp", 1280},
		}, Width: 1280, Height: 720,
		Alt: map[string]string{
			"pt-BR": "Cabo conectado a um carro elétrico",
			"en":    "Charging cable plugged into an electric car",
			"es":    "Cable conectado a un auto eléctrico",
		},
	},
	"44093819": {
		Files: []forumCoverFile{
			{"/assets/art/forum-pesquisa-320w.61ca9c0d.webp", 320},
			{"/assets/art/forum-pesquisa-640w.f68909e9.webp", 640},
			{"/assets/art/forum-pesquisa-1280w.04b295e8.webp", 1280},
		}, Width: 1280, Height: 720,
		Alt: map[string]string{
			"pt-BR": "Prancheta de pesquisa em um posto",
			"en":    "Survey clipboard at a filling station",
			"es":    "Planilla de encuesta en una estación de servicio",
		},
	},
	"3c8b784f": {
		Files: []forumCoverFile{
			{"/assets/art/forum-escolha-320w.ead06bd8.webp", 320},
			{"/assets/art/forum-escolha-640w.0b4796b7.webp", 640},
			{"/assets/art/forum-escolha-1280w.fc2828b1.webp", 1280},
		}, Width: 1280, Height: 720,
		Alt: map[string]string{
			"pt-BR": "Dois bicos de abastecimento lado a lado",
			"en":    "Two fuel nozzles side by side",
			"es":    "Dos pistolas de combustible lado a lado",
		},
	},
	// Annual review of five fuels.
	"c4623570": {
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

// Unassigned stories receive local art after publication, independent of
// their title, language, position in the feed or original scheduling mode.
var forumCategoryArt = map[string]string{
	"FUELS":          "b5ce58d8",
	"DRIVER_ECONOMY": "871c9a4a",
	"ABASTEVO_DATA":  "44093819",
	"ELECTRIC":       "04be5d5d",
	"TRAFFIC_RULES":  "5f1b90de",
	"VEHICLES_TECH":  "d7131e26",
	"ROADS_MOBILITY": "26a6e158",
}

func (g *generator) forumListImage(post *forumPost, language string) *forumCoverView {
	if cover := g.forumCover(post, language); cover != nil {
		return cover
	}
	return g.coverView(forumCovers[forumCategoryArt[post.Category.Code]], language)
}
