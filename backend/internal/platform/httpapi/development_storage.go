package httpapi

import (
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
)

// storageRequestHeaders is everything a signed object operation needs. The
// length travels as the request's own content length.
var storageRequestHeaders = [...]string{"Content-Type", "If-None-Match", "Range"}

// DevelopmentStorageProxy exposes only one private S3 bucket through the
// already owned HTTPS origin. verify judges the request signature before
// anything reaches storage; there is no anonymous bucket policy or console
// route. Composition enables this only in the explicitly bounded
// non-production development environment.
func DevelopmentStorageProxy(bucket string, verify func(*http.Request) error) http.Handler {
	target, _ := url.Parse("http://127.0.0.1:9000")
	return developmentStorageProxy(bucket, target, verify)
}

// DevelopmentStorageServiceProxy preserves public S3 signatures while moving
// the private writer into its singleton staging Service. No arbitrary proxy
// destination is accepted from requests or operator configuration.
func DevelopmentStorageServiceProxy(bucket string, verify func(*http.Request) error) http.Handler {
	target, _ := url.Parse("http://abastevo-temp-storage:9000")
	return developmentStorageProxy(bucket, target, verify)
}

func developmentStorageProxy(bucket string, target *url.URL, verify func(*http.Request) error) http.Handler {
	proxy := &httputil.ReverseProxy{
		Rewrite: func(p *httputil.ProxyRequest) {
			p.SetURL(target)
			// The signature covers the public host.
			p.Out.Host = p.In.Host
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, _ error) {
			WriteError(w, r, 503, "development.media-unavailable", "development media unavailable", nil)
		},
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if bucket != "abastevo-dev-photos" || !strings.HasPrefix(r.URL.Path, "/"+bucket+"/") ||
			(r.Method != http.MethodPut && r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodDelete) ||
			verify == nil || verify(r) != nil {
			WriteError(w, r, 403, "development.media-private", "private development media", nil)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		signed := r.WithContext(r.Context())
		signed.Header, signed.Trailer = http.Header{}, nil
		for _, name := range storageRequestHeaders {
			if values := r.Header[name]; len(values) > 0 {
				signed.Header[name] = values[:1]
			}
		}
		proxy.ServeHTTP(w, signed)
	})
}
