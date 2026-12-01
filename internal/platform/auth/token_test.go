package auth

import (
	"testing"
	"time"
)

func TestTokenOwnershipExpiryAndSignature(t *testing.T) {
	key := "12345678901234567890123456789012"
	user := "11111111-1111-4111-8111-111111111111"
	now := time.Unix(10000, 0)
	token := Sign(key, user, now.Add(time.Hour))
	if got, ok := Verify(key, token, now); !ok || got != user {
		t.Fatal(got, ok)
	}
	for _, v := range []string{token + "x", "bad", Sign(key, "invalid", now.Add(time.Hour)), Sign(key, user, now)} {
		if _, ok := Verify(key, v, now); ok {
			t.Fatal("accepted", v)
		}
	}
	if _, ok := Verify("", token, now); ok {
		t.Fatal("empty key")
	}
}
