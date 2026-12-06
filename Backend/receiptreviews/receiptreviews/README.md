# Receipt-verified reviews: backend

A Go backend for an Android app where people review places to eat and drink.
To post a review, the user must upload a receipt from that place, dated the
same day. The app shows only **partner** locations, which are the ones in the
`partners` table.

- One static binary for Windows, macOS and Linux on x86-64 and ARM64. It
  needs no C toolchain and no runtime.
- Only two third-party Go modules: the MariaDB driver and `golang.org/x/crypto`
  for Argon2id. Routing, JWT, S3 signing, caching, rate limiting and config
  loading use only the standard library.
- OCR uses Tesseract, which runs as a separate process with a limit on how
  many run at once.

---

## 1. Setup

### Requirements

| | |
|---|---|
| Go | 1.22 or newer, only needed to build |
| MariaDB | 10.5 or newer |
| Tesseract | 5.x, plus the language packs you configure |
| Object storage | Any S3-compatible service (AWS S3, Cloudflare R2, Backblaze B2, MinIO), or a local folder for development |
| Geoapify | A free API key from [geoapify.com](https://www.geoapify.com) (free plan: 3,000 credits a day, no card). Used for place search, place details and time zones |

Install Tesseract and the Romanian and English language packs:

| OS | Command |
|---|---|
| Debian/Ubuntu | `sudo apt install tesseract-ocr tesseract-ocr-ron tesseract-ocr-eng` |
| macOS | `brew install tesseract tesseract-lang` |
| Windows | `winget install UB-Mannheim.TesseractOCR`, then set `ocr.tesseract_path` to `C:\\Program Files\\Tesseract-OCR\\tesseract.exe` |

### Steps

```bash
go mod tidy                                   # once: downloads the 2 modules, writes go.sum
mariadb -u root -p < migrations/001_schema.sql
mariadb -u root -p < migrations/002_backend.sql
mariadb -u root -p < migrations/003_city_search.sql
cp config.example.jsonc config.jsonc          # then edit it

export RR_DB_DSN='app:secret@tcp(127.0.0.1:3306)/app_demo'
export RR_JWT_SECRET="$(openssl rand -base64 48)"
export RR_MAPS_API_KEY='...'                  # your Geoapify API key
export RR_S3_ACCESS_KEY='...' RR_S3_SECRET_KEY='...'

make test && make run          # or: go run ./cmd/server -config config.jsonc
make all                       # builds all 6 OS/CPU binaries into bin/ (build.ps1 on Windows)
```

At startup the server checks its configuration, connects to the database, and
confirms that Tesseract runs and has every configured language. If any of
these fail, it exits immediately with a clear message, so problems never
surface on the first user request.

---

## 2. Schema changes (`migrations/002_backend.sql`)

Your schema is unchanged. Migration 002 only adds to it:

| Change | Why |
|---|---|
| `businesses.geo POINT` + `SPATIAL INDEX`, `businesses.time_zone` | Fast radius search, and "same day" judged in the location's local time |
| `business_rating_cache` + 5 triggers | Keeps review count and star sum per business up to date, so "top 10 near me" does not run `AVG()` over every review |
| `ocr_attempts` | Every OCR read, accepted or rejected, with raw text, confidence and parsed fields |
| `receipts.ocr_confidence` | Confidence of the read that verified the receipt |
| `refresh_tokens` | Login sessions; only SHA-256 hashes of the tokens are stored |
| `coupons` | Rewards that have been issued |
| `users.deleted_at` | Accounts are deleted by anonymising them (see §5) |
| `reviews.edited_at`, `idx_reviews_business`, `idx_reviews_user` | Edit timestamp, and indexes for review lists and coupon counts |

The `visible_reviews` view's rule (only reviews whose receipt is `verified`
count) is applied everywhere. Queries are written against the base tables so
that they use the new indexes.

---

## 3. API

