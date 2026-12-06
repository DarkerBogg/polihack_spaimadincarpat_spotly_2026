package locations

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"receiptreviews/internal/cache"
	"receiptreviews/internal/config"
	"receiptreviews/internal/db"
	"receiptreviews/internal/httpx"
	"receiptreviews/internal/maps"
	"receiptreviews/internal/receipt"
	"receiptreviews/internal/storage"
)

// Location is a partner location as shown on the map.
type Location struct {
	BusinessID     uint32   `json:"business_id"`
	Name           string   `json:"name"`
	Address        string   `json:"address"`
	City           string   `json:"city"`
	CountryCode    string   `json:"country_code"`
	MapsPlaceID    string   `json:"maps_place_id"`
	Lat            float64  `json:"lat"`
	Lng            float64  `json:"lng"`
	DistanceMeters *float64 `json:"distance_meters,omitempty"` // search results only
	ReviewCount    int      `json:"review_count"`
	AverageStars   *float64 `json:"average_stars"` // null when no reviews yet
	Score          float64  `json:"score"`         // ranking score (Bayesian average)
	// Promoted: an active partner meeting promotion_rules (min stars and
	// reviews). The app can badge these.
	Promoted bool `json:"promoted"`
}

// Price summarises what reviewers paid, per currency (from business_prices).
type Price struct {
	Currency      string `json:"currency"`
	PricedReviews int    `json:"priced_reviews"`
	MinPaid       string `json:"min_paid"`
	AveragePaid   string `json:"average_paid"`
	MaxPaid       string `json:"max_paid"`
}

// Detail is a location with its price summary.
type Detail struct {
	Location
	AveragePriceLevel *float64 `json:"average_price_level"` // 1-4, from reviews
	Prices            []Price  `json:"prices"`
}

// Review is a review as shown publicly.
type Review struct {
	ReviewID    uint32     `json:"review_id"`
	BusinessID  uint32     `json:"business_id"`
	Author      string     `json:"author"` // "Deleted user" for anonymised accounts
	Stars       int        `json:"stars"`
	Text        string     `json:"text"`
	PriceLevel  *int       `json:"price_level"`
	PostDate    httpx.Date `json:"post_date"`
	EditedAt    *time.Time `json:"edited_at"`
	TotalAmount *string    `json:"total_amount"` // what the receipt said was paid
	Currency    *string    `json:"currency"`
}

// ReviewPage is one page of reviews with a cursor for the next one.
type ReviewPage struct {
	Reviews    []Review `json:"reviews"`
	NextCursor string   `json:"next_cursor,omitempty"` // pass as ?cursor=
}

// Service implements location operations.
type Service struct {
	db       *db.DB
	rank     config.Ranking
	maps     *maps.Client
	scanner  *receipt.Scanner
	store    storage.Store
	search   *cache.Cache[[]Location]
	details  *cache.Cache[*Detail]
	firstPgs *cache.Cache[*ReviewPage]
}

// NewService wires the location service.
func NewService(d *db.DB, rank config.Ranking, m *maps.Client, sc *receipt.Scanner, st storage.Store) *Service {
	ttl := rank.CacheTTL.Duration
	return &Service{
		db: d, rank: rank, maps: m, scanner: sc, store: st,
		search:   cache.New[[]Location](ttl, 50_000),
		details:  cache.New[*Detail](ttl, 50_000),
		firstPgs: cache.New[*ReviewPage](ttl, 50_000),
	}
}

// Invalidate drops this server's cached copies of a location after it
// changed. Other servers catch up within the cache TTL.
func (s *Service) Invalidate(businessID uint32) {
	id := strconv.FormatUint(uint64(businessID), 10)
	s.details.Delete(id)
	for _, l := range []int{10, 20, 50} { // the common page sizes
		s.firstPgs.Delete(id + ":" + strconv.Itoa(l))
	}
}

// score is the Bayesian average used for ranking.
func (s *Service) score(count, sum int) float64 {
	den := s.rank.PriorWeight + float64(count)
	if den == 0 {
		return 0
	}
	return math.Round((s.rank.PriorWeight*s.rank.PriorMean+float64(sum))/den*1000) / 1000
}

