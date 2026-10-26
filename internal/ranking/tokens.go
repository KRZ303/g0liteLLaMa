// Package ranking decodes main-model ranking indexes shared by API and benchmarks.
package ranking

import (
	"encoding/json"
	"fmt"
	"strconv"
)

// DecodeTokens accepts JSON integers and digit-only decimal strings.
func DecodeTokens(raw []byte) ([]int, error) {
	var tokens []json.RawMessage
	if err := json.Unmarshal(raw, &tokens); err != nil {
		return nil, err
	}
	indexes := make([]int, len(tokens))
	for i, token := range tokens {
		value := string(token)
		if len(value) > 0 && value[0] == '"' {
			if err := json.Unmarshal(token, &value); err != nil {
				return nil, err
			}
		}
		if len(value) == 0 {
			return nil, fmt.Errorf("invalid ranking index %q", value)
		}
		for _, digit := range value {
			if digit < '0' || digit > '9' {
				return nil, fmt.Errorf("invalid ranking index %q", value)
			}
		}
		index, err := strconv.Atoi(value)
		if err != nil {
			return nil, fmt.Errorf("invalid ranking index %q: %w", value, err)
		}
		indexes[i] = index
	}
	return indexes, nil
}
