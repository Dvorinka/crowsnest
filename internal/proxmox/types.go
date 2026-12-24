package proxmox

import (
	"encoding/json"
	"errors"
	"math"
	"strconv"
	"strings"
)

// errInvalidInteger is returned when a numeric JSON field holds a value
// that is not an integer. The raw value is deliberately not echoed.
var errInvalidInteger = errors.New("invalid integer value")

// intish accepts a JSON number, an integral float or a quoted integer.
// Proxmox returns numeric fields inconsistently across endpoints and
// versions; null leaves the value at zero.
type intish int64

func (n *intish) UnmarshalJSON(b []byte) error {
	s := strings.TrimSpace(string(b))
	if s == "" || s == "null" {
		return nil
	}
	if strings.HasPrefix(s, `"`) {
		var quoted string
		if err := json.Unmarshal(b, &quoted); err != nil {
			return err
		}
		s = strings.TrimSpace(quoted)
		if s == "" {
			return nil
		}
	}
	if v, err := strconv.ParseInt(s, 10, 64); err == nil {
		*n = intish(v)
		return nil
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) || f != math.Trunc(f) || math.Abs(f) >= float64(math.MaxInt64) {
		return errInvalidInteger
	}
	*n = intish(f)
	return nil
}

func clampInt(v int) int {
	if v < 0 {
		return 0
	}
	return v
}

func clampInt64(v int64) int64 {
	if v < 0 {
		return 0
	}
	return v
}
