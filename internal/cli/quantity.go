package cli

import (
	"fmt"
	"strconv"
	"strings"
)

const mibPerGib = 1024

// parseMemory reads the value of --memory, such as "4Gi", "512Mi" or "1.5Gi" and returns MiB.
func parseMemory(text string) (int, error) {
	for unit, factor := range map[string]float64{"Gi": mibPerGib, "Mi": 1} {
		if number, hasUnit := strings.CutSuffix(text, unit); hasUnit {
			if mib, isWhole := wholeNumber(number, factor); isWhole {
				return mib, nil
			}
		}
	}
	return 0, &usageError{reason: fmt.Sprintf("--memory: %q is not an amount such as 4Gi or 512Mi", text)}
}

// parseStorage reads the size of a volume such as "16Gi" and returns GiB.
func parseStorage(flag, text string) (int, error) {
	if number, hasUnit := strings.CutSuffix(text, "Gi"); hasUnit {
		if gib, isWhole := wholeNumber(number, 1); isWhole {
			return gib, nil
		}
	}
	return 0, &usageError{reason: fmt.Sprintf("--%s: %q is not a size such as 16Gi", flag, text)}
}

// wholeNumber multiplies a number. Which amounts make sense is for the Portal to say, but
// they have to be positive whole numbers to be sent at all.
func wholeNumber(text string, factor float64) (int, bool) {
	const most = 1 << 31 // to stay clear of what a float64 cannot represent
	if strings.Trim(text, "0123456789.") != "" {
		return 0, false // ParseFloat also knows infinity, hexadecimal numbers and so on.
	}
	number, err := strconv.ParseFloat(text, 64)
	product := number * factor
	if err != nil || product <= 0 || product >= most || product != float64(int(product)) {
		return 0, false
	}
	return int(product), true
}

// parseSettings reads the values of --config.
func parseSettings(pairs []string) (map[string]string, error) {
	settings := map[string]string{}
	for _, pair := range pairs {
		key, value, isPair := strings.Cut(pair, "=")
		if !isPair || key == "" {
			return nil, &usageError{reason: fmt.Sprintf("--config: %q is not a setting such as maxmemory-policy=allkeys-lru", pair)}
		}
		if _, isTwice := settings[key]; isTwice {
			return nil, &usageError{reason: fmt.Sprintf("--config: %s is set twice", key)}
		}
		settings[key] = value
	}
	return settings, nil
}