Base path `/v1`. All requests and responses are JSON, except the two photo
uploads, which are `multipart/form-data`. Authenticate with
`Authorization: Bearer <access_token>`.

Every error has this shape:

```json
{"error": {"code": "receipt_rejected", "message": "Only receipts from today can be used for a review.",
           "details": {"reason": "date_mismatch", "confidence": 88}}}
```

Have the app branch on `code`. `message` is plain English that can be shown
to the user.

### Public (no login needed, read-only)

| Method | Path | Notes |
|---|---|---|
| GET | `/locations?lat=&lng=&radius_m=&q=` | Up to 10 active partners within the radius (default 2 km, max 50 km), best score first. `q` optionally filters by name |
| GET | `/locations?city=&q=` | Same, for a city typed by the user (matched against the city name from the map data, case- and accent-insensitive) |
| GET | `/locations/{id}` | One location, plus prices paid per currency and average price level |
| GET | `/locations/{id}/reviews?limit=&cursor=` | Visible reviews, newest first. To get the next page, pass back `next_cursor` |

### Authentication

| Method | Path | Body |
|---|---|---|
| POST | `/auth/users/register` | `username`, `email`, `password` |
| POST | `/auth/businesses/register` | `email`, `password`, `receipt_name` (the legal name printed on receipts) |
| POST | `/auth/login` | `account_type` (`user` or `business`), `login` (username or email), `password` |
| POST | `/auth/refresh` | `refresh_token`. Returns a new pair; the old refresh token stops working |
| POST | `/auth/logout` | `refresh_token`, `all` (true logs out every device) |

Register, login and refresh all return `access_token` (valid 15 minutes),
`refresh_token` (valid 30 days), the two expiry times, `account_type` and
`account_id`.

### Users

| Method | Path | Notes |
|---|---|---|
| GET / PATCH / DELETE | `/me` | PATCH: `username`, `email`, `new_password`. Changing email or password requires `current_password`. DELETE requires `password` |
| GET | `/me/reviews` | Your reviews, each with its `receipt_status` |
| GET | `/me/coupons?all=true` | Usable coupons only, or all of them with `all=true` |
| POST | `/reviews` | multipart: `business_id`, `stars` (1-5), `review_text` (40-5000 characters), `price_level` (1-4, optional), `receipt` (photo). Returns `{review, coupons_awarded}` |
| PATCH | `/reviews/{id}` | `stars`, `review_text`, `price_level` (0 clears it). **Author only** |
| DELETE | `/reviews/{id}` | **Author only**. The receipt is kept, so it can't be used for another review |

### Business accounts

| Method | Path | Notes |
|---|---|---|
| GET / PATCH / DELETE | `/business/me` | PATCH: `email`, `receipt_name`, `new_password`. Every change requires `current_password` |
| GET | `/business/places?q=&lat=&lng=` | Finds map places to add (name + address search via Geoapify, optionally biased to a position). Returns `places: [{place_id, name, address}]`, food and drink only. Rate-limited per account because each call uses Geoapify credits |
| GET | `/business/locations` | Your locations, including whether each is a partner (`partner_until`, `visible`) |
| POST | `/business/locations` | multipart: `place_id` (from `/business/places`), `registration_id` (optional), `receipt` (proof photo) |
| PATCH | `/business/locations/{id}` | `registration_id`, `refresh_from_maps`. **Owner only** |
| DELETE | `/business/locations/{id}` | **Owner only**. Deletes the location if it has no receipts; otherwise detaches it from your account |
| POST | `/business/coupons/redeem` | `code`, `business_id` (one of your partner locations) |

Browsers (the Expo web build) can call the API from the origins listed in
`server.cors_allowed_origins`. The Android/iOS app does not need CORS.

`GET /healthz` checks that the process is alive, and `GET /readyz` checks
the database connection. Use them for load-balancer probes.

---

## 4. How the main flows work

### Posting a review

The cheapest checks run first, so bad requests cost little:

