// Module definition. Only two third-party dependencies, on purpose:
//   - the MariaDB/MySQL driver (talking the wire protocol by hand is not sensible)
//   - golang.org/x/crypto for Argon2id password hashing (never hand-roll crypto)
// Everything else (HTTP routing, JWT, S3 signing, config, caching, rate
// limiting) uses the standard library, which keeps the binary small, the
// supply-chain surface tiny and cross-compilation trivial.
//
// After cloning, run `go mod tidy` once to create go.sum.
module receiptreviews

go 1.22

require (
	github.com/go-sql-driver/mysql v1.8.1
	golang.org/x/crypto v0.31.0
)

require (
	filippo.io/edwards25519 v1.1.0 // indirect
	golang.org/x/sys v0.28.0 // indirect
)
