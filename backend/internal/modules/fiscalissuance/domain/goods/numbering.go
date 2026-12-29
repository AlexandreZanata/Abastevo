package goods

// Numbering holds a reviewed first number and candidate in two independent
// ranges. The lot advances across the issuer's series. The number advances
// only within the selected series. Neither resets on a new month.
type Numbering struct {
	FirstNumber, Number int64
	FirstLot, Lot       int64
}

func (n Numbering) Valid() bool {
	return n.FirstNumber > 0 && n.FirstNumber <= n.Number && n.Number <= 999_999_999 &&
		n.FirstLot > 0 && n.FirstLot <= n.Lot && n.Lot <= 999_999_999_999_999
}

// Next requires the exact pair observed under the exclusive organization lock.
func (n Numbering) Next(number, lot int64) bool {
	return n.Valid() && n.Number == number && n.Lot == lot
}
