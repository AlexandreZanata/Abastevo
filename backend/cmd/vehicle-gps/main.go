// Command vehicle-gps delivers one already signed batch from a reviewed
// local provider bridge. It never listens for network requests.
package main

import (
	"context"
	"fmt"
	"io"
	"os"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/enterprisesuite"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout))
}

func run(args []string, input io.Reader, output io.Writer) int {
	if len(args) != 2 || args[0] != "--config" {
		fmt.Fprintln(output, "usage: vehicle-gps --config <private-file>")
		return 2
	}
	replay, err := enterprisesuite.IngestVehicleGPS(context.Background(), args[1], input)
	if err != nil {
		// No driver, coordinates, credential reference or connection details.
		fmt.Fprintln(output, "not confirmed")
		return 1
	}
	if replay {
		fmt.Fprintln(output, "replayed")
	} else {
		fmt.Fprintln(output, "accepted")
	}
	return 0
}