// locationCols is the shared select list. It joins partners (only active
// partners are public), the rating cache, and the single promotion_rules row.
const locationCols = `
	b.business_id, b.business_name, COALESCE(b.address, ''), COALESCE(b.city, ''), b.country_code,
	COALESCE(b.maps_place_id, ''), ST_Y(b.geo), ST_X(b.geo),
	COALESCE(c.review_count, 0), COALESCE(c.stars_sum, 0), pr.min_reviews, pr.min_stars`

const locationJoins = `
	FROM businesses b
	JOIN partners p ON p.business_id = b.business_id AND p.last_relevant_date >= CURRENT_DATE
	LEFT JOIN business_rating_cache c ON c.business_id = b.business_id
	CROSS JOIN promotion_rules pr`

// scanLocation reads locationCols (plus any extra destinations) into l.
func (s *Service) scanLocation(sc interface{ Scan(...any) error }, l *Location, extra ...any) error {
	var (
		sum        int
		minReviews int
		minStars   float64
	)
	dest := append([]any{&l.BusinessID, &l.Name, &l.Address, &l.City, &l.CountryCode, &l.MapsPlaceID,
		&l.Lat, &l.Lng, &l.ReviewCount, &sum, &minReviews, &minStars}, extra...)
	if err := sc.Scan(dest...); err != nil {
		return err
	}
	if l.ReviewCount > 0 {
		avg := math.Round(float64(sum)/float64(l.ReviewCount)*100) / 100
		l.AverageStars = &avg
		l.Promoted = l.ReviewCount >= minReviews && avg >= minStars
	}
	l.Score = s.score(l.ReviewCount, sum)
	return nil
}

// Search returns the top partner locations within radius metres of
// (lat, lng), best score first. This is the hot path of the whole API:
//   - one query: bounding box on the coordinates, then exact distance. It
//     deliberately avoids MBRContains and the SPATIAL index, because some
//     MariaDB versions fail spatial index searches with a bogus error 1207
//     ("Update locks cannot be acquired during a READ UNCOMMITTED
//     transaction"). Partner locations are few enough that this costs
//     little; at very large scale add indexed lat/lng columns instead.
//   - ratings come from the trigger-maintained cache, not AVG() over reviews
//   - results are cached per ~100 m grid cell and radius for a few seconds,
//     and concurrent identical searches share one query
//   - it runs on the read replica when one is configured
//
// query optionally filters by name (see normalizeQuery).
func (s *Service) Search(ctx context.Context, lat, lng, radius float64, query string) ([]Location, error) {
	if !validCoords(lat, lng) {
		return nil, httpx.BadRequest("invalid_coordinates", "lat must be -90..90 and lng -180..180.")
	}
	query, err := normalizeQuery(query)
	if err != nil {
		return nil, err
	}
	if radius <= 0 {
		radius = s.rank.DefaultRadiusMeters
	}
	radius = math.Min(radius, s.rank.MaxRadiusMeters)
	// Snap to a ~110 m grid and 100 m radius steps so nearby users share
	// cache entries. The error this introduces is far below GPS accuracy in
	// a city.
	lat, lng = math.Round(lat*1000)/1000, math.Round(lng*1000)/1000
	radius = math.Max(100, math.Round(radius/100)*100)
	key := fmt.Sprintf("geo:%.3f:%.3f:%.0f:%s", lat, lng, radius, query)
	return s.search.GetOrLoad(ctx, key, func(ctx context.Context) ([]Location, error) {
		return s.searchDB(ctx, lat, lng, radius, query)
	})
}

// maxQueryLen caps the name filter; longer input is a client bug or abuse.
const maxQueryLen = 100

// normalizeQuery trims and lowercases a name filter so equivalent searches
// share a cache entry. Empty means "no filter".
func normalizeQuery(q string) (string, error) {
	q = strings.ToLower(strings.Join(strings.Fields(q), " "))
	if utf8.RuneCountInString(q) > maxQueryLen {
		return "", httpx.BadRequest("invalid_query", "q must be at most 100 characters.")
	}
	return q, nil
}

// likePattern turns a name filter into a LIKE pattern matching it anywhere,
// with LIKE's own wildcards escaped so "50%" means the text "50%".
func likePattern(q string) string {
	return "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(q) + "%"
}

