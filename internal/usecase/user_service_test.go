package usecase_test

import (
	"context"
	"encoding/base64"
	"io"
	"mime"
	"mime/multipart"
	"net/mail"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
	"micro_anime/internal/domain"
	"micro_anime/internal/platform/apperror"
	"micro_anime/internal/platform/auth"
	"micro_anime/internal/usecase"
)
type mockUserRepo struct {
	accounts    map[string]*domain.UserAccount
	resetTokens map[string]*mockResetToken
}

type mockResetToken struct {
	token     string
	userID    string
	expiresAt time.Time
	used      bool
}

func newMockUserRepo() *mockUserRepo {
	return &mockUserRepo{
		accounts:    make(map[string]*domain.UserAccount),
		resetTokens: make(map[string]*mockResetToken),
	}
}
func (m *mockUserRepo) CreateAccount(_ context.Context, acc *domain.UserAccount) error {
	m.accounts[strings.ToLower(acc.Username)] = acc
	m.accounts[strings.ToLower(acc.Email)] = acc
	return nil
}

func (m *mockUserRepo) FindAccountByIdentifier(_ context.Context, identifier string) (*domain.UserAccount, error) {
	clean := strings.ToLower(strings.TrimSpace(identifier))
	acc, ok := m.accounts[clean]
	if !ok {
		return nil, apperror.New(apperror.DataNotFound, nil)
	}
	return acc, nil
}

func (m *mockUserRepo) FindAccountByID(_ context.Context, id string) (*domain.UserAccount, error) {
	for _, acc := range m.accounts {
		if acc.ID == id {
			return acc, nil
		}
	}
	return nil, apperror.New(apperror.DataNotFound, nil)
}

func (m *mockUserRepo) FindGuestUserByID(_ context.Context, id string) (string, time.Time, error) {
	if id == "guest-1" {
		return "GuestUser", time.Now(), nil
	}
	return "", time.Time{}, apperror.New(apperror.DataNotFound, nil)
}

func (m *mockUserRepo) CheckUsernameExists(_ context.Context, username string) (bool, error) {
	_, ok := m.accounts[strings.ToLower(strings.TrimSpace(username))]
	return ok, nil
}

func (m *mockUserRepo) CheckEmailExists(_ context.Context, email string) (bool, error) {
	_, ok := m.accounts[strings.ToLower(strings.TrimSpace(email))]
	return ok, nil
}

func (m *mockUserRepo) ChangePassword(_ context.Context, userID, newHashedPassword string) error {
	for _, acc := range m.accounts {
		if acc.ID == userID {
			acc.Password = newHashedPassword
			return nil
		}
	}
	return apperror.New(apperror.DataNotFound, nil)
}

func (m *mockUserRepo) CreatePasswordResetToken(_ context.Context, userID, token string, expiresAt time.Time) error {
	if m.resetTokens == nil {
		m.resetTokens = make(map[string]*mockResetToken)
	}
	m.resetTokens[token] = &mockResetToken{
		token:     token,
		userID:    userID,
		expiresAt: expiresAt,
		used:      false,
	}
	return nil
}

func (m *mockUserRepo) FindValidResetToken(_ context.Context, token string) (*domain.PasswordResetToken, error) {
	if m.resetTokens == nil {
		return nil, apperror.New(apperror.DataNotFound, nil)
	}
	rt, ok := m.resetTokens[token]
	if !ok || rt.used || rt.expiresAt.Before(time.Now()) {
		return nil, apperror.New(apperror.DataNotFound, nil)
	}
	return &domain.PasswordResetToken{
		ID:        "reset-id-1",
		UserID:    rt.userID,
		Token:     rt.token,
		ExpiresAt: rt.expiresAt,
	}, nil
}

func (m *mockUserRepo) MarkResetTokenUsed(_ context.Context, token string) error {
	if m.resetTokens != nil {
		if rt, ok := m.resetTokens[token]; ok {
			rt.used = true
		}
	}
	return nil
}

func (m *mockUserRepo) UpdatePreferences(_ context.Context, userID string, showAdult bool, language string, confirmAdult bool) error {
	for _, acc := range m.accounts {
		if acc.ID == userID {
			acc.ShowAdult = showAdult
			if language != "" {
				acc.Language = language
			}
			if confirmAdult {
				now := time.Now().UTC()
				acc.AdultConfirmedAt = &now
			}
			return nil
		}
	}
	return apperror.New(apperror.DataNotFound, nil)
}

func (m *mockUserRepo) MigrateGuestData(_ context.Context, guestUserID, targetUserID string) error {
	return nil
}

