# Spotly

Spotly is a mobile app for **receipt-verified reviews** of places to eat and
drink. Anyone can browse spots and read reviews, but you can only post a
review if you photograph a receipt from that place, dated the same day. The
receipt is read on the server (OCR) and checked before the review is
published, so every review on Spotly comes from a real visit. Reviewers earn
discount coupons as they review, which the spots redeem at the till.

The project has two parts:

| Part | Folder | Built with |
|---|---|---|
| **Spotly app** (this folder) | `Spotly/` | React Native, Expo SDK 58, Expo Router, TypeScript |
| **Backend API** | `receiptreviews/` | Go 1.22+, MariaDB, Tesseract OCR, Geoapify |

This README covers the whole system: what it does, how to set it up on your
computer, how each feature works, and how to fix the problems you are most
likely to hit. For the backend's full API reference, see
`receiptreviews/README.md`.

---

## Contents

1. [Features](#1-features)
2. [How it fits together](#2-how-it-fits-together)
3. [Project layout](#3-project-layout)
4. [Setup on Windows, step by step](#4-setup-on-windows-step-by-step)
5. [Setup on macOS and Linux](#5-setup-on-macos-and-linux)
6. [Connecting the phone to the backend](#6-connecting-the-phone-to-the-backend)
7. [Demo data](#7-demo-data)
8. [How the main features work](#8-how-the-main-features-work)
9. [The app in detail](#9-the-app-in-detail)
10. [Configuration reference](#10-configuration-reference)
11. [API overview](#11-api-overview)
12. [Testing](#12-testing)
13. [Troubleshooting](#13-troubleshooting)
14. [Security and privacy](#14-security-and-privacy)
15. [Known limitations and next steps](#15-known-limitations-and-next-steps)

---

## 1. Features

### For people looking for a place

- **Find spots** by typing a city (`Cluj` finds Cluj-Napoca; accents are
  optional, so `Bucuresti` finds București) or by sharing your location
  (everything within 10 km).
- **Filter by name** as you type.
- **Ranked fairly:** spots are sorted by a Bayesian average, so one 5-star
  review doesn't outrank hundreds of reviews averaging 4.8. Well-rated spots
  get a **Top rated** badge.
- **Spot pages** show the address, average rating, what people typically
  spend (taken from the receipts), and every review, with a button that
  opens the spot in Apple Maps (iPhone) or Google Maps (Android).

### For reviewers (personal accounts)

- **Sign up** with a username, email and password; sign in with either the
  username or the email. You stay signed in between app launches.
- **Post a review** with a star rating, at least 40 characters of text, and a
  photo of the same-day receipt, taken with the camera or picked from the
  gallery.
- **Earn coupons** automatically at review milestones (for example 10% off
  every 5 reviews). Coupons appear on the Personal screen with their code,
  discount and expiry date.

### For businesses (business accounts)

- **Sign up** with the company's legal name exactly as printed on its
  receipts.
- **Add a spot** by searching the map for it and uploading a recent receipt
  (up to 7 days old) that shows the legal name. Name, address and position
  always come from the map, so nobody can invent a place or move a pin.
- **See your spots** with their rating and whether each is live on Spotly.
- **Redeem customer coupons** at the till by typing the code.
- **Remove a spot** from your account (its reviews stay on Spotly).

### Built-in safeguards

- A receipt (or the same photo) can only ever be used once.
- Photos are stripped of all metadata, including GPS position, before they
  are stored.
- Passwords are hashed with Argon2id; sessions use short-lived access tokens
  plus refresh tokens.
- Every endpoint is rate-limited.

---

## 2. How it fits together

```
 ┌──────────────────────┐        HTTPS / HTTP (dev)        ┌──────────────────────────┐
 │  Spotly app (Expo)   │  ─────────────────────────────▶  │  receiptreviews (Go)     │
 │  Android / iOS / web │   JSON + multipart (photos)      │  REST API on :8080       │
 └──────────────────────┘  ◀─────────────────────────────  │                          │
                                                           │  ├─ MariaDB (data)       │
                                                           │  ├─ Tesseract (OCR)      │
                                                           │  ├─ Geoapify (map data)  │
                                                           │  └─ Disk or S3 (photos)  │
                                                           └──────────────────────────┘
```

- **The app** only ever talks to the backend. It holds no API keys and no
  sample data.
- **MariaDB** stores accounts, locations, partners, receipts, reviews,
  coupons and a rating cache kept up to date by triggers.
- **Tesseract** reads receipt photos. Romanian (`ron`) and English (`eng`)
  language packs are used by default.
- **Geoapify** (OpenStreetMap data) is used only when a business searches for
  or adds a spot, never when users search, so searching costs nothing.
- **Photos** are saved to a folder on disk in development, or to any
  S3-compatible storage in production.

### Partners

A spot only appears in the app while it is an **active partner**: it needs a
row in the `partners` table whose `last_relevant_date` is today or later.
Adding a spot from a business account does not make it a partner; that is a
commercial decision you make in the database (see
[section 7](#7-demo-data)).

---

## 3. Project layout

### App (`Spotly/`)

```
Spotly/
├── app.json                 Expo configuration (name, icons, plugins)
├── package.json             Dependencies and npm scripts
├── .env.example             Template for EXPO_PUBLIC_API_URL
├── AGENTS.md                Notes for AI coding tools (Expo SDK 58 specifics)
└── src/
    ├── app/                 Screens (Expo Router: one file = one route)
    │   ├── _layout.tsx      Root layout: fonts, AuthProvider, LocationProvider
    │   ├── index.tsx        Animated splash, then home
    │   ├── home.tsx         Location + search
    │   ├── results.tsx      Search results
    │   ├── details.tsx      Spot page with reviews
    │   ├── review.tsx       Write a review + receipt photo
    │   ├── uploaded.tsx     "Uploaded successfully" (+ coupon earned)
    │   ├── credentials.tsx  Sign in / sign up (personal and business)
    │   ├── personal.tsx     Profile, review count, coupons
    │   ├── business.tsx     Business dashboard, coupon redemption
    │   ├── spot.tsx         Add a spot (map search + proof receipt)
    │   ├── submitted.tsx    "Spot submitted"
    │   └── logs.tsx         Dev log viewer (development builds only)
    ├── components/          Shared UI (header, buttons, stars, fields, ...)
    ├── context/
    │   ├── AuthContext.tsx      Signed-in account for every screen
    │   └── LocationContext.tsx  Chosen city or GPS position
    ├── hooks/
    │   └── use-request.ts   Loads API data with loading/error state
    ├── lib/
    │   ├── api.ts           Typed client for every backend endpoint
    │   ├── config.ts        Works out the backend address
    │   ├── session.ts       Saves the session (Keychain/Keystore; localStorage on web)
    │   ├── photos.ts        Camera / gallery picking
    │   ├── log.ts           Development logging + in-memory log for the Dev log screen
    │   ├── alert.ts         Alerts and confirmations that also work on web
    │   ├── format.ts        Distances, dates, review counts, map links
    │   └── navigation.ts    "Go back, or go here if there is no history"
    └── constants/theme.ts   Colours, fonts, spacing
```

### Backend (`receiptreviews/`)

```
receiptreviews/
├── cmd/server/              main.go: wires everything together
├── config.example.jsonc     Annotated example configuration
├── migrations/
│   ├── 001_schema.sql       Base schema
│   ├── 002_backend.sql      Tables and triggers the backend adds
│   ├── 003_city_search.sql  Index for city search
│   ├── seed_demo_romania.sql   Demo data: 30 real Romanian spots + 1 Mega Image (not a migration)
│   └── add_mega_image_cluj.sql Adds just the Mega Image store (demo data)
├── internal/
│   ├── accounts/            Registration, login, profiles
│   ├── auth/                JWT access tokens, refresh tokens, middleware
│   ├── locations/           Search, spot pages, adding/removing spots
│   ├── reviews/             Posting, editing and deleting reviews
│   ├── coupons/             Coupon rules, issuing and redemption
│   ├── receipt/             Reading dates, receipt numbers and totals from OCR text
│   ├── ocr/                 Image preparation + Tesseract
│   ├── maps/                Geoapify client
│   ├── storage/             Disk and S3 photo storage
│   ├── httpx/               JSON, errors, CORS, security headers
│   ├── ratelimit/, cache/, jobs/, db/, config/, server/, tz/
├── Makefile, build.ps1      Build helpers (Linux/macOS, Windows)
└── Dockerfile
```

---

## 4. Setup on Windows, step by step

These steps take a fresh Windows PC to a running backend and the app on your
phone. Run commands in **PowerShell**. Where a step says **Administrator
PowerShell**, right-click PowerShell and choose *Run as administrator*.

### 4.1 Install the tools

| Tool | Install | Check |
|---|---|---|
| Node.js 20+ | `winget install OpenJS.NodeJS.LTS` | `node --version` |
| Go 1.22+ | `winget install GoLang.Go` | `go version` |
| MariaDB 10.5+ | `winget install MariaDB.Server` | see below |
| Tesseract 5 | `winget install UB-Mannheim.TesseractOCR` | see 4.3 |
| Expo Go | From the Play Store / App Store on your phone | |

Close and reopen PowerShell after installing, so new programs are found.

### 4.2 Set up MariaDB

**Make the `mariadb` command available.** The installer doesn't add it to
your PATH. Find the folder and add it (replace `11.4` with your version):

```powershell
Get-ChildItem "C:\Program Files" -Directory -Filter "MariaDB*"
$bin = "C:\Program Files\MariaDB 11.4\bin"
[Environment]::SetEnvironmentVariable("Path", [Environment]::GetEnvironmentVariable("Path", "User") + ";$bin", "User")
```

Open a new PowerShell window and check with `mariadb --version`.

**Make sure the server is running:**

```powershell
Get-Service *maria*
```

If it says `Stopped`, start it in an **Administrator PowerShell**:

```powershell
Start-Service MariaDB
Set-Service MariaDB -StartupType Automatic
```

If no service is listed, re-run the MariaDB installer and keep
*Install as service* and *Enable networking (port 3306)* ticked.

**Create the database.** PowerShell doesn't support `<` to feed a file into a
command, so let MariaDB read the files itself. From the `receiptreviews`
folder:

```powershell
mariadb -u root -p -e "source migrations/001_schema.sql"
mariadb -u root -p -e "source migrations/002_backend.sql"
mariadb -u root -p -e "source migrations/003_city_search.sql"
```

**Create a database user for the backend.** Open the MariaDB prompt with
`mariadb -u root -p` and run (choose your own password; letters and digits
only, so it doesn't break the connection string later):

```sql
CREATE USER 'app'@'localhost' IDENTIFIED BY 'choose-a-password';
CREATE USER 'app'@'127.0.0.1' IDENTIFIED BY 'choose-a-password';
GRANT ALL ON app_demo.* TO 'app'@'localhost';
GRANT ALL ON app_demo.* TO 'app'@'127.0.0.1';
FLUSH PRIVILEGES;
exit
```

The user is created for both `localhost` and `127.0.0.1` because the backend
connects through `127.0.0.1`, which MariaDB may treat as a different host.
Test it:

```powershell
mariadb -u app -p -h 127.0.0.1 -e "SHOW TABLES FROM app_demo"
```

### 4.3 Set up Tesseract (receipt reading)

The Windows installer only includes English. Romanian receipts need the
Romanian language pack as well:

1. Download `ron.traineddata` from
   <https://github.com/tesseract-ocr/tessdata/raw/main/ron.traineddata>.
2. Copy it into Tesseract's language folder (**Administrator PowerShell**):

   ```powershell
   Copy-Item "$env:USERPROFILE\Downloads\ron.traineddata" "C:\Program Files\Tesseract-OCR\tessdata\"
   ```

3. Check that both languages are listed:

   ```powershell
   & "C:\Program Files\Tesseract-OCR\tesseract.exe" --list-langs
   ```

### 4.4 Get a Geoapify key (free, no card)

Sign up at <https://www.geoapify.com>, create a project and copy its API
key. The free plan gives 3,000 credits a day; the backend uses 1–3 credits
only when a business searches for or adds a spot.

### 4.5 Configure the backend

From the `receiptreviews` folder:

```powershell
Copy-Item config.example.jsonc config.jsonc
```

Edit `config.jsonc`:

- **Photo storage:** for local development, store photos on disk instead of
  S3. Replace the `storage` section with:

  ```jsonc
  "storage": {
    "driver": "filesystem",
    "directory": "./data/receipts"
  },
  ```

- **Tesseract path:** in the `ocr` section, set:

  ```jsonc
  "tesseract_path": "C:\\Program Files\\Tesseract-OCR\\tesseract.exe",
  ```

- Keep `"languages": "ron+eng"` in the `ocr` section.
- Keep `"cors_allowed_origins": ["http://localhost:8081"]` if you want to try
  the web version of the app.

### 4.6 Create a start script with your secrets

Secrets don't go in `config.jsonc`; they come from environment variables.
PowerShell forgets `$env:` variables when the window closes, so put them in a
start script.

First generate a JWT signing secret **once** and keep it. A new secret signs
everyone out:

```powershell
$b = New-Object byte[] 48; [Security.Cryptography.RandomNumberGenerator]::Create().GetBytes($b); [Convert]::ToBase64String($b)
```

Create `run-dev.ps1` in the `receiptreviews` folder:

```powershell
# run-dev.ps1 - local secrets. Do NOT commit this file.
$env:RR_DB_DSN       = 'app:choose-a-password@tcp(127.0.0.1:3306)/app_demo'
$env:RR_JWT_SECRET   = 'paste-the-generated-secret-here'
$env:RR_MAPS_API_KEY = 'your-geoapify-key'

go run ./cmd/server -config config.jsonc
```

Keep it out of version control:

```powershell
Add-Content .gitignore "run-dev.ps1"
```

If Windows refuses to run scripts, allow your own scripts once:

```powershell
Set-ExecutionPolicy -Scope CurrentUser RemoteSigned
```

### 4.7 Start the backend

The first time, download the backend's two Go dependencies (needs
internet):

```powershell
go mod tidy
```

Then start it:

```powershell
.\run-dev.ps1
```

You should see a line like
`{"level":"INFO","msg":"listening","addr":":8080",...}`. Check it in a
browser:

- <http://localhost:8080/healthz> → `{"status":"ok"}` (the process is alive)
- <http://localhost:8080/readyz> → `{"status":"ready"}` (the database answers)

If it exits instead, the last log line says what is missing (see
[Troubleshooting](#13-troubleshooting)).

### 4.8 Load demo data (optional but recommended)

```powershell
mariadb -u root -p -e "source migrations/seed_demo_romania.sql"
```

This adds 31 spots in six cities and makes them partners. See
[section 7](#7-demo-data).

### 4.9 Open the firewall for the phone

The phone has to reach two ports on your computer: **8080** (the backend) and
**8081** (the Expo dev server, which also streams logs). In an
**Administrator PowerShell**:

```powershell
New-NetFirewallRule -DisplayName "Spotly backend 8080" -Direction Inbound -Protocol TCP -LocalPort 8080 -Action Allow
New-NetFirewallRule -DisplayName "Expo dev server 8081" -Direction Inbound -Protocol TCP -LocalPort 8081 -Action Allow
```

Also make sure your Wi-Fi network is set to **Private** (Settings → Network &
internet → Wi-Fi → your network). Windows blocks incoming connections on
Public networks.

### 4.10 Start the app

From the `Spotly` folder:

```powershell
npm install
npx expo install --fix
npx expo start -c
```

Scan the QR code with Expo Go (Android) or the Camera app (iPhone). Your
phone must be on the **same Wi-Fi** as the computer. The `-c` flag clears
Expo's cache; use it whenever you replace source files.

To check the phone can reach the backend, open
`http://<your-computer-IP>:8080/healthz` in the phone's browser. Find the IP
with `ipconfig` (the *IPv4 Address* of your Wi-Fi adapter).

---

## 5. Setup on macOS and Linux

The steps are the same as on Windows; only the commands differ.

```bash
# Tools
brew install go mariadb tesseract tesseract-lang node        # macOS
sudo apt install golang mariadb-server tesseract-ocr tesseract-ocr-ron tesseract-ocr-eng nodejs npm   # Debian/Ubuntu

# Database (from receiptreviews/)
mariadb -u root -p < migrations/001_schema.sql
mariadb -u root -p < migrations/002_backend.sql
mariadb -u root -p < migrations/003_city_search.sql

# Secrets (put these in ~/.zshrc or ~/.bashrc, or a run-dev.sh you don't commit)
export RR_DB_DSN='app:choose-a-password@tcp(127.0.0.1:3306)/app_demo'
export RR_JWT_SECRET="$(openssl rand -base64 48)"   # generate once, then keep the value
export RR_MAPS_API_KEY='your-geoapify-key'

# Run
go mod tidy
make run            # or: go run ./cmd/server -config config.jsonc
```

On macOS and Linux, `tesseract` is usually on the PATH, so the default
`tesseract_path` works.

---

## 6. Connecting the phone to the backend

The app works out the backend address in `src/lib/config.ts`:

1. If `EXPO_PUBLIC_API_URL` is set, that address is used.
2. Otherwise, in development, the app assumes the backend runs **on the same
   computer as the Expo dev server**, on port 8080. On the Android emulator,
   `localhost` is translated to `10.0.2.2`.

The address in use is the first line of the in-app **Dev log**
(`API: http://…/v1`).

### Option A: same Wi-Fi (simplest)

Run `npx expo start -c` without a tunnel. Nothing else to configure.

### Option B: Expo tunnel, phone still on the same Wi-Fi

With `npx expo start --tunnel`, the dev server's address becomes an ngrok
address, and the app would wrongly look for the backend there (the request
times out). Point the app at your computer directly: create `.env.local` in
the `Spotly` folder:

```
EXPO_PUBLIC_API_URL=http://192.168.1.23:8080
```

using your computer's IP from `ipconfig`, then restart Expo with `-c`.

### Option C: phone on a different network

The backend needs its own public address. Run `ngrok http 8080` in a second
terminal and put the `https://….ngrok-free.app` address it prints in
`.env.local` as `EXPO_PUBLIC_API_URL`. The address changes every time ngrok
restarts on the free plan.

### Production

Production builds must use an `https://` backend address. Set
`EXPO_PUBLIC_API_URL` for the build.

---

## 7. Demo data

### The seed file

`migrations/seed_demo_romania.sql` adds **31 spots** and makes them partners
until 31 December 2027:

| City | Spots |
|---|---|
| București | Caru' cu Bere, Lacrimi și Sfinți, Hanu' lui Manuc, Café Verona, Casa Doina, Origo |
| Cluj-Napoca | Roata, Samsara Foodhouse, Casa Boema, Olivo Caffe, Roots, Zama, Toulouse Café-Brasserie, Euphoria Biergarten, Mega Image (Str. Constanța 10) |
| Brașov | Sergiana, Bistro de l'Arte, Casa Hirscher, Dei Frati, Pilvax |
| Sibiu | Kulinarium, Crama Sibiul Vechi, Café Wien, Restaurant Hermania |
| Timișoara | Casa Bunicii, Locanda Del Corso, M Bistro, Le Monelline |
| Iași | La Castel, Mamma Mia, Bistro La Noi |

- Names and street addresses come from public listings; map pins are
  approximate (within about 100–200 m).
- These businesses are **not** real Spotly partners. Use the data for local
  testing only.
- The Mega Image store is there for testing with a real supermarket receipt.
  It is listed with the other spots; Spotly has no categories.
- All demo rows are marked with `registration_id = 'DEMOSEED'`. Running the
  file again removes them and adds them back, except spots that already have
  receipts.

### Making any place a partner

```sql
USE app_demo;
SELECT business_id, business_name, city FROM businesses;
INSERT INTO partners (business_id, last_relevant_date) VALUES (14, '2027-12-31')
  ON DUPLICATE KEY UPDATE last_relevant_date = VALUES(last_relevant_date);
```

The spot appears in search within about 30 seconds (the backend caches search
results that long).

### Testing a review with your own receipt

A receipt passes when it shows the spot's name and today's date. To test
with a receipt from a place that isn't in the data, add the place and make it
a partner (see `add_mega_image_cluj.sql` for a ready example), or rename a
demo spot to the name on your receipt:

```sql
UPDATE app_demo.businesses SET business_name = 'Exact Name On Receipt' WHERE business_id = 14;
```

### Resetting a review so you can test again

Deleting a review in the app keeps its receipt, so the same receipt can't be
reused. To test again with the same receipt, delete both. Choose the database
on the command line (`app_demo` after `-p`); MariaDB needs it for this kind of
DELETE:

```powershell
mariadb -u root -p app_demo -e "DELETE rv FROM reviews rv JOIN receipts r ON r.receipt_id = rv.receipt_id JOIN businesses b ON b.business_id = r.business_id WHERE b.business_name = 'Mega Image' AND r.receipt_date = CURDATE(); DELETE r FROM receipts r JOIN businesses b ON b.business_id = r.business_id WHERE b.business_name = 'Mega Image' AND r.receipt_date = CURDATE();"
```

Change the business name and date to match. To also clear unused coupons
(for every user):

```powershell
mariadb -u root -p app_demo -e "DELETE FROM coupons WHERE redeemed_at IS NULL"
```

### Removing all demo data

```sql
DELETE FROM app_demo.businesses WHERE registration_id = 'DEMOSEED';
```

MariaDB refuses to delete spots that have receipts; delete those receipts
first (see above).

---

## 8. How the main features work

### Searching

- **By city:** `GET /v1/locations?city=Cluj&q=roots`. The city matches the
  start of the stored name, case- and accent-insensitive. `q` filters by
  name.
- **By position:** `GET /v1/locations?lat=46.77&lng=23.59&radius_m=10000`.
  The app uses a 10 km radius; the backend allows up to 50 km.
- Only **active partners** are returned, at most 10 per search.
- Results are sorted by **Bayesian average**,
  `(5 × 3.5 + sum of stars) / (5 + number of reviews)`, then by review count,
  then by distance or name.
- Results are cached for 30 seconds per search, so many users searching the
  same area cost one database query.
- The query filters by latitude/longitude ranges and then checks the exact
  distance. It deliberately avoids MariaDB's spatial index, because some
  MariaDB versions fail spatial searches with a bogus error 1207.

### Posting a review

1. The app sends the stars, text and receipt photo as one upload
   (`POST /v1/reviews`).
2. The backend checks the fields and that the spot is an active partner.
3. An exact duplicate photo is rejected before any OCR runs.
4. The photo is prepared: rotated upright using EXIF, shrunk if large,
   contrast-stretched for faded thermal paper, and re-saved as JPEG with
   **all metadata removed**.
5. Tesseract reads it. The receipt is accepted only if:
   - **Legible:** the average word confidence is at least 70 (configurable).
   - **From this place:** the spot's name is on the receipt (diacritics,
     "SRL"/"SA"-style suffixes and small OCR typos are ignored), **or** its
     registration ID is.
   - **Dated today** in the spot's time zone. Yesterday's receipts are
     accepted until 04:00, for late-night bars.
   - **Has a receipt number.** Romanian fiscal receipts print it as
     `BF. 00025`; labels like "Bon fiscal nr", "Receipt #" and "Rechnung Nr"
     are recognised too.
6. The total paid is read from the `TOTAL` line. If OCR puts the amount on
   its own line (common when the total is printed larger), it is taken only
   from a neighbouring line that holds nothing but an amount, so lines like
   `TOTAL TVA 0,41` are never mistaken for the total.
7. The receipt, the review and any coupons earned are saved in one
   transaction. Every attempt, accepted or rejected, is recorded in
   `ocr_attempts`, which is useful for tuning.

If the receipt is rejected, the app shows the backend's message, for example
"Only receipts from today can be used for a review."

### Adding a spot (business accounts)

1. The business searches the map by name and address
   (`GET /v1/business/places`). Only places to eat or drink are listed.
2. It picks the place, optionally enters its registration ID (CUI/VAT
   number), and uploads a receipt from the last 7 days.
3. The receipt must show the account's legal name (and the registration ID,
   if one was entered).
4. Name, address, coordinates, country and time zone come from the map data.
5. The spot is attached to the account but stays **not live** until it is
   added to `partners`.

If a place is missing from the map, the business can add it at
openstreetmap.org; it appears after Geoapify's next data update.

### Coupons

- Rules live in the backend config (`coupons.rules`), for example 10% off
  every 5 reviews, valid 30 days.
- With `distinct_businesses: true`, many receipts from the same spot count as
  one review towards milestones.
- Each coupon stores its own discount, expiry and allowed spots, so changing
  the rules never affects coupons already issued.
- Codes are 12 characters with no look-alikes (no 0/O or 1/I/L). The app
  shows them in groups of four, like `ABCD-EFGH-JKMN`; the business types
  them with or without the dashes.
- A code can be redeemed once, and redemption is rate-limited.

### Sign-in and sessions

- Signing in returns an **access token** (valid 15 minutes) and a **refresh
  token** (valid 30 days).
- The app stores both in the phone's Keychain/Keystore (`expo-secure-store`;
  `localStorage` on web).
- The app renews the access token shortly before it expires, and also
  whenever the backend answers "invalid token", then repeats the request once.
- If the refresh token is rejected, the app signs out and asks you to sign in
  again.
- Changing `RR_JWT_SECRET` invalidates all access tokens. The app renews them
  automatically; refresh tokens stay valid because they are stored in the
  database.

---

## 9. The app in detail

### Screens

| Screen | Route | What it does |
|---|---|---|
| Splash | `/` | Animated logo, then home |
| Home | `/home` | Type a city or use your location; search by name |
| Results | `/results` | Live search (waits 350 ms after you stop typing); pull to refresh |
| Spot page | `/details?id=` | Address, rating, typical spend, reviews ("Show more" pages through them), map link |
| Write a review | `/review?id=` | Stars, text (40–5,000 characters), receipt photo |
| Uploaded | `/uploaded` | Confetti; says if you earned a coupon; returns to the spot page |
| Sign in / up | `/credentials` | Personal and business, sign in and sign up |
| Personal | `/personal` | Username, review count, coupons with codes, sign out |
| Business | `/business` | Your spots and their status, redeem coupons, remove spots, sign out |
| Add a spot | `/spot` | Map search, registration ID, proof receipt |
| Spot submitted | `/submitted` | Confirmation, back to the dashboard |
| Dev log | `/logs` | Development builds only (see below) |

### Talking to the backend

All network code is in `src/lib/api.ts`:

- Every response type mirrors the backend's JSON field names exactly.
- Backend errors arrive as `{ error: { code, message } }`; the app shows
  `message` to the user as-is.
- Network failures and timeouts become clear messages ("Can't reach the
  Spotly server…", "The server took too long…"). Uploads may take up to 60
  seconds, because the receipt is read on the server.
- Photos are sent as real file blobs. Since SDK 58, the global `fetch` on
  Android and iOS is `expo/fetch`, which doesn't accept React Native's old
  `{ uri, name, type }` file objects, so the app uses `expo-file-system`'s
  `File` instead. (If you opt back into React Native's own fetch with
  `EXPO_PUBLIC_USE_RN_FETCH=1`, the app switches to the old style
  automatically.)
- Photos are taken at JPEG quality 0.6 (about 1–2 MB), which uploads quickly
  and is still sharp enough for OCR. On iOS the picker returns JPEG instead
  of HEIC, because the backend reads only JPEG and PNG.
- Spot pages always skip HTTP caches, so a new review shows up right away.

### Development tools

These exist only in development builds; users never see them.

- **Dev log screen:** tap 🐞 on the home screen, or *Open dev log* under the
  upload buttons. It lists the backend address and every request, response,
  error and photo pick, newest first. **Share / copy** sends the whole log to
  another app. Passwords and tokens are always shown as `***`; photos are
  described by type and size only.
- **React Native DevTools:** press **`j`** in the terminal running Expo. The
  same `[spotly]` lines appear in the Console tab.
- **Detailed error messages:** connection errors end with a `[dev]` line
  naming the address the app tried and the device's exact error.

App logs no longer appear in the Expo terminal reliably (React Native moved
them to DevTools), so use the Dev log screen or DevTools.

### npm scripts

| Command | What it does |
|---|---|
| `npm start` | `expo start` |
| `npm run android` / `ios` / `web` | Start and open on that platform |
| `npm run lint` | ESLint (Expo config) |

---

## 10. Configuration reference

### Backend environment variables

| Variable | Required | Purpose |
|---|---|---|
| `RR_DB_DSN` | Yes | MariaDB connection, e.g. `app:pw@tcp(127.0.0.1:3306)/app_demo` |
| `RR_DB_REPLICA_DSN` | No | Read replica for searches; defaults to the main database |
| `RR_JWT_SECRET` | Yes | Signs access tokens; at least 32 characters; keep it stable |
| `RR_JWT_PREVIOUS_SECRET` | No | Old secret still accepted while you rotate to a new one |
| `RR_MAPS_API_KEY` | Yes | Geoapify API key |
| `RR_S3_ACCESS_KEY`, `RR_S3_SECRET_KEY` | With S3 storage | Credentials for photo storage |

### Backend `config.jsonc` (main settings)

| Setting | Default | Meaning |
|---|---|---|
| `server.addr` | `:8080` | Listening address |
| `server.max_upload_bytes` | 10 MiB | Largest accepted photo upload |
| `server.cors_allowed_origins` | `[]` | Browser origins allowed to call the API (web build only) |
| `storage.driver` | `s3` | `filesystem` for local development |
| `ocr.languages` | `eng` (example: `ron+eng`) | Tesseract language packs |
| `ocr.min_confidence` | 70 | Lowest accepted average OCR confidence |
| `receipt.review_grace_hours` | 4 | Until when yesterday's receipts count (local time) |
| `receipt.claim_max_age_days` | 7 | Oldest receipt accepted when adding a spot |
| `receipt.name_match_threshold` | 0.8 | How much of the name must be found on the receipt |
| `maps.allowed_place_types` | catering, bakery, nightclub | Geoapify categories that count as food and drink |
| `ranking.result_limit` | 10 | Results per search |
| `ranking.cache_ttl` | 30s | How long search results are cached |
| `rate_limits.uploads_per_hour` | 20 | Receipt uploads per account per hour |
| `coupons.rules` | see example | Coupon milestones |

`config.example.jsonc` documents every option.

### App

| Variable | Purpose |
|---|---|
| `EXPO_PUBLIC_API_URL` | Backend address (without `/v1`). Put it in `.env.local`; restart Expo with `-c` after changing it |
| `EXPO_PUBLIC_USE_RN_FETCH` | Set to `1` to use React Native's own fetch instead of `expo/fetch` (the app adapts uploads automatically) |

---

## 11. API overview

All endpoints are under `/v1`. Errors always have the shape
`{"error": {"code": "...", "message": "..."}}`.

| Method | Path | Who | Purpose |
|---|---|---|---|
| GET | `/locations?city=` or `?lat=&lng=&radius_m=` (+ `&q=`) | Anyone | Search partner spots |
| GET | `/locations/{id}` | Anyone | Spot page data, including prices |
| GET | `/locations/{id}/reviews?cursor=` | Anyone | Reviews, newest first, paginated |
| POST | `/auth/users/register` | Anyone | Create a personal account |
| POST | `/auth/businesses/register` | Anyone | Create a business account |
| POST | `/auth/login` | Anyone | Sign in (returns tokens) |
| POST | `/auth/refresh` | Anyone | Exchange a refresh token for new tokens |
| POST | `/auth/logout` | Anyone | Revoke a refresh token |
| GET / PATCH / DELETE | `/me` | User | Profile |
| GET | `/me/reviews`, `/me/coupons` | User | Your reviews and coupons |
| POST | `/reviews` | User | Post a review (multipart: `business_id`, `stars`, `review_text`, `receipt`) |
| PATCH / DELETE | `/reviews/{id}` | User | Edit or delete your review |
| GET / PATCH / DELETE | `/business/me` | Business | Business profile |
| GET | `/business/places?q=` | Business | Search the map for a place to add |
| GET / POST | `/business/locations` | Business | List or add spots (multipart: `place_id`, `registration_id`, `receipt`) |
| PATCH / DELETE | `/business/locations/{id}` | Business | Update or remove a spot |
| POST | `/business/coupons/redeem` | Business | Redeem a customer's coupon |

Plus `GET /healthz` and `GET /readyz` for monitoring. The full reference,
with request and response fields, is in `receiptreviews/README.md`.

---

## 12. Testing

### Backend

```powershell
go mod tidy        # once
go vet ./...
go test ./...
```

The tests cover the receipt parser (including a real Mega Image receipt
layout), OCR on sample images, the Geoapify client against a fake server,
access rules for every route, CORS, rate limiting, error handling during
uploads and configuration loading.

### App

```powershell
npm run lint
npx tsc --noEmit
```

`src/hooks/use-theme.ts` is a leftover from the Expo template that nothing
uses and that fails the TypeScript check; delete it if it bothers you.

### Manual test checklist

1. Search `Cluj` → Cluj-Napoca spots appear.
2. Tap the location pin (in a city with demo data) → nearby spots appear.
3. Open a spot → address, rating and reviews load; *See location* opens maps.
4. Sign up as a personal user → you land on the Personal screen.
5. Leave a review with a same-day receipt → "Uploaded successfully", the
   review shows on the spot page, the total paid shows under the review.
6. Try the same receipt again → rejected as already used.
7. Reach a coupon milestone → the coupon appears on the Personal screen.
8. Sign up as a business with the legal name on a receipt → add a spot →
   it shows as *Not live yet* → add it to `partners` → it shows as *Live*.
9. Redeem a coupon code on the Business screen → "Redeemed: 10% off".
10. Close and reopen the app → you are still signed in.

---

## 13. Troubleshooting

Problems are grouped by where they show up. Most were hit during the first
setup of this project.

### Database

| Symptom | Cause | Fix |
|---|---|---|
| `The '<' operator is reserved for future use` | PowerShell has no `<` redirection | Use `mariadb -u root -p -e "source migrations/001_schema.sql"` |
| `mariadb is not recognized` | MariaDB's `bin` folder isn't on PATH | See [4.2](#42-set-up-mariadb) |
| `ERROR 2002 … Can't connect to server on 'localhost' (10061)` | The MariaDB server isn't running, or uses another port | `Get-Service *maria*`, then `Start-Service MariaDB`; check the port with `-P` |
| `ERROR 1396 … CREATE USER failed` | The user already exists | Use `ALTER USER … IDENTIFIED BY …` and repeat the `GRANT` lines |
| `ERROR 1046 … No database selected` on a DELETE with JOINs | MariaDB resolves those table names before the `app_demo.` prefix | Put the database on the command line: `mariadb -u root -p app_demo -e "…"` |
| `Error 1207 … Update locks cannot be acquired during a READ UNCOMMITTED transaction` | A MariaDB bug in spatial index searches (the message is misleading) | Fixed: search no longer uses the spatial index. Make sure your backend has the current `internal/locations/public.go` |

### Backend start-up

The backend checks everything at start and exits with a `"msg":"fatal"` line
naming the problem.

| Message | Fix |
|---|---|
| `tesseract language "ron" is not installed` | Install `ron.traineddata` ([4.3](#43-set-up-tesseract-receipt-reading)), or temporarily set `"languages": "eng"` |
| Missing `RR_DB_DSN` / `RR_JWT_SECRET` / `RR_MAPS_API_KEY` | You started it from a window without the variables. Use `.\run-dev.ps1` ([4.6](#46-create-a-start-script-with-your-secrets)) |
| Database connection refused / access denied | Check MariaDB is running and the password in `RR_DB_DSN` |

### The app can't reach the backend

| Symptom | Cause | Fix |
|---|---|---|
| "The server took too long to answer" while using `--tunnel` | The app looks for the backend at the tunnel address | Use [section 6](#6-connecting-the-phone-to-the-backend) option B or C |
| "Can't reach the Spotly server" for everything | Firewall, Public Wi-Fi profile, or a different network | Open ports 8080/8081 ([4.9](#49-open-the-firewall-for-the-phone)); open `http://<PC-IP>:8080/healthz` on the phone |
| Search works but uploads fail with "Can't reach…" and no `POST /v1/reviews` in the backend log | Old upload code (pre-SDK 58 file objects) | Make sure `src/lib/api.ts` uses `expo-file-system`'s `File`; restart with `npx expo start -c` |
| An upload fails after changing `RR_JWT_SECRET` | Old access token | The app now renews it automatically; if not, sign out and in again |

### Logs

| Symptom | Cause | Fix |
|---|---|---|
| No app logs in the Expo terminal | React Native moved logs to DevTools; "Cannot connect to Expo CLI" also stops terminal logs | Use the Dev log screen (🐞) or press `j` for DevTools; open port 8081 |
| No 🐞 button / no `[spotly]` lines | The phone runs old code; often because Windows *Extract All* created a nested folder | Check `Test-Path src\app\logs.tsx` in the folder Expo serves; copy the files in; `npx expo start -c`; reopen Expo Go |

### Search and spots

| Symptom | Fix |
|---|---|
| A spot doesn't show up | Check it is a partner: `SELECT b.business_id, b.city, p.last_relevant_date FROM businesses b LEFT JOIN partners p ON p.business_id = b.business_id WHERE b.business_name LIKE 'Name%'`. Wait 30 seconds for the cache. |
| A city search finds nothing | Type the local name (`Bucuresti`, not `Bucharest`). The start of the name is enough (`Cluj`). |
| "Use my location" finds nothing | It searches 10 km around the phone. Type a city instead if you are elsewhere. |
| A business can't find its place in "Add a spot" | Add the street or city to the search. If it's missing from OpenStreetMap, add it at openstreetmap.org. |

### Receipts

| Message in the app | Meaning and fix |
|---|---|
| "The photo is too blurry or dark to read. Retake it flat, in good light." | OCR confidence below 70. Flatten the receipt, use even light without shadows, fill the frame. |
| "This receipt does not appear to be from this place." | The spot's name (or registration ID) wasn't found. Check the spot's name in the database matches the receipt. |
| "Only receipts from today can be used for a review." | The receipt's date isn't today in the spot's time zone. |
| "We could not find the date on the receipt." / "…the receipt number." | That part was unreadable or cut off. Retake the photo with the whole receipt in frame. |
| "This receipt has already been used." | That receipt or photo was used before. See [section 7](#resetting-a-review-so-you-can-test-again) to reset it during testing. |
| "The receipt is too old. Use a recent one." (adding a spot) | Spot receipts must be from the last 7 days. |
| "The company registration number is not on the receipt." (adding a spot) | Leave the registration ID empty, or use a receipt that prints it. |
| Wrong amount under "Typical spend" | Fixed for receipts where OCR splits the total from its label. Correct an existing row with `UPDATE receipts SET total_amount = … WHERE receipt_id = …`. |

---

## 14. Security and privacy

- **Secrets** (`RR_*` variables) never go in `config.jsonc` or in version
  control. Keep `run-dev.ps1` in `.gitignore`.
- **Passwords** are hashed with Argon2id (OWASP 2024 parameters). Login is
  rate-limited per IP.
- **Tokens:** access tokens expire after 15 minutes. Refresh tokens are
  random, stored hashed, rotated on every use, and revoked on sign-out.
- **Receipt photos** are re-encoded with all metadata removed (including
  GPS) before storage, and stored under their SHA-256 hash.
- **The Geoapify key** stays on the server. Geoapify only accepts it in the
  URL, so the backend strips URLs from network error messages to keep the
  key out of logs.
- **CORS** is off unless you list origins; the native apps don't need it.
  Allowing `*` is safe here because the API uses bearer tokens, not cookies.
- **Dev tools** (Dev log, detailed errors) are compiled out of production
  builds, and the log masks passwords and tokens even in development.
- **Demo data** lists real businesses that are not Spotly partners. Don't
  publish it.

---

## 15. Known limitations and next steps

- **No spot photos.** The backend stores none, so spots show a storefront
  icon. Adding photos would need a storage and moderation flow.
- **Partners are managed by hand** in the `partners` table. An admin screen
  or a billing integration would replace that.
- **Map coverage** depends on OpenStreetMap. Small or new places may be
  missing; there is no "permanently closed" check.
- **Search without the spatial index** checks every location's coordinates.
  That is fast for tens of thousands of partner spots; far beyond that, add
  indexed latitude/longitude columns.
- **One currency per receipt.** "Typical spend" is shown per currency.
- **Reviews can't be edited in the app** yet, although the API supports it
  (`PATCH /v1/reviews/{id}`). The same goes for viewing your own reviews
  (`GET /v1/me/reviews`) and editing a business profile.
- **License:** `LICENSE` is the MIT license from Expo's project template
  (© 650 Industries). Replace it with your own before publishing.

---

## Credits

- Map data © OpenStreetMap contributors, served by
  [Geoapify](https://www.geoapify.com). The app shows this attribution on
  every screen with map data, as Geoapify's free plan requires.
- Receipt reading by [Tesseract OCR](https://github.com/tesseract-ocr/tesseract).
- Built with [Expo](https://expo.dev) and React Native.