1. Check the fields. Check the location is an **active partner**
   (`partners.last_relevant_date >= today`).
2. Hash the photo. An exact duplicate gets `409` before any OCR runs.
3. Prepare the image in Go. This applies the EXIF rotation (phones save
   photos sideways), shrinks large photos, stretches contrast for faded
   thermal paper, and re-encodes a JPEG with **all metadata removed**,
   including any GPS position the phone embedded.
4. Run Tesseract. If every OCR slot stays busy for 10 seconds, the request
   gets `503` and the app should retry.
5. Validate the receipt. It is accepted only if all of these hold:
   - **Legible:** mean word confidence is at least `ocr.min_confidence`
     (default 70).
   - **From this place:** one of its names is on the receipt (diacritics and
     company suffixes such as "SRL" or "GmbH" are ignored, and OCR typos are
     tolerated), **or** its registration ID is. Accepting either one means an
     owner can't block reviews by editing the names they control.
   - **Same day:** the receipt is dated today in the location's own time
     zone. A receipt from yesterday is accepted until 04:00 local time, for
     late-night bars.
   - **Has a receipt number.**
6. Record every attempt, accepted or rejected, in `ocr_attempts`.
7. In one transaction: insert the `receipts` row (`verified`) and the review,
   update the rating cache through the triggers, and issue any coupons earned.
   The same paper receipt (`uq_receipt`) or photo (`image_sha256`) can't be
   used twice.
8. Save the photo to storage under `receipts/ab/cd/<sha256>.jpg`.

### Adding a location to a business account

The business searches for its place in the app (Geoapify, OpenStreetMap data) and uploads a recent
receipt (by default up to 7 days old). The receipt must show the account's
**legal name**, and the registration ID if one is on file. The location's
name, address, coordinates, country and time zone always come from the map data,
never from the app, so an owner can't move a pin or invent a name. A place
already owned by another account is refused. A new location appears on the
map only after you add it to `partners`.

Map data is OpenStreetMap's, served by Geoapify. If a business can't find its
place, it can add it at openstreetmap.org; Geoapify picks up the change
after its next data update. Geoapify's free plan asks apps to show
"Powered by Geoapify" and "© OpenStreetMap contributors"; the Spotly app
shows both on the screens that display map data.

### Nearby search

The `SPATIAL` index finds candidates inside a bounding box, an exact
distance check keeps those inside the circle, and ratings come from the
cache table. Results are sorted by **Bayesian average**,
`(5 × 3.5 + sum of stars) / (5 + number of reviews)`, so one 5-star review
doesn't outrank 400 reviews averaging 4.8. Both numbers are configurable.
Each result has a `promoted` flag for partners that meet `promotion_rules`.
The maps API is **not** called on this path: every result has to be
one of your partners anyway, and calling it per search would cost credits
at your scale.

### Coupons

Rules live in the `coupons.rules` section of the config:

```jsonc
{"id": "every-5", "description": "10% off", "discount_percent": 10, "valid_days": 30, "every": 5}
{"id": "milestones", "discount_percent": 15, "valid_days": 60, "at": [3, 25], "business_ids": [12, 48]}
```

- With `distinct_businesses: true`, ten receipts from the same cafe count as
  one review.
- Each coupon stores its own discount, expiry and allowed locations, so
  editing the rules never changes coupons already issued.
- Deleting a review and posting it again can't earn the same coupon twice.
- Codes are 12 random characters without look-alikes (no 0/O or 1/I/L).
  Redemption is rate-limited and locked, so a code can't be used twice.

---

## 5. Security

- **Passwords:** Argon2id with OWASP parameters, stored in PHC format. Old
  hashes are re-hashed automatically when the parameters are raised. Logins
  for unknown accounts take as long as wrong passwords, so timing doesn't
  reveal who is registered. Login is rate-limited per IP **and** per login
  name.
