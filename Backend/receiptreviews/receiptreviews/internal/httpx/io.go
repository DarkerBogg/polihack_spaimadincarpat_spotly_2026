package httpx

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// MaxJSONBody caps JSON request bodies. Nothing in this API needs more.
const MaxJSONBody = 64 << 10

// WriteJSON encodes v as the response body with the given status.
func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if v == nil {
		return
	}
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Debug("write json", "err", err) // client disconnected mid-write
	}
}

// DecodeJSON reads one JSON object from the body into dst. It rejects bodies
// over MaxJSONBody, unknown fields (catches client typos early) and trailing
// data.
func DecodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	if ct := r.Header.Get("Content-Type"); ct != "" {
		mt, _, _ := mime.ParseMediaType(ct)
		if mt != "application/json" {
			return &Error{http.StatusUnsupportedMediaType, "unsupported_media_type", "Send application/json."}
		}
	}
	r.Body = http.MaxBytesReader(w, r.Body, MaxJSONBody)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			return &Error{http.StatusRequestEntityTooLarge, "body_too_large", "Request body is too large."}
		}
		return BadRequest("invalid_json", "Request body is not valid JSON for this endpoint: "+err.Error())
	}
	if dec.More() {
		return BadRequest("invalid_json", "Request body must contain a single JSON object.")
	}
	return nil
}

// Upload is a parsed multipart/form-data request with one file.
type Upload struct {
	Fields map[string]string // small text fields
	File   []byte            // the file's bytes
}

// ReadUpload streams a multipart/form-data body without temporary files.
// It expects text fields plus exactly one file part named fileField, capped
// at maxFile bytes. Text fields are capped at 16 KiB each and 32 fields.
func ReadUpload(w http.ResponseWriter, r *http.Request, fileField string, maxFile int64) (*Upload, error) {
	const maxField, maxFields = 16 << 10, 32
	// Overall cap: the file plus generous room for fields and boundaries.
	r.Body = http.MaxBytesReader(w, r.Body, maxFile+maxFields*maxField+64<<10)
	mr, err := r.MultipartReader()
	if err != nil {
		return nil, BadRequest("invalid_multipart", "Send multipart/form-data with a "+fileField+" file.")
	}
	up := &Upload{Fields: map[string]string{}}
	for n := 0; ; n++ {
		if n > maxFields {
			return nil, BadRequest("invalid_multipart", "Too many form fields.")
		}
		part, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, uploadErr(err)
		}
		name := part.FormName()
		if part.FileName() != "" || name == fileField {
			if name != fileField || up.File != nil {
				part.Close()
				return nil, BadRequest("invalid_multipart", "Exactly one file named "+fileField+" is allowed.")
			}
			// Read one byte past the cap to detect oversize files.
			data, err := io.ReadAll(io.LimitReader(part, maxFile+1))
			part.Close()
			if err != nil {
				return nil, uploadErr(err)
			}
			if int64(len(data)) > maxFile {
				return nil, &Error{http.StatusRequestEntityTooLarge, "file_too_large",
					"The photo is larger than " + strconv.FormatInt(maxFile>>20, 10) + " MiB."}
			}
			up.File = data
			continue
		}
		var buf bytes.Buffer
		if _, err := io.Copy(&buf, io.LimitReader(part, maxField+1)); err != nil {
			part.Close()
			return nil, uploadErr(err)
		}
		part.Close()
		if buf.Len() > maxField {
			return nil, BadRequest("field_too_large", "Form field "+name+" is too large.")
		}
		up.Fields[name] = buf.String()
	}
	if len(up.File) == 0 {
		return nil, BadRequest("missing_file", "A "+fileField+" photo is required.")
	}
	return up, nil
}

// uploadErr maps body-reading errors to client errors.
func uploadErr(err error) error {
	var mbe *http.MaxBytesError
	if errors.As(err, &mbe) {
		return &Error{http.StatusRequestEntityTooLarge, "body_too_large", "Upload is too large."}
	}
	return BadRequest("invalid_multipart", "Could not read the upload.")
}

// PathID parses a positive integer path parameter such as {id}.
func PathID(r *http.Request, name string) (uint32, error) {
	v, err := strconv.ParseUint(r.PathValue(name), 10, 32)
	if err != nil || v == 0 {
		return 0, BadRequest("invalid_id", "The "+name+" in the URL is not a valid id.")
	}
	return uint32(v), nil
}

// QueryFloat reads an optional float query parameter.
func QueryFloat(r *http.Request, name string, def float64) (float64, error) {
	s := strings.TrimSpace(r.URL.Query().Get(name))
	if s == "" {
		return def, nil
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, BadRequest("invalid_query", name+" must be a number.")
	}
	return v, nil
}

// QueryInt reads an optional integer query parameter clamped to [min, max].
func QueryInt(r *http.Request, name string, def, min, max int) (int, error) {
	s := strings.TrimSpace(r.URL.Query().Get(name))
	if s == "" {
		return def, nil
	}
	v, err := strconv.Atoi(s)
	if err != nil {
		return 0, BadRequest("invalid_query", name+" must be an integer.")
	}
	if v < min {
		v = min
	}
	if v > max {
		v = max
	}
	return v, nil
}

// HandlerFunc is an HTTP handler that returns an error instead of writing
// it. Handlers stay short: they return a client-safe *Error (or any error,
// which becomes a logged 500) and H writes the response.
type HandlerFunc func(w http.ResponseWriter, r *http.Request) error

// H adapts a HandlerFunc to http.Handler.
func H(fn HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := fn(w, r); err != nil {
			WriteError(w, r, err)
		}
	})
}

// Date is a calendar date serialised as "2006-01-02" (for DATE columns).
type Date time.Time

// MarshalJSON writes the date without a time part.
func (d Date) MarshalJSON() ([]byte, error) {
	return []byte(`"` + time.Time(d).Format(time.DateOnly) + `"`), nil
}
