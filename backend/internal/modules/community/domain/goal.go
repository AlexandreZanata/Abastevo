package domain

// minWeeklyGoal keeps the goal of a small city worth a common effort.
const minWeeklyGoal = 5

// WeeklyGoal is how many stations a city should update in one week: a quarter
// of its active stations, rounded up, between 5 and all of them (B-BR-COIN-21).
func WeeklyGoal(activeStations int) int {
	return min(activeStations, max(minWeeklyGoal, (activeStations+3)/4))
}
