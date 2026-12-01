package domain

import (
	"context"
	"time"
)

type UserAccount struct {
	ID               string     `json:"id"`
	Username         string     `json:"username"`
	Email            string     `json:"email"`
	Password         string     `json:"-"`
	Language         string     `json:"language"`
	ShowAdult        bool       `json:"showAdult"`
	AdultConfirmedAt *time.Time `json:"adultConfirmedAt,omitempty"`
	TokensValidAfter *time.Time `json:"-"`
	CreatedAt        time.Time  `json:"createdAt"`
	UpdatedAt        time.Time  `json:"updatedAt"`
}

type AuthAccountSession struct {
	Token            string     `json:"token"`
	UserID           string     `json:"userId"`
	Username         string     `json:"username"`
	Email            string     `json:"email"`
	Language         string     `json:"language"`
	ShowAdult        bool       `json:"showAdult"`
	AdultConfirmedAt *time.Time `json:"adultConfirmedAt,omitempty"`
	DisplayName      string     `json:"displayName"`
	ExpiresAt        string     `json:"expiresAt"`
}

type UserProfile struct {
	ID               string     `json:"id"`
	Username         string     `json:"username"`
	Email            string     `json:"email"`
	Language         string     `json:"language"`
	ShowAdult        bool       `json:"showAdult"`
	AdultConfirmedAt *time.Time `json:"adultConfirmedAt,omitempty"`
	CreatedAt        time.Time  `json:"createdAt"`
	IsGuest          bool       `json:"isGuest"`
}

type PasswordResetToken struct {
	ID        string     `json:"id"`
	UserID    string     `json:"userId"`
	Token     string     `json:"token"`
	ExpiresAt time.Time  `json:"expiresAt"`
	UsedAt    *time.Time `json:"usedAt,omitempty"`
	CreatedAt time.Time  `json:"createdAt"`
}

type UserRepository interface {
	CreateAccount(ctx context.Context, acc *UserAccount) error
	FindAccountByIdentifier(ctx context.Context, identifier string) (*UserAccount, error)
	FindAccountByID(ctx context.Context, id string) (*UserAccount, error)
	FindGuestUserByID(ctx context.Context, id string) (string, time.Time, error)
	CheckUsernameExists(ctx context.Context, username string) (bool, error)
	CheckEmailExists(ctx context.Context, email string) (bool, error)
	ChangePassword(ctx context.Context, userID, newHashedPassword string) error
	CreatePasswordResetToken(ctx context.Context, userID, token string, expiresAt time.Time) error
	FindValidResetToken(ctx context.Context, token string) (*PasswordResetToken, error)
	MarkResetTokenUsed(ctx context.Context, token string) error
	UpdatePreferences(ctx context.Context, userID string, showAdult bool, language string, confirmAdult bool) error
	MigrateGuestData(ctx context.Context, guestUserID, targetUserID string) error
	RevokeToken(ctx context.Context, tokenSig, userID string, expiresAt time.Time) error
	IsTokenRevoked(ctx context.Context, tokenSig string) (bool, error)
	RevokeAllUserTokens(ctx context.Context, userID string, validAfter time.Time) error
	GetTokensValidAfter(ctx context.Context, userID string) (*time.Time, error)
}
