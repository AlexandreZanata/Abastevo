package main

import "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/config"

// strongCompression answers compact while the switch of B-BR-M08 is on. Nil,
// while it is off, stores the sanitized bytes as they are.
func strongCompression(cfg config.Config, compact func([]byte) []byte) func([]byte) []byte {
	if !cfg.PhotoStrongCompression {
		return nil
	}
	return compact
}
