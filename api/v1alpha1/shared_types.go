package v1alpha1

// DeletionPolicy decides what happens to a published password when its instance
// is deleted.
// +kubebuilder:validation:Enum=Delete;Retain
type DeletionPolicy string

// Deletion policies.
const (
	DeletionPolicyDelete DeletionPolicy = "Delete"
	DeletionPolicyRetain DeletionPolicy = "Retain"
)

// KeyVaultSpec names the Azure Key Vault secret a password is published to.
type KeyVaultSpec struct {
	// VaultURL, for example https://my-vault.vault.azure.net.
	// +kubebuilder:validation:Pattern=`^https://[a-zA-Z0-9-]{3,24}\.vault\.[a-z.]+/?$`
	VaultURL string `json:"vaultUrl"`

	// SecretName in the vault: up to 127 letters, digits and dashes, starting
	// with a letter.
	// +kubebuilder:validation:Pattern=`^[a-zA-Z][0-9a-zA-Z-]{0,126}$`
	SecretName string `json:"secretName"`

	// DeletionPolicy decides what happens to the vault secret when the instance
	// is deleted.
	// +kubebuilder:default=Delete
	// +optional
	DeletionPolicy DeletionPolicy `json:"deletionPolicy,omitempty"`
}
