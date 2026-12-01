package main

import (
	"fmt"
	"github.com/google/uuid"
	"micro_anime/internal/platform/auth"
	"os"
	"time"
)

func main() {
	secret := os.Getenv("AUTH_HMAC_SECRET")
	user := os.Getenv("TOKEN_USER_ID")
	if _, err := uuid.Parse(user); err != nil || len(secret) < 32 {
		fmt.Fprintln(os.Stderr, "AUTH_HMAC_SECRET >=32 karakter dan TOKEN_USER_ID UUID wajib")
		os.Exit(1)
	}
	fmt.Println(auth.Sign(secret, user, time.Now().Add(time.Hour)))
}
