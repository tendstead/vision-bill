package store

import (
	"strings"
	"testing"

	"github.com/shopspring/decimal"
)

// numbers parses "total | price quantity total deposit, ..." with an optional deposit.
func numbers(s string) readNumbers {
	total, list, _ := strings.Cut(s, "|")
	n := readNumbers{total: decimal.RequireFromString(strings.TrimSpace(total))}
	for _, row := range strings.Split(list, ",") {
		f := append(strings.Fields(row), "0")
		n.rows = append(n.rows, rowNumbers{decimal.RequireFromString(f[0]), decimal.RequireFromString(f[1]),
			decimal.RequireFromString(f[2]), decimal.RequireFromString(f[3])})
	}
	return n
}

func TestCountCorrections(t *testing.T) {
	const read = "8 | 1 1 1, 1 1 1, 2 1 2, 4 1 4"
	for name, c := range map[string]struct {
		before, after string
		want          int
	}{
		"unchanged":                    {read, read, 0},
		"reordered":                    {read, "8.00 | 4 1 4, 2 1 2, 1 1 1, 1 1 1", 0},
		"identical rows combined":      {read, "8 | 1 2 2, 2 1 2, 4 1 4", 0},
		"total":                        {read, "9 | 1 1 1, 1 1 1, 2 1 2, 4 1 4", 1},
		"row removed":                  {read, "8 | 1 1 1, 2 1 2, 4 1 4", 1},
		"row added":                    {read, "8 | 1 1 1, 1 1 1, 2 1 2, 4 1 4, 5 1 5", 1},
		"unit price":                   {read, "8 | 1 1 1, 1 1 1, 3 1 3, 4 1 4", 1},
		"quantity of a single row":     {read, "8 | 1 1 1, 1 1 1, 2 1 2, 4 9 36", 1},
		"deposit":                      {read, "8 | 1 1 1, 1 1 1, 2 1 2, 4 1 4 0.25", 1},
		"combined with one row less":   {"4 | 1 1 1, 1 1 1, 1 1 1, 1 1 1", "4 | 1 3 3", 1},
		"several rows and the total":   {read, "7 | 1 1 1, 3 1 3, 5 1 5", 4},
		"every row replaced by others": {read, "8 | 5 1 5, 3 1 3", 4},
	} {
		if n := countCorrections(numbers(c.before), numbers(c.after)); n != c.want {
			t.Errorf("%s: %d, want %d", name, n, c.want)
		}
	}
}
