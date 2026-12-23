package output

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestMemory(t *testing.T) {
	for mib, expected := range map[int]string{0: "0Mi", 256: "256Mi", 1024: "1Gi", 1536: "1536Mi", 65536: "64Gi"} {
		assert.Equal(t, expected, Memory(mib))
	}
}

func TestBytes(t *testing.T) {
	for size, expected := range map[float64]string{0: "0 B", 1023: "1023 B", 1536: "1.5 KiB", 1 << 30: "1 GiB", 1 << 50: "1024 TiB"} {
		assert.Equal(t, expected, Bytes(size))
	}
}

func TestDuration(t *testing.T) {
	for duration, expected := range map[time.Duration]string{
		0: "0s", 35 * time.Second: "35s", 10 * time.Minute: "10m", time.Hour: "1h", 90 * time.Minute: "1h30m",
		time.Hour + time.Second: "1h0m1s", 50 * time.Hour: "50h", 1499 * time.Millisecond: "1s",
	} {
		assert.Equal(t, expected, Duration(duration))
	}
}

func TestTime(t *testing.T) {
	at := time.Date(2026, 7, 30, 14, 0, 0, 0, time.FixedZone("CEST", 7200))
	assert.Equal(t, "2026-07-30 12:00:00 UTC", Time(&at))
	assert.Equal(t, "-", Time(nil))
	assert.Equal(t, "-", Time(&time.Time{}))
}
