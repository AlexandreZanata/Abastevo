package http

import (
	"context"
	"errors"
	"net/http"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
)

// Failure says what the panel could not answer. Cause is a class of
// httpapi.NoteFailure and never the text of an error. The context of the hook
// carries the request ID.
type Failure struct{ Method, Route, Cause string }

// reportFailure tells Failed once why a request got a 5xx, or a success that
// left a part out. A person who closed the page is not a failure.
func (h Handler) reportFailure(next http.Handler) http.Handler {
	if h.Failed == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		answer := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
		ctx := httpapi.WithFailureNote(r.Context())
		r = r.WithContext(ctx)
		next.ServeHTTP(answer, r)
		cause := httpapi.NotedFailure(ctx)
		partial := cause != "" && answer.Status() < http.StatusBadRequest
		if (answer.Status() < http.StatusInternalServerError && !partial) || errors.Is(ctx.Err(), context.Canceled) {
			return
		}
		if cause == "" {
			if httpapi.ExpectedAnswer(ctx) {
				return
			}
			cause = httpapi.FailureUnknown
		}
		route := "unmatched"
		if matched := chi.RouteContext(ctx); matched != nil && matched.RoutePattern() != "" {
			route = matched.RoutePattern()
		}
		h.Failed(ctx, Failure{Method: r.Method, Route: route, Cause: cause})
	})
}
