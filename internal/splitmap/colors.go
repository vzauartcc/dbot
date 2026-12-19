package splitmap

import (
	"slices"
	"strconv"
	"strings"
)

// Level names used by the split endpoints.
const (
	LevelHigh = "high"
	LevelLow  = "low"
)

// UnassignedColor is the fill used for sectors no position owns, matching the
// web UI's '#808080' fallback.
const UnassignedColor = "#808080"

// Palettes ported from SplitMap.vue. ZAU has one color per controllable
// position; neighbor centers cycle a six color palette.
var (
	ZOBColors = []string{"#c62828", "#e65100", "#827717", "#f57f17", "#ff4081", "#ff6e40"}
	ZMPColors = []string{"#1a237e", "#00695c", "#37474f", "#01579b", "#004d40", "#311b92"}
	ZIDColors = []string{"#880e4f", "#1b5e20", "#4a148c", "#00bfa5", "#006064", "#00897b"}
	ZKCColors = []string{"#7c3aed", "#84cc16", "#06b6d4", "#a855f7", "#db2777", "#d946ef"}
	ZAUColors = []string{
		"#4aa564", "#5674b9", "#ff7f27", "#f06eaa", "#9999ff", "#a4d5ee", "#cccc00",
		"#f5989d", "#7accc8", "#f26d7d", "#fbaf5d", "#7fd2a8", "#f9ad81", "#fbc98e",
		"#c2c2c2", "#41b6e6", "#2e8540",
	}
)

// CenterPrefixes maps a facility to its callsign prefix.
var CenterPrefixes = map[string]string{
	"zau": "CHI",
	"zmp": "MSP",
	"zob": "CLE",
	"zid": "IND",
	"zkc": "KC",
}

// NeighborCenters is the fixed order neighbor groups appear in the legend.
var NeighborCenters = []string{"zob", "zmp", "zid", "zkc"}

// AssignColors maps every position id referenced by an ownership map to a
// palette color. Position ids are sorted first so the same split always yields
// the same colors.
func AssignColors(ownership map[string]string, palette []string) map[string]string {
	seen := make(map[string]struct{}, len(ownership))
	for _, positionID := range ownership {
		seen[positionID] = struct{}{}
	}

	active := make([]string, 0, len(seen))
	for positionID := range seen {
		active = append(active, positionID)
	}

	slices.SortFunc(active, func(left, right string) int {
		switch {
		case lessID(left, right):
			return -1
		case lessID(right, left):
			return 1
		default:
			return 0
		}
	})

	colorMap := make(map[string]string, len(active))
	for i, positionID := range active {
		if len(palette) == 0 {
			colorMap[positionID] = UnassignedColor

			continue
		}

		colorMap[positionID] = palette[i%len(palette)]
	}

	return colorMap
}

// lessID orders ids with numeric values numerically, the way the browser's
// default sort handles the ids the API emits, and everything else
// lexicographically.
func lessID(left, right string) bool {
	leftValue, leftErr := strconv.Atoi(left)

	rightValue, rightErr := strconv.Atoi(right)
	if leftErr == nil && rightErr == nil {
		return leftValue < rightValue
	}

	return left < right
}

// AverageColors blends two hex colors channel-wise, rounding each channel the
// same way the UI does.
func AverageColors(colorA, colorB string) string {
	channelsA, validA := parseHexColor(colorA)
	if !validA {
		return UnassignedColor
	}

	channelsB, validB := parseHexColor(colorB)
	if !validB {
		return UnassignedColor
	}

	out := [3]byte{}
	for i := range out {
		// Each channel is 0..255 and averaging two of them stays in that range.
		out[i] = byte((int(channelsA[i]) + int(channelsB[i]) + 1) / 2) //nolint:gosec // cannot overflow
	}

	return formatHexColor(out)
}

func parseHexColor(color string) ([3]byte, bool) {
	var out [3]byte

	hex := strings.TrimPrefix(color, "#")
	if len(hex) != 6 {
		return out, false
	}

	for i := range 3 {
		high, validHigh := hexNibble(hex[i*2])
		if !validHigh {
			return out, false
		}

		low, validLow := hexNibble(hex[i*2+1])
		if !validLow {
			return out, false
		}

		out[i] = high<<4 | low
	}

	return out, true
}

func hexNibble(character byte) (byte, bool) {
	switch {
	case character >= '0' && character <= '9':
		return character - '0', true
	case character >= 'a' && character <= 'f':
		return character - 'a' + 10, true
	case character >= 'A' && character <= 'F':
		return character - 'A' + 10, true
	default:
		return 0, false
	}
}

func formatHexColor(channels [3]byte) string {
	const hexDigits = "0123456789abcdef"

	out := make([]byte, 0, 7)
	out = append(out, '#')

	for _, c := range channels {
		out = append(out, hexDigits[c>>4], hexDigits[c&0x0f])
	}

	return string(out)
}
