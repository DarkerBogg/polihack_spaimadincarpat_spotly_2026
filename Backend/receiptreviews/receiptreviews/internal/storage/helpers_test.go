package storage

import "receiptreviews/internal/config"

// cfgFor builds a minimal S3 config for tests.
func cfgFor(endpoint string, pathStyle bool) config.Storage {
	return config.Storage{Driver: "s3", Endpoint: endpoint, Region: "us-east-1", Bucket: "bucket",
		UsePathStyle: pathStyle, AccessKey: "a", SecretKey: "b"}
}
