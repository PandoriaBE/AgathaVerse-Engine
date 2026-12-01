package domain

type HeroMeta struct {
	CutoutURL     string  `json:"cutoutUrl"`
	CutoutWidth   int     `json:"cutoutWidth"`
	CutoutHeight  int     `json:"cutoutHeight"`
	DominantColor string  `json:"dominantColor"`
	QualityScore  float64 `json:"qualityScore"`
}

type HeroAnimeItem struct {
	Anime
	Hero HeroMeta `json:"hero"`
}

type HeroMoviegatItem struct {
	Moviegat
	Hero HeroMeta `json:"hero"`
}

type HeroNovelItem struct {
	Novel
	Hero HeroMeta `json:"hero"`
}

type HeroFeaturedResult struct {
	Category string             `json:"category"`
	Anime    []HeroAnimeItem    `json:"anime,omitempty"`
	Moviegat []HeroMoviegatItem `json:"moviegat,omitempty"`
	Novel    []HeroNovelItem    `json:"novel,omitempty"`
}

func (r HeroFeaturedResult) Len() int {
	switch r.Category {
	case "anime":
		return len(r.Anime)
	case "movie", "kdrama":
		return len(r.Moviegat)
	case "novel":
		return len(r.Novel)
	default:
		return 0
	}
}
