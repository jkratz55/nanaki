package keyvault

import "strings"

// Location is where a secret is kept.
type Location struct {
	VaultURL   string // for example https://my-vault.vault.azure.net
	SecretName string
}

// IsSame reports whether both name the same secret. Azure ignores the case of vault
// and secret names. Comparing them as they are written would take a change of case
// for a move, and deleting the secret at the old location would delete the new one.
func (l Location) IsSame(other Location) bool {
	return l.vault() == other.vault() && strings.EqualFold(l.SecretName, other.SecretName)
}

// String implements fmt.Stringer.
func (l Location) String() string {
	return l.vault() + "/secrets/" + l.SecretName
}

// vault returns the canonical form of the vault's address.
func (l Location) vault() string {
	return strings.ToLower(strings.TrimSuffix(l.VaultURL, "/"))
}
