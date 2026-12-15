package easel

import (
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"time"
)

// A last line of defence against inadvertently pasted common credentials.
// This is not a classifier for confidential or identifying text.
var credentials = regexp.MustCompile(`(?i)(?:-----BEGIN [^"]*PRIVATE KEY|\b(?:AKIA|ASIA)[0-9A-Z]{16}\b|\b(?:gh[pousr]_|github_pat_|xox[baprs]-|sk-(?:proj-|ant-)?)[A-Za-z0-9_-]{16,}|\bBearer\s+[A-Za-z0-9._-]{8,}|\beyJ[a-z0-9_-]+\.eyJ[a-z0-9_-]+\.[a-z0-9_-]{8,}|(?:password|api[_ -]?key|secret|access[_ -]?token)\s*[:=]\s*[^\s"]+|https?://[^\s"]+)`)

func (s *Sample) UnmarshalJSON(raw []byte) error {
	var x struct {
		Values []*float64 `json:"values"`
		Unit   string     `json:"unit"`
		Label  string     `json:"label"`
		At     time.Time  `json:"at"`
	}
	if err := Decode(raw, &x); err != nil {
		return errors.New("sample needs numeric readings and a timestamp")
	}
	next := Sample{At: x.At, Unit: x.Unit, Label: x.Label}
	for _, v := range x.Values {
		if v == nil {
			return errors.New("sample contains a missing value")
		}
		next.Values = append(next.Values, *v)
	}
	*s = next
	return nil
}

// Reject duplicate fields and excessively nested JSON before conversion.
// Typed decoding alone would silently take the last value of a duplicate.
func unambiguous(d *json.Decoder, depth int) bool {
	if depth > 24 {
		return false
	}
	tok, err := d.Token()
	if err != nil {
		return false
	}
	delim, ok := tok.(json.Delim)
	if !ok {
		return tok != nil
	}
	keys := map[string]bool{}
	for d.More() {
		if delim == '{' {
			name, err := d.Token()
			if err != nil {
				return false
			}
			key, ok := name.(string)
			if !ok || keys[key] {
				return false
			}
			keys[key] = true
		}
		if !unambiguous(d, depth+1) {
			return false
		}
	}
	_, err = d.Token()
	return err == nil
}
func oneValue(d *json.Decoder) bool {
	if !unambiguous(d, 0) {
		return false
	}
	_, err := d.Token()
	return err == io.EOF
}