// nameFilter returns the SQL condition and argument for an optional name
// filter. The column's case- and accent-insensitive collation means "cafe"
// matches "Café".
func nameFilter(q string) (string, []any) {
	if q == "" {
		return "", nil
	}
	return ` AND b.business_name LIKE ?`, []any{likePattern(q)}
}

// SearchCity returns the top partner locations in a city (as the maps
// service names it, e.g. "Cluj-Napoca"), best score first, optionally filtered by
// name. It is for users who type a city instead of sharing their position.
func (s *Service) SearchCity(ctx context.Context, city, query string) ([]Location, error) {
	city = strings.Join(strings.Fields(city), " ")
	if city == "" || utf8.RuneCountInString(city) > 100 {
		return nil, httpx.BadRequest("invalid_city", "city must be 1-100 characters.")
	}
	query, err := normalizeQuery(query)
	if err != nil {
		return nil, err
	}
	key := "city:" + strings.ToLower(city) + ":" + query
	return s.search.GetOrLoad(ctx, key, func(ctx context.Context) ([]Location, error) {
		cond, args := nameFilter(query)
		rows, err := s.db.Replica.QueryContext(ctx, `
			SELECT `+locationCols+locationJoins+`
			WHERE b.city = ?`+cond+`
			ORDER BY (? * ? + COALESCE(c.stars_sum, 0)) / (? + COALESCE(c.review_count, 0)) DESC,
			         COALESCE(c.review_count, 0) DESC, b.business_name ASC
			LIMIT ?`,
			append(append([]any{city}, args...),
				s.rank.PriorWeight, s.rank.PriorMean, s.rank.PriorWeight, s.rank.ResultLimit)...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		out := make([]Location, 0, s.rank.ResultLimit)
		for rows.Next() {
			var l Location
			if err := s.scanLocation(rows, &l); err != nil {
				return nil, err
			}
			out = append(out, l)
		}
		return out, rows.Err()
	})
}

func (s *Service) searchDB(ctx context.Context, lat, lng, radius float64, query string) ([]Location, error) {
	cond, extra := nameFilter(query)
	bb := boundingBox(lat, lng, radius)
	args := append([]any{lng, lat, bb.minLng, bb.maxLng, bb.minLat, bb.maxLat, lng, lat, radius}, extra...)
	args = append(args, s.rank.PriorWeight, s.rank.PriorMean, s.rank.PriorWeight, s.rank.ResultLimit)
	rows, err := s.db.Replica.QueryContext(ctx, `
		SELECT `+locationCols+`, ST_Distance_Sphere(b.geo, POINT(?, ?)) AS dist
		`+locationJoins+`
		WHERE ST_X(b.geo) BETWEEN ? AND ?
		  AND ST_Y(b.geo) BETWEEN ? AND ?
		  AND ST_Distance_Sphere(b.geo, POINT(?, ?)) <= ?`+cond+`
		ORDER BY (? * ? + COALESCE(c.stars_sum, 0)) / (? + COALESCE(c.review_count, 0)) DESC,
		         COALESCE(c.review_count, 0) DESC, dist ASC
		LIMIT ?`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Location, 0, s.rank.ResultLimit)
	for rows.Next() {
		var (
			l    Location
			dist float64
		)
		if err := s.scanLocation(rows, &l, &dist); err != nil {
			return nil, err
		}
		dist = math.Round(dist)
		l.DistanceMeters = &dist
		out = append(out, l)
	}
	return out, rows.Err()
}

var errNotFound = httpx.NotFound("location_not_found", "This place is not on the map.")

// Get returns one public (active partner) location with its price summary.
func (s *Service) Get(ctx context.Context, id uint32) (*Detail, error) {
	return s.details.GetOrLoad(ctx, strconv.FormatUint(uint64(id), 10), func(ctx context.Context) (*Detail, error) {
		d := &Detail{Prices: []Price{}}
		err := s.scanLocation(s.db.Replica.QueryRowContext(ctx,
			`SELECT `+locationCols+locationJoins+` WHERE b.business_id = ?`, id), &d.Location)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, errNotFound
		}
		if err != nil {
			return nil, err
		}
		// Same as the business_prices view, but written against the base
		// tables so it uses idx_reviews_business for this one location.
		rows, err := s.db.Replica.QueryContext(ctx, `
			SELECT rc.currency, COUNT(*), MIN(rc.total_amount), ROUND(AVG(rc.total_amount), 2),
			       MAX(rc.total_amount)
			  FROM reviews rv
			  JOIN receipts rc ON rc.receipt_id = rv.receipt_id AND rc.status = 'verified'
			 WHERE rv.business_id = ? AND rc.total_amount IS NOT NULL
			 GROUP BY rc.currency`, id)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var p Price
			if err := rows.Scan(&p.Currency, &p.PricedReviews, &p.MinPaid, &p.AveragePaid, &p.MaxPaid); err != nil {
				return nil, err
			}
			d.Prices = append(d.Prices, p)
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
		var lvl sql.NullFloat64
		if err := s.db.Replica.QueryRowContext(ctx, `
			SELECT ROUND(AVG(rv.price_level), 1) FROM reviews rv
			  JOIN receipts rc ON rc.receipt_id = rv.receipt_id AND rc.status = 'verified'
			 WHERE rv.business_id = ?`, id).Scan(&lvl); err != nil {
			return nil, err
		}
		if lvl.Valid {
			d.AveragePriceLevel = &lvl.Float64
		}
		return d, nil
	})
}

