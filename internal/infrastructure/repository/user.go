package repository

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"micro_anime/internal/domain"
	"micro_anime/internal/platform/apperror"
)

type tblUserRow struct {
	ID               string     `gorm:"primaryKey;column:id"`
	Username         string     `gorm:"column:username"`
	Email            string     `gorm:"column:email"`
	Password         string     `gorm:"column:password"`
	Language         string     `gorm:"column:language"`
	ShowAdult        bool       `gorm:"column:show_adult;default:false"`
	AdultConfirmedAt *time.Time `gorm:"column:adult_confirmed_at"`
	TokensValidAfter *time.Time `gorm:"column:tokens_valid_after"`
	CreatedAt        time.Time  `gorm:"column:created_at"`
	UpdatedAt        time.Time  `gorm:"column:updated_at"`
}

func (tblUserRow) TableName() string { return "tbl_user" }

func (r *Repository) CreateAccount(ctx context.Context, acc *domain.UserAccount) error {
	if r.db == nil {
		return apperror.New(apperror.DatabaseUnavailable, nil)
	}
	if acc.ID == "" {
		acc.ID = uuid.NewString()
	}
	now := time.Now()
	if acc.CreatedAt.IsZero() {
		acc.CreatedAt = now
	}
	if acc.UpdatedAt.IsZero() {
		acc.UpdatedAt = now
	}

	row := tblUserRow{
		ID:        acc.ID,
		Username:  acc.Username,
		Email:     acc.Email,
		Password:  acc.Password,
		Language:  acc.Language,
		ShowAdult: acc.ShowAdult,
		CreatedAt: acc.CreatedAt,
		UpdatedAt: acc.UpdatedAt,
	}

	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// 1. Insert into tbl_user
		if err := tx.Create(&row).Error; err != nil {
			errStr := strings.ToLower(err.Error())
			if strings.Contains(errStr, "username") {
				return apperror.New(apperror.UsernameExists, err)
			}
			if strings.Contains(errStr, "email") {
				return apperror.New(apperror.EmailExists, err)
			}
			return apperror.New(apperror.DatabaseUnavailable, err)
		}

		// 2. Also ensure row exists in users table for foreign key compatibility
		userRecord := userRow{
			ID:          acc.ID,
			DisplayName: acc.Username,
			CreatedAt:   acc.CreatedAt,
		}
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&userRecord).Error; err != nil {
			return apperror.New(apperror.DatabaseUnavailable, err)
		}
		return nil
	})
}

func (r *Repository) FindAccountByIdentifier(ctx context.Context, identifier string) (*domain.UserAccount, error) {
	if r.db == nil {
		return nil, apperror.New(apperror.DatabaseUnavailable, nil)
	}
	clean := strings.ToLower(strings.TrimSpace(identifier))
	var row tblUserRow
	err := r.db.WithContext(ctx).Where("LOWER(username) = ? OR LOWER(email) = ?", clean, clean).First(&row).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apperror.New(apperror.DataNotFound, nil)
		}
		return nil, apperror.New(apperror.DatabaseUnavailable, err)
	}
	return &domain.UserAccount{
		ID:               row.ID,
		Username:         row.Username,
		Email:            row.Email,
		Password:         row.Password,
		Language:         row.Language,
		ShowAdult:        row.ShowAdult,
		AdultConfirmedAt: row.AdultConfirmedAt,
		TokensValidAfter: row.TokensValidAfter,
		CreatedAt:        row.CreatedAt,
		UpdatedAt:        row.UpdatedAt,
	}, nil
}

func (r *Repository) FindAccountByID(ctx context.Context, id string) (*domain.UserAccount, error) {
	if r.db == nil {
		return nil, apperror.New(apperror.DatabaseUnavailable, nil)
	}
	var row tblUserRow
	err := r.db.WithContext(ctx).Where("id = ?", id).First(&row).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apperror.New(apperror.DataNotFound, nil)
		}
		return nil, apperror.New(apperror.DatabaseUnavailable, err)
	}
	return &domain.UserAccount{
		ID:               row.ID,
		Username:         row.Username,
		Email:            row.Email,
		Password:         row.Password,
		Language:         row.Language,
		ShowAdult:        row.ShowAdult,
		AdultConfirmedAt: row.AdultConfirmedAt,
		TokensValidAfter: row.TokensValidAfter,
		CreatedAt:        row.CreatedAt,
		UpdatedAt:        row.UpdatedAt,
	}, nil
}