- **Tokens:** Access tokens are 15-minute HS256 JWTs. Only our exact header
  is accepted, which blocks the `alg:none` and algorithm-confusion attacks.
  The previous secret is still accepted after a rotation. Refresh tokens are
  random, hashed in the database, single-use, and grouped in families: if an
  old one is used again, the whole login is revoked.
- **Authorization:** The route table in `internal/server/routes.go` lists
  every endpoint with its account type. Ownership of a review or location is
  enforced inside the SQL itself (`WHERE ... AND user_id = ?`). Guarded routes
  also check that the account still exists, so a deleted account can't keep
  writing until its token expires.
- **Input:** JSON bodies are limited to 64 KiB and unknown fields are
  rejected. Uploads stream without temporary files and are limited to
  10 MiB. Image dimensions are checked from the header before decoding,
  which blocks decompression bombs. Only JPEG and PNG are accepted. Every
  query uses server-side prepared statements.
- **Privacy:** Photo metadata is removed. Account deletion anonymises the
  user, revokes their sessions, deletes unused coupons and deletes their
  receipt photos. Reviews stay, shown as "Deleted user", together with the
  parsed receipt data, which is the evidence behind them.
- **Errors:** Clients only ever get error codes meant for them. Anything
  unexpected is logged with a request ID and returned as a generic 500.

---

## 6. Running at scale

- **No server-side sessions:** auth needs no database lookup on reads. Run as
  many copies as you need behind a load balancer, and set
  `server.trusted_proxies`.
- **Read replica:** set `database.replica_dsn` and public reads go to it.
- **Hot reads:** search results, location details and the first page of
  reviews are cached on each server for 30 seconds. Simultaneous identical
  requests share one database query. Logged-out responses send
  `Cache-Control: public, max-age=30`, so a CDN can absorb them too.
- **OCR:** one Tesseract process per CPU by default, each limited to one
  thread. To add OCR capacity, add servers.
- **Background jobs:** expired-session cleanup and a nightly rebuild of the
  rating cache run on exactly one server, chosen through a MariaDB
  `GET_LOCK`.
- **Rate limits:** these are per server. With N servers, the effective limit
  is up to N times higher, which is fine for abuse protection. For exact
  global limits, implement `ratelimit.Limiter` on Redis.

---

## 7. Not included, and open points

- **Proof of ownership is only as strong as a receipt.** Any customer holding
  a receipt that shows the company's legal name and registration ID could
  open a business account and claim the location before the real owner does.
  The registration-ID and 7-day checks narrow this, but before launch, add a
  second factor. Two options: a manual approval queue, or a one-time code the
  owner prints as a line on a real receipt.
- **Moderation and partner management.** There are no admin endpoints. To
  reject a receipt, set `receipts.status = 'rejected'`: the review disappears
  and the triggers update the ratings. To manage partners, edit the
  `partners` table from your billing system.
- **OCR accuracy on real receipts.** Tested on a generated receipt photo (read
  correctly at 91.6% confidence, including the EXIF rotation). Real
  thermal-paper photos will vary. Start with `min_confidence` around 70 and
  tune it using the rejected rows in `ocr_attempts`.

## Project layout

```
cmd/server/          main: wiring, HTTP server, graceful shutdown
internal/server/     the route table: every endpoint, its guard and its limit
internal/accounts/   register, login, refresh, profile, deletion
internal/auth/       Argon2id, JWT, refresh-token families, middleware
internal/reviews/    post / edit / delete reviews
internal/locations/  public search and pages; business add/claim/update/remove
internal/coupons/    configurable reward rules, issue, list, redeem
internal/receipt/    field parser, business/date validation, attempt log
internal/ocr/        image preparation (EXIF, contrast) and the Tesseract engine
internal/maps/       Geoapify client: place search, place details, time zones
internal/storage/    S3 (SigV4, standard library only) and filesystem stores
internal/{db,httpx,cache,ratelimit,tz,config,jobs}/  shared plumbing
migrations/          001 = your schema (unchanged), 002 = additions, 003 = city index
```