// ReviewCols selects a public Review from rv (reviews), rc (receipts) and
// u (users). Exported for the reviews package, which returns the same shape.
const ReviewCols = `rv.rec_id, rv.business_id,
	CASE WHEN u.deleted_at IS NULL THEN u.username ELSE 'Deleted user' END,
	rv.stars, rv.review_text, rv.price_level, rv.post_date, rv.edited_at, rc.total_amount, rc.currency`

// ScanReview reads ReviewCols.
func ScanReview(sc interface{ Scan(...any) error }) (Review, error) {
	var (
		r      Review
		lvl    sql.NullInt64
		edited sql.NullTime
		total  sql.NullString
		cur    sql.NullString
		post   time.Time
	)
	err := sc.Scan(&r.ReviewID, &r.BusinessID, &r.Author, &r.Stars, &r.Text, &lvl, &post, &edited, &total, &cur)
	if lvl.Valid {
		v := int(lvl.Int64)
		r.PriceLevel = &v
	}
	if edited.Valid {
		r.EditedAt = &edited.Time
	}
	if total.Valid {
		r.TotalAmount, r.Currency = &total.String, &cur.String
	}
	r.PostDate = httpx.Date(post)
	return r, err
}

// Reviews returns a page of a location's visible reviews, newest first.
// Keyset pagination (WHERE rec_id < cursor) costs the same on page 1000 as
// on page 1, unlike OFFSET.
func (s *Service) Reviews(ctx context.Context, businessID, cursor uint32, limit int) (*ReviewPage, error) {
	if _, err := s.Get(ctx, businessID); err != nil { // 404 unless public; cached
		return nil, err
	}
	load := func(ctx context.Context) (*ReviewPage, error) {
		before := cursor
		if before == 0 {
			before = math.MaxUint32
		}
		// Visible reviews = receipt still verified (same rule as the
		// visible_reviews view, written against base tables for the index).
		rows, err := s.db.Replica.QueryContext(ctx, `
			SELECT `+ReviewCols+`
			  FROM reviews rv
			  JOIN receipts rc ON rc.receipt_id = rv.receipt_id AND rc.status = 'verified'
			  JOIN users u ON u.user_id = rv.user_id
			 WHERE rv.business_id = ? AND rv.rec_id < ?
			 ORDER BY rv.rec_id DESC
			 LIMIT ?`, businessID, before, limit+1) // one extra row tells us if there is a next page
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		page := &ReviewPage{Reviews: make([]Review, 0, limit)}
		for rows.Next() {
			r, err := ScanReview(rows)
			if err != nil {
				return nil, err
			}
			page.Reviews = append(page.Reviews, r)
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
		if len(page.Reviews) > limit {
			page.Reviews = page.Reviews[:limit]
			page.NextCursor = strconv.FormatUint(uint64(page.Reviews[limit-1].ReviewID), 10)
		}
		return page, nil
	}
	if cursor != 0 {
		return load(ctx) // deeper pages are rarely shared; skip the cache
	}
	return s.firstPgs.GetOrLoad(ctx, fmt.Sprintf("%d:%d", businessID, limit), load)
}
