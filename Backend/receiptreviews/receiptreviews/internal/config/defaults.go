package config

import (
	"runtime"
	"time"
)

// Defaults returns a configuration with sensible production defaults. The
// config file only needs to set what differs (plus the required secrets).
func Defaults() *Config {
	d := func(v time.Duration) Duration { return Duration{v} }
	return &Config{
		Server: Server{
			Addr:            ":8080",
			ReadTimeout:     d(30 * time.Second),
			WriteTimeout:    d(60 * time.Second),
			IdleTimeout:     d(120 * time.Second),
			ShutdownTimeout: d(25 * time.Second),
			MaxUploadBytes:  10 << 20, // 10 MiB is plenty for a phone photo
		},
		Database: Database{
			MaxOpenConns:    50,
			MaxIdleConns:    25,
			ConnMaxLifetime: d(5 * time.Minute),
		},
		Auth: Auth{
			Issuer:     "receiptreviews",
			AccessTTL:  d(15 * time.Minute),
			RefreshTTL: d(30 * 24 * time.Hour),
			// OWASP 2024 minimum for Argon2id: 19 MiB, 2 iterations, 1 lane.
			Argon2:              Argon2{MemoryKiB: 19 * 1024, Iterations: 2, Parallelism: 1},
			MaxConcurrentHashes: runtime.NumCPU() * 2,
		},
		Storage: Storage{Driver: "s3"},
		OCR: OCR{
			TesseractPath:  "tesseract",
			Languages:      "eng",
			PSM:            6,
			MinConfidence:  70,
			Timeout:        d(20 * time.Second),
			MaxConcurrent:  runtime.NumCPU(),
			QueueTimeout:   d(10 * time.Second),
			MaxImagePixels: 40_000_000,
		},
		Receipt: Receipt{
			NameMatchThreshold: 0.8,
			ReviewGraceHours:   4,
			ClaimMaxAgeDays:    7,
		},
		Maps: Maps{
			Timeout: d(5 * time.Second),
			AllowedPlaceTypes: []string{
				"catering", // restaurants, cafes, bars, pubs, fast food, ice cream...
				"commercial.food_and_drink.bakery",
				"adult.nightclub",
			},
		},
		Ranking: Ranking{
			PriorMean:           3.5,
			PriorWeight:         5,
			DefaultRadiusMeters: 2000,
			MaxRadiusMeters:     50000,
			ResultLimit:         10,
			CacheTTL:            d(30 * time.Second),
		},
		RateLimits: RateLimits{
			PerIPPerMinute:      300,
			PerAccountPerMinute: 60,
			LoginPerMinute:      10,
			UploadsPerHour:      20,
			RedeemPerMinute:     30,
		},
		Coupons: Coupons{Enabled: true, DistinctBusinesses: true},
		Jobs: Jobs{
			Enabled:                 true,
			RefreshCleanupInterval:  d(1 * time.Hour),
			RatingReconcileInterval: d(24 * time.Hour),
		},
	}
}
