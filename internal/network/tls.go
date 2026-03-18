package network

import (
	"fmt"
	"strings"
)

// ValidateWSSURL checks that a URL uses the wss:// scheme.
// Returns an error if the URL does not use TLS.
func ValidateWSSURL(url string) error {
	lower := strings.ToLower(url)
	if !strings.HasPrefix(lower, "wss://") {
		return fmt.Errorf("URL must use wss:// scheme for TLS encryption, got: %s", url)
	}
	return nil
}
