package locations

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"math"
	"strings"
	"time"

	"receiptreviews/internal/db"
	"receiptreviews/internal/httpx"
	"receiptreviews/internal/maps"
	"receiptreviews/internal/ocr"
	"receiptreviews/internal/receipt"
	"receiptreviews/internal/storage"
	"receiptreviews/internal/tz"
)

// Owned is a location as seen by the business account that owns it. It is
// returned whether or not the location is currently a paying partner.
type Owned struct {
	BusinessID     uint32      `json:"business_id"`
	Name           string      `json:"name"`
	Address        string      `json:"address"`
	City           string      `json:"city"`
	CountryCode    string      `json:"country_code"`
	MapsPlaceID    string      `json:"maps_place_id"`
	RegistrationID string      `json:"registration_id"`
	TimeZone       string      `json:"time_zone"`
	Lat            float64     `json:"lat"`
	Lng            float64     `json:"lng"`
	ReviewCount    int         `json:"review_count"`
	AverageStars   *float64    `json:"average_stars"`
	PartnerUntil   *httpx.Date `json:"partner_until"` // null = not a partner (not shown in the app)
	Visible        bool        `json:"visible"`       // active partner, so shown on the map
}

const ownedCols = `b.business_id, b.business_name, COALESCE(b.address, ''), COALESCE(b.city, ''),
	b.country_code, COALESCE(b.maps_place_id, ''), COALESCE(b.registration_id, ''), b.time_zone,
	ST_Y(b.geo), ST_X(b.geo), COALESCE(c.review_count, 0), COALESCE(c.stars_sum, 0),
	p.last_relevant_date`

const ownedJoins = ` FROM businesses b
	LEFT JOIN business_rating_cache c ON c.business_id = b.business_id
	LEFT JOIN partners p ON p.business_id = b.business_id`

func scanOwned(sc interface{ Scan(...any) error }) (*Owned, error) {
	var (
		o     Owned
		sum   int
		until sql.NullTime
	)
	if err := sc.Scan(&o.BusinessID, &o.Name, &o.Address, &o.City, &o.CountryCode, &o.MapsPlaceID,
		&o.RegistrationID, &o.TimeZone, &o.Lat, &o.Lng, &o.ReviewCount, &sum, &until); err != nil {
		return nil, err
	}
	if o.ReviewCount > 0 {
		avg := math.Round(float64(sum)/float64(o.ReviewCount)*100) / 100
		o.AverageStars = &avg
	}
	if until.Valid {
		d := httpx.Date(until.Time)
		o.PartnerUntil = &d
		y, m, day := time.Now().UTC().Date()
		o.Visible = !until.Time.Before(time.Date(y, m, day, 0, 0, 0, 0, time.UTC))
	}
	return &o, nil
}

