package config

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// dayUnitRE matches day units (e.g. 7d, 1.5d) not supported by time.ParseDuration.
var dayUnitRE = regexp.MustCompile(`(?i)(\d+(?:\.\d+)?)d`)

// ParseFlexibleDuration accepts Go durations plus a "d" (day = 24h) unit, e.g. "7d", "1d12h", "365d".
func ParseFlexibleDuration(s string) (time.Duration, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, fmt.Errorf("empty duration")
	}
	expanded := dayUnitRE.ReplaceAllStringFunc(s, func(m string) string {
		num := m[:len(m)-1]
		n, err := strconv.ParseFloat(num, 64)
		if err != nil {
			return m
		}
		return strconv.FormatFloat(n*24, 'f', -1, 64) + "h"
	})
	return time.ParseDuration(expanded)
}
