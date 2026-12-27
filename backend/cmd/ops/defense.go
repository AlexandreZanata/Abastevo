package main

import (
	"context"
	"errors"
	"io"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/defense/adapters/local"
)

// runDefense talks to the API of this same container (B-BR-DEF-02). It needs
// no database, no network and no operator name: whoever can run it already
// controls the container.
func runDefense(ctx context.Context, args []string, path string, out io.Writer) error {
	if len(args) != 1 || args[0] != local.Stop && args[0] != local.Status && args[0] != local.Clients {
		return errors.New("usage: ops defense stop|status|clients")
	}
	return local.Ask(ctx, path, args[0], out)
}