func (r *Repository) FindGuestUserByID(ctx context.Context, id string) (string, time.Time, error) {
	if r.db == nil {
		return "", time.Time{}, apperror.New(apperror.DatabaseUnavailable, nil)
	}
	var row userRow
	err := r.db.WithContext(ctx).Where("id = ?", id).First(&row).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return "", time.Time{}, apperror.New(apperror.DataNotFound, nil)
		}
		return "", time.Time{}, apperror.New(apperror.DatabaseUnavailable, err)
	}
	return row.DisplayName, row.CreatedAt, nil
}

func (r *Repository) CheckUsernameExists(ctx context.Context, username string) (bool, error) {
	if r.db == nil {
		return false, apperror.New(apperror.DatabaseUnavailable, nil)
	}
	var count int64
	clean := strings.ToLower(strings.TrimSpace(username))
	err := r.db.WithContext(ctx).Model(&tblUserRow{}).Where("LOWER(username) = ?", clean).Count(&count).Error
	if err != nil {
		return false, apperror.New(apperror.DatabaseUnavailable, err)
	}
	return count > 0, nil
}

func (r *Repository) CheckEmailExists(ctx context.Context, email string) (bool, error) {
	if r.db == nil {
		return false, apperror.New(apperror.DatabaseUnavailable, nil)
	}
	var count int64
	clean := strings.ToLower(strings.TrimSpace(email))
	err := r.db.WithContext(ctx).Model(&tblUserRow{}).Where("LOWER(email) = ?", clean).Count(&count).Error
	if err != nil {
		return false, apperror.New(apperror.DatabaseUnavailable, err)
	}
	return count > 0, nil
}

type passwordResetRow struct {
	ID        string     `gorm:"primaryKey;column:id"`
	UserID    string     `gorm:"column:user_id"`
	Token     string     `gorm:"column:token"`
	ExpiresAt time.Time  `gorm:"column:expires_at"`
	UsedAt    *time.Time `gorm:"column:used_at"`
	CreatedAt time.Time  `gorm:"column:created_at"`
}

func (passwordResetRow) TableName() string {
	return "password_reset_tokens"
}

func (r *Repository) ChangePassword(ctx context.Context, userID, newHashedPassword string) error {
	if r.db == nil {
		return apperror.New(apperror.DatabaseUnavailable, nil)
	}
	err := r.db.WithContext(ctx).Model(&tblUserRow{}).Where("id = ?", userID).Update("password", newHashedPassword).Error
	if err != nil {
		return apperror.New(apperror.DatabaseUnavailable, err)
	}
	return nil
}

// ChangePasswordAndRevokeTokens atomically updates the password hash and tokens_valid_after.
func (r *Repository) ChangePasswordAndRevokeTokens(ctx context.Context, userID, newHashedPassword string, validAfter time.Time) error {
	if r.db == nil {
		return apperror.New(apperror.DatabaseUnavailable, nil)
	}
	now := time.Now().UTC()
	err := r.db.WithContext(ctx).Model(&tblUserRow{}).Where("id = ?", userID).Updates(map[string]any{
		"password":           newHashedPassword,
		"tokens_valid_after": validAfter.UTC(),
		"updated_at":         now,
	}).Error
	if err != nil {
		return apperror.New(apperror.DatabaseUnavailable, err)
	}
	return nil
}

// CompletePasswordReset atomically claims the reset token, updates the password hash,
// and revokes all prior sessions in a single database transaction.
func (r *Repository) CompletePasswordReset(ctx context.Context, token, userID, newHashedPassword string, validAfter time.Time) error {
	if r.db == nil {
		return apperror.New(apperror.DatabaseUnavailable, nil)
	}
	now := time.Now().UTC()
	hashed := hashResetToken(token)
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&passwordResetRow{}).
			Where("token = ? AND used_at IS NULL AND expires_at > ?", hashed, now).
			Update("used_at", &now)
		if res.Error != nil {
			return apperror.New(apperror.DatabaseUnavailable, res.Error)
		}
		if res.RowsAffected == 0 {
			return apperror.New(apperror.AuthenticationFailed, errors.New("reset token already used or expired"))
		}
		if err := tx.Model(&tblUserRow{}).Where("id = ?", userID).Updates(map[string]any{
			"password":           newHashedPassword,
			"tokens_valid_after": validAfter.UTC(),
			"updated_at":         now,
		}).Error; err != nil {
			return apperror.New(apperror.DatabaseUnavailable, err)
		}
		return nil
	})
}