func (m *mockUserRepo) RevokeToken(_ context.Context, tokenSig, userID string, expiresAt time.Time) error {
	if m.resetTokens == nil {
		m.resetTokens = make(map[string]*mockResetToken)
	}
	m.resetTokens["revoked:"+tokenSig] = &mockResetToken{token: tokenSig, userID: userID, expiresAt: expiresAt, used: true}
	return nil
}

func (m *mockUserRepo) IsTokenRevoked(_ context.Context, tokenSig string) (bool, error) {
	if m.resetTokens == nil {
		return false, nil
	}
	_, ok := m.resetTokens["revoked:"+tokenSig]
	return ok, nil
}

func (m *mockUserRepo) RevokeAllUserTokens(_ context.Context, userID string, validAfter time.Time) error {
	for _, acc := range m.accounts {
		if acc.ID == userID {
			t := validAfter
			acc.TokensValidAfter = &t
		}
	}
	return nil
}

func (m *mockUserRepo) GetTokensValidAfter(_ context.Context, userID string) (*time.Time, error) {
	for _, acc := range m.accounts {
		if acc.ID == userID {
			return acc.TokensValidAfter, nil
		}
	}
	return nil, nil
}

const testSecretKey = "12345678901234567890123456789012"

func TestUserService_RegisterAndLogin(t *testing.T) {
	repo := newMockUserRepo()
	svc := usecase.NewUserService(repo, testSecretKey)
	ctx := context.Background()

	// 1. Success Register
	session, err := svc.Register(ctx, usecase.RegisterInput{
		Username: "cascer28",
		Email:    "cascer28@pandoria.web.id",
		Password: "Password123!",
		Language: "id",
	})
	if err != nil {
		t.Fatalf("unexpected register error: %v", err)
	}
	if session.UserID == "" || session.Token == "" || session.Username != "cascer28" {
		t.Fatalf("unexpected session: %+v", session)
	}

	// Verify token is valid
	uid, ok := auth.Verify(testSecretKey, session.Token, time.Now())
	if !ok || uid != session.UserID {
		t.Fatalf("token verification failed: %s != %s", uid, session.UserID)
	}

	// 2. Duplicate Username -> USE
	_, err = svc.Register(ctx, usecase.RegisterInput{
		Username: "cascer28",
		Email:    "other@pandoria.web.id",
		Password: "Password123!",
	})
	if err == nil || apperror.Map(err).Code != apperror.UsernameExists {
		t.Fatalf("expected UsernameExists, got %v", err)
	}

	// 3. Duplicate Email -> EME
	_, err = svc.Register(ctx, usecase.RegisterInput{
		Username: "different_user",
		Email:    "cascer28@pandoria.web.id",
		Password: "Password123!",
	})
	if err == nil || apperror.Map(err).Code != apperror.EmailExists {
		t.Fatalf("expected EmailExists, got %v", err)
	}

	// 4. Invalid Username: Too short (<5 chars) -> IVP
	_, err = svc.Register(ctx, usecase.RegisterInput{
		Username: "abc",
		Email:    "abc@pandoria.web.id",
		Password: "Password123!",
	})
	if err == nil || apperror.Map(err).Code != apperror.InvalidParameter {
		t.Fatalf("expected InvalidParameter for short username, got %v", err)
	}

	// 5. Invalid Username: Contains Emoji -> IVP
	_, err = svc.Register(ctx, usecase.RegisterInput{
		Username: "user🔥anime",
		Email:    "emoji@pandoria.web.id",
		Password: "Password123!",
	})
	if err == nil || apperror.Map(err).Code != apperror.InvalidParameter {
		t.Fatalf("expected InvalidParameter for emoji username, got %v", err)
	}

	// 6. Login using Username
	loginUser, err := svc.Login(ctx, usecase.LoginInput{
		Identifier: "cascer28",
		Password:   "Password123!",
	})
	if err != nil {
		t.Fatalf("login by username failed: %v", err)
	}
	if loginUser.UserID != session.UserID {
		t.Fatalf("login by username user id mismatch: %s != %s", loginUser.UserID, session.UserID)
	}

	// 7. Login using Email (1 Form)
	loginEmail, err := svc.Login(ctx, usecase.LoginInput{
		Identifier: "CASCER28@pandoria.web.id", // test case-insensitivity
		Password:   "Password123!",
	})
	if err != nil {
		t.Fatalf("login by email failed: %v", err)
	}
	if loginEmail.UserID != session.UserID {
		t.Fatalf("login by email user id mismatch: %s != %s", loginEmail.UserID, session.UserID)
	}

	// 8. Login Wrong Password -> AUT
	_, err = svc.Login(ctx, usecase.LoginInput{
		Identifier: "cascer28",
		Password:   "WrongPassword!",
	})
	if err == nil || apperror.Map(err).Code != apperror.AuthenticationFailed {
		t.Fatalf("expected AuthenticationFailed, got %v", err)
	}

	// 9. Login User Not Found -> AUT
	_, err = svc.Login(ctx, usecase.LoginInput{
		Identifier: "unknown_user",
		Password:   "Password123!",
	})
	if err == nil || apperror.Map(err).Code != apperror.AuthenticationFailed {
		t.Fatalf("expected AuthenticationFailed for unknown user, got %v", err)
	}

	// 10. Me for registered user
	meProfile, err := svc.Me(ctx, session.UserID)
	if err != nil {
		t.Fatalf("me profile error: %v", err)
	}
	if meProfile.Username != "cascer28" || meProfile.IsGuest {
		t.Fatalf("unexpected me profile: %+v", meProfile)
	}

	// 11. Me for guest user
	guestProfile, err := svc.Me(ctx, "guest-1")
	if err != nil {
		t.Fatalf("guest me error: %v", err)
	}
	if guestProfile.Username != "GuestUser" || !guestProfile.IsGuest {
		t.Fatalf("unexpected guest profile: %+v", guestProfile)
	}

	// 12. Change Password (wrong old password -> IPW; success revokes old tokens & issues valid new token)
	_, err = svc.ChangePassword(ctx, session.UserID, "wrongPass", "NewPassword123!")
	if err == nil || apperror.Map(err).Code != apperror.InvalidOldPassword {
		t.Fatalf("expected InvalidOldPassword (IPW) on wrong old password, got: %v", err)
	}
	changeSession, err := svc.ChangePassword(ctx, session.UserID, "Password123!", "NewPassword123!")
	if err != nil || changeSession.Token == "" {
		t.Fatalf("failed to change password or missing token: %v", err)
	}
	if !svc.IsTokenRevoked(ctx, session.Token) {
		t.Fatal("expected old session token to be revoked after change password")
	}
	if svc.IsTokenRevoked(ctx, changeSession.Token) {
		t.Fatal("expected new session token from change password to remain valid")
	}

	// 13. Login with New Password
	afterChangeLogin, err := svc.Login(ctx, usecase.LoginInput{
		Identifier: "cascer28",
		Password:   "NewPassword123!",
	})
	if err != nil {
		t.Fatalf("login with new password failed: %v", err)
	}
	if svc.IsTokenRevoked(ctx, afterChangeLogin.Token) {
		t.Fatal("expected fresh login token after change password to remain valid")
	}

	// 14. Forgot Password (blind success + email link builder)
	var sentTo, sentLink string
	svc.SetResetEmailConfig(usecase.ResetEmailConfig{
		FrontendBaseURL: "https://pandoria.web.id",
		SendFunc: func(_ context.Context, toEmail, resetLink string) error {
			sentTo = toEmail
			sentLink = resetLink
			return nil
		},
	})
	err = svc.ForgotPassword(ctx, "nonexistent@pandoria.web.id")
	if err != nil {
		t.Fatalf("forgot password non-existent email should succeed blindly, got: %v", err)
	}
	if sentTo != "" {
		t.Fatalf("should not send email for nonexistent account, got %s", sentTo)
	}
	err = svc.ForgotPassword(ctx, "cascer28@pandoria.web.id")
	if err != nil {
		t.Fatalf("forgot password registered email failed: %v", err)
	}
	if sentTo != "cascer28@pandoria.web.id" || !strings.HasPrefix(sentLink, "https://pandoria.web.id/reset-password?token=") {
		t.Fatalf("unexpected reset email delivery: to=%q link=%q", sentTo, sentLink)
	}

	// 15. Reset Password (also revokes previous tokens and rejects replay)
	var resetToken string
	for token := range repo.resetTokens {
		resetToken = token
		break
	}
	if resetToken == "" {
		t.Fatal("expected reset token to be created")
	}
	resetSession, err := svc.ResetPassword(ctx, resetToken, "BrandNewPass123!")
	if err != nil || resetSession.Token == "" {
		t.Fatalf("reset password failed or missing token: %v", err)
	}
	if _, replayErr := svc.ResetPassword(ctx, resetToken, "AnotherPass123!"); replayErr == nil {
		t.Fatal("expected replayed reset token to be rejected")
	}
	if !svc.IsTokenRevoked(ctx, changeSession.Token) {
		t.Fatal("expected previous token to be revoked after reset password")
	}
	if svc.IsTokenRevoked(ctx, resetSession.Token) {
		t.Fatal("expected new token from reset password to remain valid")
	}

	// 16. Login with Reset Password
	_, err = svc.Login(ctx, usecase.LoginInput{
		Identifier: "cascer28",
		Password:   "BrandNewPass123!",
	})
	if err != nil {
		t.Fatalf("login with reset password failed: %v", err)
	}

	// 17. Update Preferences (adultConfirmedAt preserved on subsequent updates)
	updatedProf, err := svc.UpdatePreferences(ctx, session.UserID, true, "en", true)
	if err != nil || !updatedProf.ShowAdult || updatedProf.Language != "en" || updatedProf.AdultConfirmedAt == nil {
		t.Fatalf("unexpected updated preferences: %+v, err: %v", updatedProf, err)
	}

	// 18. Logout and Token Revocation
	err = svc.Logout(ctx, resetSession.Token)
	if err != nil {
		t.Fatalf("logout failed: %v", err)
	}
	if !svc.IsTokenRevoked(ctx, resetSession.Token) {
		t.Fatal("expected token to be revoked after logout")
	}
}

