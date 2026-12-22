package storage

import (
	"net/http"
	"net/url"
	"sync/atomic"
)

// internalRoute is process-wide, like the storage it describes: every server
// transfer of this package reaches the one configured bucket.
var internalRoute atomic.Pointer[endpointRoute]

type endpointRoute struct{ public, internal *url.URL }

// UseInternalEndpoint makes this process reach the storage of the public
// endpoint through an internal address. URLs stay signed for the public host,
// which the request still names, so signatures, stored URLs and the public
// relay do not change. An empty internal address restores the public route.
// Call it once at startup; config validates the address.
func UseInternalEndpoint(public, internal string) error {
	if internal == "" {
		internalRoute.Store(nil)
		return nil
	}
	from, err := parseEndpoint(public)
	if err != nil {
		return err
	}
	to, err := url.Parse(internal)
	if err != nil || to.Host == "" || to.User != nil || (to.Scheme != "http" && to.Scheme != "https") {
		return ErrBadEndpoint
	}
	internalRoute.Store(&endpointRoute{public: from, internal: to})
	return nil
}

type internalTransport struct {
	route *endpointRoute
	base  http.RoundTripper
}

func (t *internalTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	base := t.base
	if base == nil {
		base = http.DefaultTransport
	}
	if r.URL.Scheme != t.route.public.Scheme || r.URL.Host != t.route.public.Host {
		return base.RoundTrip(r)
	}
	routed := r.Clone(r.Context())
	routed.URL.Scheme, routed.URL.Host = t.route.internal.Scheme, t.route.internal.Host
	// The signature covers the public host.
	routed.Host = t.route.public.Host
	return base.RoundTrip(routed)
}