func hashResetToken(raw string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(raw)))
	return "sha256:" + hex.EncodeToString(sum[:])
}

func (r *Repository) CreatePasswordResetToken(ctx context.Context, userID, token string, expiresAt time.Time) error {
	if r.db == nil {
		return apperror.New(apperror.DatabaseUnavailable, nil)
	}
	now := time.Now().UTC()
	hashed := hashResetToken(token)
	row := passwordResetRow{
		ID:        uuid.NewString(),
		UserID:    userID,
		Token:     hashed,
		ExpiresAt: expiresAt,
		CreatedAt: now,
	}
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Invalidate any prior unused reset tokens for this user.
		if err := tx.Model(&passwordResetRow{}).
			Where("user_id = ? AND used_at IS NULL", userID).
			Update("used_at", &now).Error; err != nil {
			return err
		}
		return tx.Create(&row).Error
	})
	if err != nil {
		return apperror.New(apperror.DatabaseUnavailable, err)
	}
	return nil
}

func (r *Repository) FindValidResetToken(ctx context.Context, token string) (*domain.PasswordResetToken, error) {
	if r.db == nil {
		return nil, apperror.New(apperror.DatabaseUnavailable, nil)
	}
	var row passwordResetRow
	now := time.Now().UTC()
	hashed := hashResetToken(token)
	err := r.db.WithContext(ctx).
		Where("token = ? AND used_at IS NULL AND expires_at > ?", hashed, now).
		First(&row).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apperror.New(apperror.DataNotFound, nil)
		}
		return nil, apperror.New(apperror.DatabaseUnavailable, err)
	}
	return &domain.PasswordResetToken{
		ID:        row.ID,
		UserID:    row.UserID,
		Token:     row.Token,
		ExpiresAt: row.ExpiresAt,
		UsedAt:    row.UsedAt,
		CreatedAt: row.CreatedAt,
	}, nil
}

func (r *Repository) MarkResetTokenUsed(ctx context.Context, token string) error {
	if r.db == nil {
		return apperror.New(apperror.DatabaseUnavailable, nil)
	}
	now := time.Now().UTC()
	hashed := hashResetToken(token)
	res := r.db.WithContext(ctx).Model(&passwordResetRow{}).
		Where("token = ? AND used_at IS NULL AND expires_at > ?", hashed, now).
		Update("used_at", &now)
	if res.Error != nil {
		return apperror.New(apperror.DatabaseUnavailable, res.Error)
	}
	if res.RowsAffected == 0 {
		return apperror.New(apperror.AuthenticationFailed, errors.New("reset token already used or expired"))
	}
	return nil
}

func (r *Repository) PurgeExpiredAuthTokens(ctx context.Context) error {
	if r.db == nil {
		return nil
	}
	now := time.Now().UTC()
	if err := r.db.WithContext(ctx).Where("expires_at < ?", now).Delete(&revokedTokenRow{}).Error; err != nil {
		return err
	}
	return r.db.WithContext(ctx).Where("expires_at < ? OR (used_at IS NOT NULL AND used_at < ?)", now, now.Add(-24*time.Hour)).Delete(&passwordResetRow{}).Error
}

func (r *Repository) UpdatePreferences(ctx context.Context, userID string, showAdult bool, language string, confirmAdult bool) error {
	if r.db == nil {
		return apperror.New(apperror.DatabaseUnavailable, nil)
	}
	updates := map[string]any{"show_adult": showAdult}
	if language != "" {
		updates["language"] = language
	}
	if confirmAdult {
		updates["adult_confirmed_at"] = gorm.Expr("COALESCE(adult_confirmed_at, ?)", time.Now().UTC())
	}
	err := r.db.WithContext(ctx).Model(&tblUserRow{}).Where("id = ?", userID).Updates(updates).Error
	if err != nil {
		return apperror.New(apperror.DatabaseUnavailable, err)
	}
	return nil
}

type revokedTokenRow struct {
	TokenSig  string    `gorm:"primaryKey;column:token_sig"`
	UserID    string    `gorm:"column:user_id"`
	RevokedAt time.Time `gorm:"column:revoked_at"`
	ExpiresAt time.Time `gorm:"column:expires_at"`
}

