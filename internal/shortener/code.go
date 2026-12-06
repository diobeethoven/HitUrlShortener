package shortener

import (
	"crypto/rand"
	"fmt"
	"math/big"
	"net/url"
	"regexp"
	"strings"
)

const alphabet = "0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"

// randomCode returns a random base62 code of length n.
func randomCode(n int) (string, error) {
	var b strings.Builder
	max := big.NewInt(int64(len(alphabet)))
	for i := 0; i < n; i++ {
		idx, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", err
		}
		b.WriteByte(alphabet[idx.Int64()])
	}
	return b.String(), nil
}

var aliasRe = regexp.MustCompile(`^[a-zA-Z0-9_-]{3,32}$`)

// Codes that would clash with app routes.
var reserved = map[string]bool{
	"api": true, "static": true, "healthz": true, "favicon.ico": true, "robots.txt": true,
}

func validateAlias(a string) error {
	if !aliasRe.MatchString(a) {
		return fmt.Errorf("alias must be 3-32 characters: letters, digits, '-' or '_'")
	}
	if reserved[strings.ToLower(a)] {
		return fmt.Errorf("alias %q is reserved", a)
	}
	return nil
}

// normalizeURL validates the URL and prepends "https://" when no scheme is given.
func normalizeURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", fmt.Errorf("url is required")
	}
	if len(raw) > 2048 {
		return "", fmt.Errorf("url is too long (max 2048 characters)")
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "", fmt.Errorf("invalid url")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", fmt.Errorf("only http and https urls are supported")
	}
	return u.String(), nil
}