func TestBuildResetEmailMessage(t *testing.T) {
	raw := string(usecase.BuildResetEmailMessage(
		"no-reply@pandoria.web.id",
		"user@example.com\r\nBcc: evil@example.com",
		"https://pandoria.web.id/reset-password?token=abc&x=1",
	))
	if strings.Contains(raw, "\nBcc:") {
		t.Fatalf("expected CRLF header injection to be sanitized")
	}
	for i, line := range strings.Split(raw, "\r\n") {
		if len(line) > 998 {
			t.Fatalf("RFC 5321 line %d exceeds 998 bytes: %d", i+1, len(line))
		}
	}
	parsed, err := mail.ReadMessage(strings.NewReader(raw))
	if err != nil {
		t.Fatalf("mail.ReadMessage failed: %v", err)
	}
	if got := parsed.Header.Get("From"); got != "Pandoria <no-reply@pandoria.web.id>" {
		t.Fatalf("unexpected From: %q", got)
	}
	mt, params, err := mime.ParseMediaType(parsed.Header.Get("Content-Type"))
	if err != nil || mt != "multipart/alternative" {
		t.Fatalf("expected multipart/alternative, got %q err=%v", mt, err)
	}
	altReader := multipart.NewReader(parsed.Body, params["boundary"])
	var htmlDecoded string
	cids := map[string]int{}
	for {
		part, err := altReader.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("alt NextPart failed: %v", err)
		}
		pmt, pparams, _ := mime.ParseMediaType(part.Header.Get("Content-Type"))
		if pmt == "multipart/related" {
			relReader := multipart.NewReader(part, pparams["boundary"])
			for {
				rp, rerr := relReader.NextPart()
				if rerr == io.EOF {
					break
				}
				if rerr != nil {
					t.Fatalf("rel NextPart failed: %v", rerr)
				}
				rmt, _, _ := mime.ParseMediaType(rp.Header.Get("Content-Type"))
				if rmt == "text/html" {
					b, qerr := io.ReadAll(rp)
					if qerr != nil {
						t.Fatalf("html read failed: %v", qerr)
					}
					htmlDecoded = string(b)
				} else if cid := rp.Header.Get("Content-ID"); cid != "" {
					b64, _ := io.ReadAll(rp)
					dec, berr := base64.StdEncoding.DecodeString(strings.ReplaceAll(strings.ReplaceAll(string(b64), "\r", ""), "\n", ""))
					if berr != nil || len(dec) == 0 {
						t.Fatalf("invalid base64 for %s: err=%v len=%d", cid, berr, len(dec))
					}
					cids[cid] = len(dec)
				}
			}
		}
	}
	for _, wantCID := range []string{
		"<reset-header@pandoria>",
		"<icon-sakura@pandoria>",
		"<icon-clock@pandoria>",
		"<icon-key@pandoria>",
		"<icon-shield@pandoria>",
		"<reset-footer@pandoria>",
	} {
		if cids[wantCID] == 0 {
			t.Fatalf("missing inline CID part %s", wantCID)
		}
	}
	if parsed.Header.Get("X-Entity-Ref-ID") == "" {
		t.Fatal("expected X-Entity-Ref-ID header to prevent Gmail thread trimming")
	}
	for _, want := range []string{
		`src="cid:reset-header@pandoria"`,
		`src="cid:icon-sakura@pandoria"`,
		`src="cid:icon-clock@pandoria"`,
		`src="cid:icon-key@pandoria"`,
		`src="cid:icon-shield@pandoria"`,
		`src="cid:reset-footer@pandoria"`,
		"https://pandoria.web.id/reset-password?token=abc&amp;x=1",
		"Atur Ulang Password",
		"1 jam.",
	} {
		if !strings.Contains(htmlDecoded, want) {
			t.Fatalf("expected decoded HTML to contain %q", want)
		}
	}
}

func init() {
	// dummy bcrypt usage in test to ensure import
	_ = bcrypt.MinCost
}
