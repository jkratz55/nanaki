package output

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

const (
	mibPerGib   = 1024
	timeLayout  = "2006-01-02 15:04:05 UTC"
	perMille    = 1000
	bytesFactor = 1024
)

// Memory writes a number of MiB, such as "4Gi" or "256Mi": the way it is entered.
func Memory(mib int) string {
	if mib != 0 && mib%mibPerGib == 0 {
		return strconv.Itoa(mib/mibPerGib) + "Gi"
	}
	return strconv.Itoa(mib) + "Mi"
}

// Bytes writes a size in the largest unit that fits, such as "1.5 GiB".
func Bytes(size float64) string {
	units := []string{"B", "KiB", "MiB", "GiB", "TiB"}
	unit := 0
	for math.Abs(size) >= bytesFactor && unit < len(units)-1 {
		size /= bytesFactor
		unit++
	}
	return Decimal(size) + " " + units[unit]
}

// Decimal writes a number with at most two digits after the point.
func Decimal(number float64) string {
	return strconv.FormatFloat(math.Round(number*100)/100, 'f', -1, 64)
}

// Percent writes a fraction, such as "97.5%".
func Percent(fraction float64) string {
	return strconv.FormatFloat(math.Round(fraction*perMille)/10, 'f', -1, 64) + "%"
}

// Time writes a point in time in UTC, or a dash if there is none.
func Time(at *time.Time) string {
	if at == nil || at.IsZero() {
		return "-"
	}
	return at.UTC().Format(timeLayout)
}

// Duration writes a duration without fractions of a second, such as "1h2m" or "35s".
func Duration(duration time.Duration) string {
	text := duration.Round(time.Second).String()
	for _, zero := range []string{"m0s", "h0m"} {
		if strings.HasSuffix(text, zero) {
			text = strings.TrimSuffix(text, zero[1:])
		}
	}
	return text
}

// Count writes a number of things, such as "1 pod" or "3 pods".
func Count(number int64, thing string) string {
	if number == 1 {
		return "1 " + thing
	}
	return fmt.Sprintf("%d %ss", number, thing)
}
