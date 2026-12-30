package api2

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// Envelope matches Proxmox VE's standard `/api2/json/` response wrapper (`PVE::APIServer::Formatter::Standard`).
type Envelope struct {
	Data    any               `json:"data"`
	Total   *int              `json:"total,omitempty"`
	Message string            `json:"message,omitempty"`
	Errors  map[string]string `json:"errors,omitempty"`
}

// WriteData writes a 200 (or statusCode) JSON response wrapped in `{"data": payload}`.
func WriteData(w http.ResponseWriter, statusCode int, payload any) {
	writeEnvelope(w, statusCode, Envelope{Data: payload})
}

// WriteDataWithTotal writes a paginated JSON response wrapped in `{"data": payload, "total": total}`.
func WriteDataWithTotal(w http.ResponseWriter, statusCode int, payload any, total int) {
	writeEnvelope(w, statusCode, Envelope{Data: payload, Total: &total})
}

// WriteError writes an error JSON response (`{"data": null, "message": msg, "errors": fieldErrors}`).
func WriteError(w http.ResponseWriter, statusCode int, msg string, fieldErrors map[string]string) {
	if strings.TrimSpace(msg) == "" {
		msg = http.StatusText(statusCode)
	}
	writeEnvelope(w, statusCode, Envelope{
		Data:    nil,
		Message: msg,
		Errors:  fieldErrors,
	})
}

// WriteSpiceVV writes a `.vv` INI file (`application/x-virt-viewer; charset=utf-8`),
// matching Proxmox VE's `/api2/spiceconfig/` formatter.
func WriteSpiceVV(w http.ResponseWriter, vmidFormatted string, body string) {
	w.Header().Set("Content-Type", "application/x-virt-viewer; charset=utf-8")
	if vmidFormatted != "" {
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"vm-%s.vv\"", vmidFormatted))
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, body)
}

func writeEnvelope(w http.ResponseWriter, statusCode int, env Envelope) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(statusCode)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(env)
}

// DecodeParams decodes request parameters into dst from either:
//   - `application/json` body,
//   - `application/x-www-form-urlencoded` body (standard Proxmox VE curl/LWP form encoding), or
//   - URL query parameters (when the body is empty).
func DecodeParams(r *http.Request, dst any, optional bool) error {
	var raw []byte
	if r.Body != nil {
		defer r.Body.Close()
		var err error
		raw, err = io.ReadAll(io.LimitReader(r.Body, 1<<20))
		if err != nil {
			return err
		}
	}
	trimmed := bytes.TrimSpace(raw)
	ct := strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Type")))

	if len(trimmed) == 0 {
		if len(r.URL.RawQuery) > 0 {
			vals, err := url.ParseQuery(r.URL.RawQuery)
			if err == nil && len(vals) > 0 {
				return unmarshalFormValues(vals, dst)
			}
		}
		if optional {
			return nil
		}
		return fmt.Errorf("missing request parameters")
	}

	if strings.Contains(ct, "application/x-www-form-urlencoded") ||
		(!strings.Contains(ct, "application/json") && trimmed[0] != '{' && trimmed[0] != '[') {
		vals, err := url.ParseQuery(string(trimmed))
		if err != nil {
			return fmt.Errorf("invalid form parameters: %w", err)
		}
		return unmarshalFormValues(vals, dst)
	}

	if err := json.Unmarshal(trimmed, dst); err != nil {
		return fmt.Errorf("invalid JSON: %w", err)
	}
	return nil
}

// unmarshalFormValues converts url.Values into JSON and unmarshals into dst, coercing numeric/boolean strings
// when dst expects int/bool fields so both JSON and form-encoded Proxmox VE clients work identically.
func unmarshalFormValues(vals url.Values, dst any) error {
	flat := make(map[string]any, len(vals))
	for k, list := range vals {
		if len(list) == 0 {
			continue
		}
		v := list[len(list)-1]
		flat[k] = v
	}
	rawJSON, err := json.Marshal(flat)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(rawJSON, dst); err == nil {
		return nil
	}

	// Second pass: coerce integers and booleans for typed Go struct fields (e.g. vmid, smp, cores, force).
	coerced := make(map[string]any, len(flat))
	for k, rawVal := range flat {
		s, _ := rawVal.(string)
		if n, convErr := strconv.ParseInt(s, 10, 64); convErr == nil {
			coerced[k] = n
		} else if s == "true" {
			coerced[k] = true
		} else if s == "false" {
			coerced[k] = false
		} else {
			coerced[k] = s
		}
	}
	rawCoerced, err := json.Marshal(coerced)
	if err != nil {
		return err
	}
	return json.Unmarshal(rawCoerced, dst)
}