// ListOwned returns all locations of a business account.
func (s *Service) ListOwned(ctx context.Context, accountID uint32) ([]Owned, error) {
	rows, err := s.db.Primary.QueryContext(ctx,
		`SELECT `+ownedCols+ownedJoins+` WHERE b.account_id = ? ORDER BY b.business_id LIMIT 1000`, accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Owned{}
	for rows.Next() {
		o, err := scanOwned(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *o)
	}
	return out, rows.Err()
}

// getOwned loads one location, checking ownership.
func (s *Service) getOwned(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, accountID, businessID uint32) (*Owned, error) {
	o, err := scanOwned(q.QueryRowContext(ctx,
		`SELECT `+ownedCols+ownedJoins+` WHERE b.business_id = ? AND b.account_id = ?`, businessID, accountID))
	if errors.Is(err, sql.ErrNoRows) {
		// Same answer for "does not exist" and "not yours": ids of other
		// businesses' locations are not confirmed.
		return nil, httpx.NotFound("location_not_found", "You have no location with this id.")
	}
	return o, err
}

// normalizeRegistrationID uppercases and strips spaces/punctuation:
// "ro 1234-5678" -> "RO12345678". Empty input stays empty.
func normalizeRegistrationID(s string) (string, error) {
	var b strings.Builder
	for _, r := range strings.ToUpper(s) {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	id := b.String()
	if s != "" && (len(id) < 2 || len(id) > 50) {
		return "", httpx.BadRequest("invalid_registration_id", "registration_id must be 2-50 letters and digits.")
	}
	return id, nil
}

// errMapsDown is returned when the maps service (Geoapify) fails.
var errMapsDown = httpx.BadGateway("maps_unavailable", "The maps service is not responding. Try again shortly.")

// placeData fetches and checks a place from the maps service, plus its time
// zone.
func (s *Service) placeData(ctx context.Context, placeID string) (*maps.Place, string, error) {
	p, err := s.maps.PlaceDetails(ctx, placeID)
	if errors.Is(err, maps.ErrPlaceNotFound) {
		return nil, "", httpx.NotFound("place_not_found", "This place could not be found on the map.")
	}
	if err != nil {
		slog.ErrorContext(ctx, "maps place details", "err", err)
		return nil, "", errMapsDown
	}
	if !s.maps.IsEatOrDrink(p) {
		return nil, "", httpx.Unprocessable("not_food_or_drink", "Only places to eat or drink can be added.")
	}
	zone := p.TimeZone
	if zone == "" {
		if zone, err = s.maps.TimeZone(ctx, p.Lat, p.Lng); err != nil {
			slog.ErrorContext(ctx, "maps time zone", "err", err)
			return nil, "", errMapsDown
		}
	}
	return p, zone, nil
}

// PlaceCandidate is a map place a business account may add.
type PlaceCandidate struct {
	PlaceID string `json:"place_id"`
	Name    string `json:"name"`
	Address string `json:"address"`
}

// SearchPlaces finds map places to add. Places known not to be food or drink
// are left out, so the owner only sees choices that can succeed. Results
// without a category are kept; adding one re-checks it against the place's
// full details.
func (s *Service) SearchPlaces(ctx context.Context, query string, bias *maps.SearchBias) ([]PlaceCandidate, error) {
	query = strings.Join(strings.Fields(query), " ")
	if n := len([]rune(query)); n < 2 || n > 200 {
		return nil, httpx.BadRequest("invalid_query", "Type the place's name and address (2-200 characters).")
	}
	places, err := s.maps.SearchText(ctx, query, 8, bias)
	if err != nil {
		slog.ErrorContext(ctx, "maps text search", "err", err)
		return nil, errMapsDown
	}
	out := []PlaceCandidate{}
	for i := range places {
		p := &places[i]
		if len(p.Types) > 0 && !s.maps.IsEatOrDrink(p) {
			continue
		}
		out = append(out, PlaceCandidate{PlaceID: p.ID, Name: p.Name, Address: p.Address})
	}
	return out, nil
}

// ClaimInput is a request to add (or claim) a location.
type ClaimInput struct {
	AccountID      uint32
	PlaceID        string // Geoapify place id, chosen in the app's place search
	RegistrationID string // optional company id (CUI, VAT, EIN...)
	Receipt        []byte // photo of a recent receipt from this location
}

// ClaimError carries the OCR verdict when the proof receipt is rejected.
func claimRejected(reason string, vd receipt.Verdict) error {
	return &httpx.DetailedError{
		Err:     httpx.Unprocessable("receipt_rejected", receipt.Message(reason)),
		Details: map[string]any{"reason": reason, "verdict": vd},
	}
}

// Claim adds a location to a business account. Proof of ownership is a
// recent receipt from the place that shows the account's legal name
// (business_accounts.receipt_name) and, when known, the registration id.
//
// Location data (name, address, coordinates, country, time zone) always
// comes from the maps service, never from the client, so an owner cannot move a
// pin or rename a place to something misleading.
//
// If the place already exists unclaimed (e.g. pre-loaded by us), it is
// claimed; if another account owns it, the request is refused.
//
// A new location is not shown in the app until it becomes a partner (a row in
// partners, managed by billing).
func (s *Service) Claim(ctx context.Context, in ClaimInput) (*Owned, error) {
	if !maps.ValidPlaceID(in.PlaceID) {
		return nil, httpx.BadRequest("invalid_place_id", "place_id is not a valid place id.")
	}
	regID, err := normalizeRegistrationID(in.RegistrationID)
	if err != nil {
		return nil, err
	}

	// Cheap checks first: existing owner, account's legal name, duplicate photo.
	var (
		existingID    uint32
		existingOwner sql.NullInt64
		existingReg   sql.NullString
	)
	err = s.db.Primary.QueryRowContext(ctx,
		`SELECT business_id, account_id, registration_id FROM businesses WHERE maps_place_id = ?`, in.PlaceID).
		Scan(&existingID, &existingOwner, &existingReg)
	switch {
	case errors.Is(err, sql.ErrNoRows):
	case err != nil:
		return nil, err
	case existingOwner.Valid && uint32(existingOwner.Int64) == in.AccountID:
		return nil, httpx.Conflict("already_yours", "This location is already on your account.")
	case existingOwner.Valid:
		return nil, httpx.Conflict("claimed_by_other",
			"Another business account owns this location. Contact support if this is wrong.")
	}
	if existingReg.Valid && existingReg.String != "" {
		if regID != "" && regID != existingReg.String {
			return nil, httpx.Unprocessable("registration_id_mismatch",
				"The registration id does not match the one on file for this location.")
		}
		regID = existingReg.String // the receipt must show the id on file
	}
	var legalName string
	if err := s.db.Primary.QueryRowContext(ctx,
		`SELECT receipt_name FROM business_accounts WHERE account_id = ?`, in.AccountID).Scan(&legalName); err != nil {
		return nil, err
	}

	place, zone, err := s.placeData(ctx, in.PlaceID)
	if err != nil {
		return nil, err
	}

	// Expensive step: OCR the proof receipt.
	scan, err := s.scanner.Read(ctx, in.Receipt, place.CountryCode)
	if err != nil {
		return nil, mapScanErr(err)
	}
	target := receipt.Target{Names: []string{legalName}, RegistrationID: regID, Location: tz.Load(zone)}
	vd := s.scanner.Validator().ForClaim(scan.OCR, scan.Fields, target, time.Now())
	attempt := receipt.NewAttempt("claim", scan, vd)
	attempt.AccountID, attempt.BusinessID = in.AccountID, existingID
	if !vd.Accepted {
		if err := receipt.Record(ctx, s.db.Primary, attempt); err != nil {
			slog.ErrorContext(ctx, "record ocr attempt", "err", err)
		}
		return nil, claimRejected(vd.Reason, vd)
	}

	var businessID uint32
	err = s.db.Tx(ctx, func(tx *sql.Tx) error {
		if existingID != 0 {
			businessID = existingID
			res, err := tx.ExecContext(ctx, `
				UPDATE businesses
				   SET account_id = ?, registration_id = COALESCE(NULLIF(registration_id, ''), NULLIF(?, '')),
				       business_name = ?, address = ?, city = ?, country_code = ?,
				       geo = POINT(?, ?), time_zone = ?
				 WHERE business_id = ? AND account_id IS NULL`,
				in.AccountID, regID, trunc(place.Name, 150), trunc(place.Address, 255), trunc(place.City, 100),
				place.CountryCode, place.Lng, place.Lat, zone, existingID)
			if err != nil {
				return err
			}
			if n, _ := res.RowsAffected(); n == 0 { // someone claimed it a moment ago
				return httpx.Conflict("claimed_by_other", "Another business account just claimed this location.")
			}
		} else {
			res, err := tx.ExecContext(ctx, `
				INSERT INTO businesses (account_id, business_name, maps_place_id, country_code,
				                        registration_id, city, address, geo, time_zone)
				VALUES (?, ?, ?, ?, NULLIF(?, ''), ?, ?, POINT(?, ?), ?)`,
				in.AccountID, trunc(place.Name, 150), place.ID, place.CountryCode, regID,
				trunc(place.City, 100), trunc(place.Address, 255), place.Lng, place.Lat, zone)
			if db.IsDuplicate(err) {
				return httpx.Conflict("claimed_by_other", "Another business account just added this location.")
			}
			if err != nil {
				return err
			}
			id, _ := res.LastInsertId()
			businessID = uint32(id)
		}
		attempt.BusinessID = businessID
		return receipt.Record(ctx, tx, attempt)
	})
	if err != nil {
		return nil, err
	}
	// Keep the proof photo (outside the transaction: storage is not
	// transactional, and the key is derived from the hash, so retrying is safe).
	if err := s.store.Put(ctx, storage.ClaimKey(scan.Image.SHA256), "image/jpeg", scan.Image.JPEG); err != nil {
		slog.ErrorContext(ctx, "store claim photo", "err", err, "business_id", businessID)
	}
	s.Invalidate(businessID)
	return s.getOwned(ctx, s.db.Primary, in.AccountID, businessID)
}

// mapScanErr converts image/OCR failures into client errors.
func mapScanErr(err error) error {
	switch {
	case errors.Is(err, ocr.ErrUnsupportedImage):
		return &httpx.Error{Status: 415, Code: receipt.ReasonUnreadable, Message: receipt.Message(receipt.ReasonUnreadable)}
	case errors.Is(err, ocr.ErrBusy):
		return httpx.Unavailable("ocr_busy", "We are busy reading receipts. Please try again in a few seconds.")
	}
	return err
}

// MapScanErr is mapScanErr for other packages (reviews).
func MapScanErr(err error) error { return mapScanErr(err) }

// UpdateInput lists what an owner may change. Name, address and coordinates
// are not editable directly: RefreshFromMaps re-reads them from the maps
// service, so the owner fixes them on OpenStreetMap and pulls the change.
type UpdateInput struct {
	RegistrationID  *string `json:"registration_id"`
	RefreshFromMaps bool    `json:"refresh_from_maps"`
}

// Update changes an owned location.
func (s *Service) Update(ctx context.Context, accountID, businessID uint32, in UpdateInput) (*Owned, error) {
	cur, err := s.getOwned(ctx, s.db.Primary, accountID, businessID)
	if err != nil {
		return nil, err
	}
	sets, args := []string{}, []any{}
	if in.RegistrationID != nil {
		id, err := normalizeRegistrationID(*in.RegistrationID)
		if err != nil {
			return nil, err
		}
		sets, args = append(sets, "registration_id = NULLIF(?, '')"), append(args, id)
	}
	if in.RefreshFromMaps {
		if cur.MapsPlaceID == "" {
			return nil, httpx.Unprocessable("no_place_id", "This location has no place id to refresh from.")
		}
		place, zone, err := s.placeData(ctx, cur.MapsPlaceID)
		if err != nil {
			return nil, err
		}
		sets = append(sets, "business_name = ?", "address = ?", "city = ?", "country_code = ?",
			"geo = POINT(?, ?)", "time_zone = ?")
		args = append(args, trunc(place.Name, 150), trunc(place.Address, 255), trunc(place.City, 100),
			place.CountryCode, place.Lng, place.Lat, zone)
	}
	if len(sets) > 0 {
		args = append(args, businessID, accountID)
		if _, err := s.db.Primary.ExecContext(ctx,
			`UPDATE businesses SET `+strings.Join(sets, ", ")+` WHERE business_id = ? AND account_id = ?`,
			args...); err != nil {
			return nil, err
		}
		s.Invalidate(businessID)
	}
	return s.getOwned(ctx, s.db.Primary, accountID, businessID)
}

// Remove takes a location off the account. A location without receipts is
// deleted outright. One with receipts is detached instead (account_id set to
// NULL): its receipts and reviews are other people's records and stay valid,
// and the place can be claimed again later with a new proof.
func (s *Service) Remove(ctx context.Context, accountID, businessID uint32) (deleted bool, err error) {
	err = s.db.Tx(ctx, func(tx *sql.Tx) error {
		var owner sql.NullInt64
		err := tx.QueryRowContext(ctx,
			`SELECT account_id FROM businesses WHERE business_id = ? FOR UPDATE`, businessID).Scan(&owner)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && (!owner.Valid || uint32(owner.Int64) != accountID)) {
			return httpx.NotFound("location_not_found", "You have no location with this id.")
		}
		if err != nil {
			return err
		}
		var hasReceipts int
		if err := tx.QueryRowContext(ctx,
			`SELECT EXISTS (SELECT 1 FROM receipts WHERE business_id = ?)`, businessID).Scan(&hasReceipts); err != nil {
			return err
		}
		if hasReceipts == 0 {
			// partners and business_rating_cache rows cascade.
			_, err = tx.ExecContext(ctx, `DELETE FROM businesses WHERE business_id = ?`, businessID)
			deleted = true
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE businesses SET account_id = NULL WHERE business_id = ?`, businessID)
		deleted = false
		return err
	})
	if err == nil {
		s.Invalidate(businessID)
	}
	return deleted, err
}

// trunc cuts s to at most n characters, on a rune boundary.
func trunc(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

// ReviewTarget is what the reviews service needs to validate a receipt for a
// location.
type ReviewTarget struct {
	BusinessID     uint32
	Names          []string // display name and, if claimed, the legal name
	RegistrationID string
	TimeZone       string
	CountryCode    string
}

// ReviewTarget loads a location that can be reviewed right now: it must be
// an active partner. Reads the primary so a just-renewed partner works
// immediately.
func (s *Service) ReviewTarget(ctx context.Context, businessID uint32) (*ReviewTarget, error) {
	t := &ReviewTarget{BusinessID: businessID}
	var (
		name  string
		legal sql.NullString
		reg   sql.NullString
	)
	err := s.db.Primary.QueryRowContext(ctx, `
		SELECT b.business_name, ba.receipt_name, b.registration_id, b.time_zone, b.country_code
		  FROM businesses b
		  JOIN partners p ON p.business_id = b.business_id AND p.last_relevant_date >= CURRENT_DATE
		  LEFT JOIN business_accounts ba ON ba.account_id = b.account_id
		 WHERE b.business_id = ?`, businessID).Scan(&name, &legal, &reg, &t.TimeZone, &t.CountryCode)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errNotFound
	}
	if err != nil {
		return nil, err
	}
	t.Names = []string{name}
	if legal.Valid && legal.String != "" {
		t.Names = append(t.Names, legal.String)
	}
	t.RegistrationID = reg.String
	return t, nil
}
