package config

import (
	"strings"
	"testing"
)

// B-BR-M08: strong compression waits for the operator.
func TestStrongPhotoCompressionIsOffUnlessAsked(t *testing.T) {
	for _, c := range []struct {
		env  map[string]string
		want bool
	}{
		{nil, false},
		{map[string]string{keyPhotoStrongCompression: "false"}, false},
		{map[string]string{keyPhotoStrongCompression: "true"}, true},
	} {
		cfg, err := load(envFunc(c.env))
		if err != nil || cfg.PhotoStrongCompression != c.want {
			t.Errorf("%v: %v %v", c.env, cfg.PhotoStrongCompression, err)
		}
	}
	for _, raw := range []string{"", "on", "20", "yes please"} {
		if _, err := load(envFunc(map[string]string{keyPhotoStrongCompression: raw})); err == nil || !strings.Contains(err.Error(), keyPhotoStrongCompression) {
			t.Errorf("%q: %v", raw, err)
		}
	}
}
