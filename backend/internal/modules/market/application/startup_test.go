package application_test

import (
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/market/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/market/snapshot"
)

func BenchmarkOpenFleet(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		get, err := application.Open(snapshot.Files)
		if err != nil || len(get("BR")) == 0 {
			b.Fatal("cannot load the embedded edition", err)
		}
	}
}
