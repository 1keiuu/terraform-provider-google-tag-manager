package discovery

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
)

// Normalize rewrites a discovery document in a canonical form: object keys
// sorted, two-space indentation, numbers kept as written and no HTML escaping.
// Google serves the same document with a different key order on each request,
// so normalizing makes the embedded copies change only when their content does.
func Normalize(data []byte) ([]byte, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, fmt.Errorf("decode discovery document: %w", err)
	}
	if _, err := decoder.Token(); err != io.EOF {
		return nil, fmt.Errorf("decode discovery document: unexpected data after the top-level value")
	}

	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(value); err != nil {
		return nil, fmt.Errorf("encode discovery document: %w", err)
	}
	return out.Bytes(), nil
}
