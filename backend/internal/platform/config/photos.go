package config

import (
	"fmt"
	"strconv"
)

const keyPhotoStrongCompression = "ANPFUEL_PHOTO_STRONG_COMPRESSION"

// loadPhotos reads the switch of the strong compression of stored photos,
// default off (B-BR-M08).
func loadPhotos(cfg *Config, getenv func(string) (string, bool)) error {
	raw, present := getenv(keyPhotoStrongCompression)
	if !present {
		return nil
	}
	enabled, err := strconv.ParseBool(raw)
	if err != nil {
		return fmt.Errorf("%s must be boolean", keyPhotoStrongCompression)
	}
	cfg.PhotoStrongCompression = enabled
	return nil
}
