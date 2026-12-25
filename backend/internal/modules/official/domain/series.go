package domain

// SeriesMinimumStations is the fewest sellers whose mean, lowest or highest
// price the history series shows, in a city, a state or Brazil (B-BR-HIST-15).
const SeriesMinimumStations = 5

// SeriesMean is the summed price of an area divided by its sellers, rounded
// half up (B-BR-HIST-14). With too few sellers there is none and the week is a
// gap.
func SeriesMean(stations, sumMilli int64) (int64, bool) {
	if stations < SeriesMinimumStations {
		return 0, false
	}
	return (sumMilli + stations/2) / stations, true
}
