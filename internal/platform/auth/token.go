package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"github.com/google/uuid"
	"strconv"
	"strings"
	"time"
)

// Tokens are short-lived HMAC credentials for administrator-provisioned users.
func Sign(secret, user string, expires time.Time) string {
	payload := user + "." + strconv.FormatInt(expires.Unix(), 10)
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(payload))
	return payload + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}
func Verify(secret, token string, now time.Time) (string, bool) {
	if len(secret) < 32 || len(token) > 256 {
		return "", false
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return "", false
	}
	if _, err := uuid.Parse(parts[0]); err != nil {
		return "", false
	}
	expires, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || expires <= now.Unix() {
		return "", false
	}
	expected := Sign(secret, parts[0], time.Unix(expires, 0))
	if !hmac.Equal([]byte(expected), []byte(token)) {
		return "", false
	}
	return parts[0], true
}
