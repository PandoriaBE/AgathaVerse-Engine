package streamtoken

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"
)

var (
	ErrInvalidToken = errors.New("invalid stream token")
	ErrExpiredToken = errors.New("expired stream token")
)

const (
	// DefaultStreamTTL is the default validity window for sealed stream/segment tokens.
	DefaultStreamTTL = 6 * time.Hour
	// DefaultSubtitleTTL is the default validity window for sealed subtitle tokens.
	DefaultSubtitleTTL = 24 * time.Hour
)

// Alt holds a fallback upstream source + referer (used for subtitle 403 fallback).
type Alt struct {
	URL     string `json:"u"`
	Referer string `json:"r,omitempty"`
	Source  string `json:"s,omitempty"`
}

// Payload is encrypted with AES-256-GCM inside `?t=<opaque>` so clients/DevTools never see
// upstream CDN hosts, referers, or audio/subtitle target URLs.
type Payload struct {
	URL           string `json:"u"`
	Referer       string `json:"r,omitempty"`
	Audio         string `json:"a,omitempty"`
	Lang          string `json:"l,omitempty"`
	Source        string `json:"s,omitempty"`
	AnimeID       string `json:"aid,omitempty"`
	Episode       int    `json:"ep,omitempty"`
	AnimeSubtitle bool   `json:"as,omitempty"`
	Fallback      []Alt  `json:"f,omitempty"`
	Exp           int64  `json:"e,omitempty"`
}

type Sealer struct {
	aead cipher.AEAD
}

// New constructs a deterministic AES-256-GCM sealer derived from secret.
func New(secret string) *Sealer {
	if strings.TrimSpace(secret) == "" {
		secret = "pandoria-default-dev-stream-sealer"
	}
	key := sha256.Sum256([]byte("pandoria-stream-token-v1:" + secret))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		panic(err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		panic(err)
	}
	return &Sealer{aead: aead}
}

// Seal encrypts and authenticates p into a URL-safe opaque token.
func (s *Sealer) Seal(p Payload) (string, error) {
	if s == nil || s.aead == nil {
		return "", ErrInvalidToken
	}
	p.URL = strings.TrimSpace(p.URL)
	if p.URL == "" {
		return "", ErrInvalidToken
	}
	if p.Exp == 0 {
		p.Exp = time.Now().UTC().Add(DefaultStreamTTL).Unix()
	}
	plain, err := json.Marshal(p)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, s.aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	ciphertext := s.aead.Seal(nonce, nonce, plain, nil)
	return base64.RawURLEncoding.EncodeToString(ciphertext), nil
}

// Open decrypts, authenticates, and validates expiry of an opaque token.
func (s *Sealer) Open(token string) (Payload, error) {
	var zero Payload
	if s == nil || s.aead == nil {
		return zero, ErrInvalidToken
	}
	token = strings.TrimSpace(token)
	if token == "" || len(token) > 8192 {
		return zero, ErrInvalidToken
	}
	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		return zero, ErrInvalidToken
	}
	ns := s.aead.NonceSize()
	if len(raw) < ns+s.aead.Overhead() {
		return zero, ErrInvalidToken
	}
	plain, err := s.aead.Open(nil, raw[:ns], raw[ns:], nil)
	if err != nil {
		return zero, ErrInvalidToken
	}
	var p Payload
	if err := json.Unmarshal(plain, &p); err != nil {
		return zero, ErrInvalidToken
	}
	if strings.TrimSpace(p.URL) == "" {
		return zero, ErrInvalidToken
	}
	if p.Exp > 0 && time.Now().UTC().Unix() > p.Exp {
		return zero, ErrExpiredToken
	}
	return p, nil
}
