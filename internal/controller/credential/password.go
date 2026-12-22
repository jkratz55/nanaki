package credential

import (
	"crypto/rand"
	"fmt"
	"math/big"

	"github.com/jkratz55/nanaki/internal/secret"
)

// passwordAlphabet has only characters that need no quoting in a URL, a shell,
// redis.conf or the chart's scripts.
const passwordAlphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"

const defaultPasswordLength = 32

// generatePassword returns random letters and digits, each equally likely.
func generatePassword(length int) (secret.Value, error) {
	password := make([]byte, length)
	for i := range password {
		index, err := rand.Int(rand.Reader, big.NewInt(int64(len(passwordAlphabet))))
		if err != nil {
			return secret.Value{}, fmt.Errorf("generate a password: %w", err)
		}
		password[i] = passwordAlphabet[index.Int64()]
	}
	return secret.New(string(password)), nil
}