func (revokedTokenRow) TableName() string { return "revoked_tokens" }

func (r *Repository) RevokeToken(ctx context.Context, tokenSig, userID string, expiresAt time.Time) error {
	if r.db == nil || tokenSig == "" {
		return nil
	}
	row := revokedTokenRow{
		TokenSig:  tokenSig,
		UserID:    userID,
		RevokedAt: time.Now().UTC(),
		ExpiresAt: expiresAt,
	}
	return r.db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error
}

func (r *Repository) IsTokenRevoked(ctx context.Context, tokenSig string) (bool, error) {
	if r.db == nil || tokenSig == "" {
		return false, nil
	}
	var count int64
	err := r.db.WithContext(ctx).Model(&revokedTokenRow{}).Where("token_sig = ?", tokenSig).Count(&count).Error
	if err != nil {
		return false, apperror.New(apperror.DatabaseUnavailable, err)
	}
	return count > 0, nil
}

func (r *Repository) RevokeAllUserTokens(ctx context.Context, userID string, validAfter time.Time) error {
	if r.db == nil || userID == "" {
		return nil
	}
	now := time.Now().UTC()
	return r.db.WithContext(ctx).Model(&tblUserRow{}).Where("id = ?", userID).Updates(map[string]any{
		"tokens_valid_after": validAfter.UTC(),
		"updated_at":         now,
	}).Error
}

func (r *Repository) GetTokensValidAfter(ctx context.Context, userID string) (*time.Time, error) {
	if r.db == nil || userID == "" {
		return nil, nil
	}
	var row struct {
		TokensValidAfter *time.Time `gorm:"column:tokens_valid_after"`
	}
	err := r.db.WithContext(ctx).Model(&tblUserRow{}).Select("tokens_valid_after").Where("id = ?", userID).Take(&row).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, apperror.New(apperror.DatabaseUnavailable, err)
	}
	return row.TokensValidAfter, nil
}

func (r *Repository) MigrateGuestData(ctx context.Context, guestUserID, targetUserID string) error {
	if r.db == nil || guestUserID == "" || targetUserID == "" || guestUserID == targetUserID {
		return nil
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Never migrate or wipe data belonging to a registered account.
		var registeredCount int64
		if err := tx.Table("tbl_user").Where("id = ?", guestUserID).Count(&registeredCount).Error; err != nil {
			return err
		}
		if registeredCount > 0 {
			return nil
		}

		if err := tx.Exec(`
			INSERT INTO anime_bookmarks (id, user_id, anime_id, is_adult, created_at)
			SELECT gen_random_uuid(), ?, anime_id, is_adult, created_at
			FROM anime_bookmarks
			WHERE user_id = ?
			ON CONFLICT (user_id, anime_id) DO NOTHING
		`, targetUserID, guestUserID).Error; err != nil {
			return err
		}

		if err := tx.Exec(`
			INSERT INTO anime_watch_progress (id, user_id, anime_id, episode, position_seconds, duration_seconds, is_adult, updated_at)
			SELECT gen_random_uuid(), ?, anime_id, episode, position_seconds, duration_seconds, is_adult, updated_at
			FROM anime_watch_progress
			WHERE user_id = ?
			ON CONFLICT (user_id, anime_id, episode) DO NOTHING
		`, targetUserID, guestUserID).Error; err != nil {
			return err
		}

		if err := tx.Exec(`
			INSERT INTO anime_watch_history (id, user_id, anime_id, episode, position_seconds, duration_seconds, is_adult, updated_at)
			SELECT gen_random_uuid(), ?, anime_id, episode, position_seconds, duration_seconds, is_adult, updated_at
			FROM anime_watch_history
			WHERE user_id = ?
			ON CONFLICT (user_id, anime_id) DO NOTHING
		`, targetUserID, guestUserID).Error; err != nil {
			return err
		}

		if err := tx.Exec("DELETE FROM anime_bookmarks WHERE user_id = ?", guestUserID).Error; err != nil {
			return err
		}
		if err := tx.Exec("DELETE FROM anime_watch_progress WHERE user_id = ?", guestUserID).Error; err != nil {
			return err
		}
		return tx.Exec("DELETE FROM anime_watch_history WHERE user_id = ?", guestUserID).Error
	})
}
