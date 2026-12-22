package adapters

import (
	"bufio"
	"compress/gzip"
	"errors"
	"io"
	"net/netip"
	"os"
	"sort"
	"strings"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/usage/domain"
)

type ipRange struct {
	first, last netip.Addr
	code        string
}
type Regions []ipRange

// Read the reduced DB-IP Lite file once. No network operation or per-user cache.
func LoadRegions(path string) (Regions, error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		return nil, err
	}
	defer z.Close()
	return ranges(z)
}
func ranges(r io.Reader) (Regions, error) {
	var rows Regions
	scan := bufio.NewScanner(r)
	for scan.Scan() {
		fields := strings.Fields(scan.Text())
		if len(fields) != 3 || len(rows) >= 400000 || !domain.State(fields[2]) {
			return nil, errors.New("invalid regional data")
		}
		lo, e1 := netip.ParseAddr(fields[0])
		hi, e2 := netip.ParseAddr(fields[1])
		if e1 != nil || e2 != nil || lo.Zone() != "" || hi.Zone() != "" || lo.BitLen() != hi.BitLen() || hi.Less(lo) || (len(rows) > 0 && !rows[len(rows)-1].last.Less(lo)) {
			return nil, errors.New("invalid regional range")
		}
		rows = append(rows, ipRange{lo, hi, fields[2]})
	}
	if err := scan.Err(); err != nil {
		return nil, err
	}
	return rows, nil
}
func (r Regions) Lookup(value string) string {
	a, err := netip.ParseAddr(value)
	a = a.Unmap()
	if err != nil || a.IsPrivate() || !a.IsGlobalUnicast() || a.Zone() != "" {
		return "unknown"
	}
	i := sort.Search(len(r), func(i int) bool { return !r[i].last.Less(a) })
	if i == len(r) || a.Less(r[i].first) {
		return "unknown"
	}
	return r[i].code
}
