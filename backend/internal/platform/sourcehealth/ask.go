package sourcehealth

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"syscall"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/netpolicy"
)

const (
	clientName   = "abastevo-source-health/1"
	askTimeout   = 10 * time.Second
	maxRedirects = 3
)

var errForeignRedirect = errors.New("sourcehealth: sent to another place")

// Asker makes the light request of a source (B-BR-HEALTH-06).
type Asker struct{ Client *http.Client }

// NewAsker opens public addresses only and stays in the place it was sent to.
func NewAsker() Asker {
	dialer := &net.Dialer{Timeout: askTimeout, Control: func(_, address string, _ syscall.RawConn) error {
		target, err := netip.ParseAddrPort(address)
		if err != nil || !netpolicy.PublicUnicastOnly(target.Addr().Unmap()) {
			return errors.New("sourcehealth: not a public address")
		}
		return nil
	}}
	return Asker{Client: &http.Client{
		Timeout:   askTimeout,
		Transport: &http.Transport{Proxy: http.ProxyFromEnvironment, DialContext: dialer.DialContext, DisableKeepAlives: true},
		CheckRedirect: func(next *http.Request, via []*http.Request) error {
			if next.URL.Scheme != "https" || next.URL.Host != via[0].URL.Host || next.URL.User != nil {
				return errForeignRedirect
			}
			if len(via) > maxRedirects {
				return errors.New("sourcehealth: too many redirects")
			}
			return nil
		},
	}}
}

// Ask makes one request, reads at most MaxBytes of the answer and says what it was:
// Answered or the code of a reason. judge reads the start of the answer, and whole
// tells whether that is all of it; nil looks for the marker. An empty code means that
// the caller stopped.
func (a Asker) Ask(ctx context.Context, address Address, judge func(body []byte, whole bool) string) string {
	if judge == nil {
		judge = address.hasMarker
	}
	code := a.ask(ctx, address, judge)
	if ctx.Err() != nil {
		return ""
	}
	return code
}

func (a Asker) ask(ctx context.Context, address Address, judge func([]byte, bool) string) string {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address.URL, nil)
	if err != nil {
		return ReasonSilent
	}
	request.Header.Set("User-Agent", clientName)
	response, err := a.Client.Do(request)
	switch {
	case errors.Is(err, errForeignRedirect):
		return ReasonMoved
	case err != nil:
		return ReasonSilent
	}
	defer func() { _ = response.Body.Close() }()
	switch response.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound, http.StatusGone:
		return ReasonGone
	default:
		return ReasonSilent
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, address.MaxBytes+1))
	if err != nil || len(body) == 0 {
		return ReasonSilent
	}
	if int64(len(body)) > address.MaxBytes {
		return judge(body[:address.MaxBytes], false)
	}
	return judge(body, true)
}

func (a Address) hasMarker(body []byte, whole bool) string {
	if !bytes.Contains(body, []byte(a.Marker)) && (whole || a.MarkerAtStart) {
		return ReasonForm
	}
	return Answered
}
