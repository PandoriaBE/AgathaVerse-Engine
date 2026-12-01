package usecase

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"html"
	"io/fs"
	"log/slog"
	"mime/quotedprintable"
	"net"
	"net/smtp"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
	emailassets "micro_anime/api/email"
	"micro_anime/internal/domain"
	"micro_anime/internal/platform/apperror"
	"micro_anime/internal/platform/auth"
)

const (
	sessionTokenTTL     = 30 * 24 * time.Hour
	revocationCacheTTL  = 60 * time.Second
	smtpCommandTimeout  = 15 * time.Second
	smtpDialTimeout     = 10 * time.Second
)

// dummyBcryptHash is compared against when login identifier is not found to equalize timing.
var dummyBcryptHash, _ = bcrypt.GenerateFromPassword([]byte("pandoria-dummy-timing-guard"), 10)

type ttlCache interface {
	SetWithTTL(ctx context.Context, key string, value any, ttl time.Duration)
}

type transactionalPasswordChanger interface {
	ChangePasswordAndRevokeTokens(ctx context.Context, userID, newHashedPassword string, validAfter time.Time) error
}

type transactionalPasswordResetter interface {
	CompletePasswordReset(ctx context.Context, token, userID, newHashedPassword string, validAfter time.Time) error
}

type cachedValidAfter struct {
	HasValue bool  `json:"hasValue"`
	Unix     int64 `json:"unix"`
}

var (
	usernameRegex = regexp.MustCompile(`^[a-zA-Z0-9_]{5,30}$`)
	emailRegex    = regexp.MustCompile(`^[a-zA-Z0-9._%+\-]+@[a-zA-Z0-9.\-]+\.[a-zA-Z]{2,}$`)
)

type ResetEmailConfig struct {
	FrontendBaseURL string
	SMTPHost        string
	SMTPPort        int
	SMTPUser        string
	SMTPPass        string
	SMTPFrom        string
	SendFunc        func(ctx context.Context, toEmail, resetLink string) error
}

type UserService struct {
	repo       domain.UserRepository
	authSecret string
	resetEmail ResetEmailConfig
	cache      domain.Cache
	smtpSem    chan struct{}
	bgWG       sync.WaitGroup
}

func NewUserService(repo domain.UserRepository, authSecret string) *UserService {
	return &UserService{
		repo:       repo,
		authSecret: authSecret,
		smtpSem:    make(chan struct{}, 4),
		resetEmail: ResetEmailConfig{
			FrontendBaseURL: "https://anime.pandoria.web.id",
			SMTPPort:        587,
			SMTPFrom:        "no-reply@pandoria.web.id",
		},
	}
}

func (s *UserService) Close() {
	s.bgWG.Wait()
}

func (s *UserService) SetCache(c domain.Cache) {
	s.cache = c
}

func (s *UserService) setCacheTTL(ctx context.Context, key string, value any, ttl time.Duration) {
	if s.cache == nil {
		return
	}
	if tc, ok := s.cache.(ttlCache); ok {
		tc.SetWithTTL(ctx, key, value, ttl)
		return
	}
	s.cache.Set(ctx, key, value)
}

func (s *UserService) SetResetEmailConfig(cfg ResetEmailConfig) {
	if strings.TrimSpace(cfg.FrontendBaseURL) == "" {
		cfg.FrontendBaseURL = "https://anime.pandoria.web.id"
	}
	if cfg.SMTPPort <= 0 {
		cfg.SMTPPort = 587
	}
	if strings.TrimSpace(cfg.SMTPFrom) == "" {
		cfg.SMTPFrom = "no-reply@pandoria.web.id"
	}
	s.resetEmail = cfg
}

func (s *UserService) issueSessionToken(userID string, validAfter *time.Time) (string, time.Time) {
	issuedAt := time.Now().UTC().Truncate(time.Second)
	if validAfter != nil && issuedAt.Before(*validAfter) {
		issuedAt = validAfter.UTC().Truncate(time.Second)
	}
	expiresAt := issuedAt.Add(sessionTokenTTL)
	return auth.Sign(s.authSecret, userID, expiresAt), expiresAt
}

func nextTokensValidAfter(current *time.Time) time.Time {
	next := time.Now().UTC().Truncate(time.Second).Add(1 * time.Second)
	if current != nil && !next.After(*current) {
		next = current.UTC().Truncate(time.Second).Add(1 * time.Second)
	}
	return next
}

func encodeQP(s string) string {
	var buf bytes.Buffer
	w := quotedprintable.NewWriter(&buf)
	_, _ = w.Write([]byte(s))
	_ = w.Close()
	return buf.String()
}

func sanitizeEmailHeader(v string) string {
	return strings.NewReplacer("\r", "", "\n", "").Replace(strings.TrimSpace(v))
}

type emailCIDAsset struct {
	cid         string
	filename    string
	contentType string
}

var resetEmailCIDAssets = []emailCIDAsset{
	{cid: "reset-header@pandoria", filename: "reset-header.jpg", contentType: "image/jpeg"},
	{cid: "icon-sakura@pandoria", filename: "icon-sakura.png", contentType: "image/png"},
	{cid: "icon-clock@pandoria", filename: "icon-clock.png", contentType: "image/png"},
	{cid: "icon-key@pandoria", filename: "icon-key.png", contentType: "image/png"},
	{cid: "icon-shield@pandoria", filename: "icon-shield.png", contentType: "image/png"},
	{cid: "reset-footer@pandoria", filename: "reset-footer.jpg", contentType: "image/jpeg"},
}

func writeBase64Lines(buf *bytes.Buffer, data []byte) {
	encoded := base64.StdEncoding.EncodeToString(data)
	for i := 0; i < len(encoded); i += 76 {
		end := i + 76
		if end > len(encoded) {
			end = len(encoded)
		}
		buf.WriteString(encoded[i:end])
		buf.WriteString("\r\n")
	}
}

func BuildResetEmailMessage(fromAddr, toEmail, resetLink string) []byte {
	fromAddr = sanitizeEmailHeader(fromAddr)
	toEmail = sanitizeEmailHeader(toEmail)
	safeLink := html.EscapeString(resetLink)
	idSuffix := strings.ReplaceAll(uuid.NewString(), "-", "")
	altBoundary := "pandoria-alt-" + idSuffix
	relBoundary := "pandoria-rel-" + idSuffix
	msgDomain := "pandoria.web.id"
	if at := strings.LastIndex(fromAddr, "@"); at > 0 && at+1 < len(fromAddr) {
		msgDomain = fromAddr[at+1:]
	}

	plain := fmt.Sprintf(
		"Halo,\r\n\r\nKami menerima permintaan untuk mengatur ulang password akun Pandoria Anda.\r\nTautan ini berlaku selama 1 jam:\r\n%s\r\n\r\nJika Anda tidak meminta pengaturan ulang password ini, abaikan email ini dengan aman.\r\n\r\n© 2026 Pandoria. Semua hak dilindungi.\r\n",
		resetLink,
	)

	htmlBody := fmt.Sprintf(`<!DOCTYPE html>
<html lang="id" xmlns="http://www.w3.org/1999/xhtml">
<head>
<meta charset="UTF-8">
<meta name="viewport" content="width=device-width,initial-scale=1.0">
<meta name="color-scheme" content="dark">
<meta name="supported-color-schemes" content="dark">
<title>Atur Ulang Password Pandoria</title>
<style type="text/css">
@media only screen and (max-width:480px) {
  .outer-pad { padding: 12px 8px !important; }
  .body-pad { padding-left: 18px !important; padding-right: 18px !important; }
  .title-text { font-size: 23px !important; }
  .cta-link { padding: 13px 22px !important; font-size: 14.5px !important; }
  .url-cell { padding: 11px 12px !important; font-size: 12px !important; }
  .copy-text { font-size: 11px !important; padding-left: 6px !important; padding-right: 6px !important; }
}
</style>
</head>
<body style="margin:0;padding:0;background-color:#0c090a;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,Helvetica,Arial,sans-serif;color:#f4ede9;-webkit-text-size-adjust:100%%;">
<div style="display:none;max-height:0;overflow:hidden;opacity:0;mso-hide:all;">Kami menerima permintaan untuk mengatur ulang password akun Pandoria Anda. Tautan ini berlaku selama 1 jam.&nbsp;&#847;&nbsp;&#847;&nbsp;&#847;</div>
<table role="presentation" width="100%%" cellpadding="0" cellspacing="0" border="0" bgcolor="#0c090a" style="width:100%%;background-color:#0c090a;border-collapse:collapse;">
<tr>
<td class="outer-pad" align="center" style="padding:20px 10px;">
<table role="presentation" width="100%%" cellpadding="0" cellspacing="0" border="0" bgcolor="#110c0b" style="width:100%%;max-width:560px;margin:0 auto;background-color:#110c0b;border:1px solid #b94327;border-radius:16px;border-collapse:separate;border-spacing:0;overflow:hidden;box-shadow:0 0 28px rgba(232,99,50,0.20);">
<tr>
<td style="padding:0;line-height:0;font-size:0;background-color:#110c0b;">
<img src="cid:reset-header@pandoria" alt="Pandoria" style="display:block;width:100%%;max-width:560px;height:auto;border:0;border-radius:15px 15px 0 0;">
</td>
</tr>
<tr>
<td class="body-pad" align="center" style="padding:10px 28px 0;background-color:#110c0b;">
<h1 class="title-text" style="margin:0;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,Helvetica,Arial,sans-serif;font-size:28px;line-height:1.25;font-weight:700;color:#ffffff;letter-spacing:-0.01em;">Atur Ulang Password</h1>
</td>
</tr>
<tr>
<td class="body-pad" style="padding:12px 32px 0;background-color:#110c0b;">
<table role="presentation" width="100%%" cellpadding="0" cellspacing="0" border="0" style="width:100%%;border-collapse:collapse;">
<tr>
<td valign="middle" style="width:45%%;">
<div style="height:1px;line-height:1px;font-size:1px;background-color:#9e3f20;background-image:linear-gradient(90deg,#110c0b 0%%,#e05f2d 100%%);">&nbsp;</div>
</td>
<td align="center" valign="middle" style="width:44px;padding:0 10px;">
<img src="cid:icon-sakura@pandoria" alt="" width="24" height="23" style="display:block;border:0;margin:0 auto;">
</td>
<td valign="middle" style="width:45%%;">
<div style="height:1px;line-height:1px;font-size:1px;background-color:#9e3f20;background-image:linear-gradient(90deg,#e05f2d 0%%,#110c0b 100%%);">&nbsp;</div>
</td>
</tr>
</table>
</td>
</tr>
<tr>
<td class="body-pad" style="padding:20px 28px 0;background-color:#110c0b;">
<p style="margin:0 0 12px;font-size:15px;line-height:1.6;color:#f4ede9;">Halo,</p>
<p style="margin:0 0 16px;font-size:15px;line-height:1.6;color:#f4ede9;">Kami menerima permintaan untuk mengatur ulang password akun Pandoria Anda.</p>
<table role="presentation" cellpadding="0" cellspacing="0" border="0" style="border-collapse:collapse;">
<tr>
<td width="28" valign="middle" style="padding:0;">
<img src="cid:icon-clock@pandoria" alt="" width="19" height="19" style="display:block;border:0;">
</td>
<td valign="middle" style="font-size:14.5px;line-height:1.5;color:#f4ede9;">Tautan ini berlaku selama <strong style="color:#ff7a45;font-weight:700;">1 jam.</strong></td>
</tr>
</table>
</td>
</tr>
<tr>
<td class="body-pad" align="center" style="padding:26px 20px 26px;background-color:#110c0b;">
<table role="presentation" align="center" cellpadding="0" cellspacing="0" border="0" style="margin:0 auto;border-collapse:separate;">
<tr>
<td align="center" bgcolor="#ec4c12" style="background-color:#ec4c12;background-image:linear-gradient(180deg,#ff7744 0%%,#e84307 100%%);border-radius:999px;border:1px solid #ff9a68;box-shadow:0 8px 24px rgba(236,76,18,0.45);">
<a class="cta-link" href="%[1]s" target="_blank" style="display:inline-block;padding:14px 28px;color:#ffffff;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,Helvetica,Arial,sans-serif;font-size:15.5px;font-weight:700;line-height:20px;text-decoration:none;border-radius:999px;white-space:nowrap;"><img src="cid:icon-key@pandoria" alt="" width="18" height="18" style="display:inline-block;width:18px;height:18px;vertical-align:middle;margin-right:9px;border:0;"><span style="color:#ffffff;vertical-align:middle;">Atur Ulang Password</span></a>
</td>
</tr>
</table>
</td>
</tr>
<tr>
<td class="body-pad" style="padding:0 28px 20px;background-color:#110c0b;">
<div style="height:1px;line-height:1px;font-size:1px;background-color:#4d2415;background-image:linear-gradient(90deg,#110c0b 0%%,#6e341c 50%%,#110c0b 100%%);">&nbsp;</div>
</td>
</tr>
<tr>
<td class="body-pad" style="padding:0 28px 10px;background-color:#110c0b;">
<p style="margin:0;font-size:13.5px;line-height:1.55;color:#e8ddd8;">Jika tombol di atas tidak berfungsi, salin dan buka tautan berikut:</p>
</td>
</tr>
<tr>
<td class="body-pad" style="padding:0 28px 18px;background-color:#110c0b;">
<table role="presentation" width="100%%" cellpadding="0" cellspacing="0" border="0" bgcolor="#261712" style="width:100%%;table-layout:fixed;background-color:#261712;border:1px solid #d46936;border-radius:10px;border-collapse:separate;">
<tr>
<td class="url-cell" style="padding:12px 14px;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,Helvetica,Arial,sans-serif;font-size:12.5px;line-height:1.55;word-break:break-all;overflow-wrap:anywhere;color:#ffa86d;">
<a href="%[1]s" target="_blank" style="color:#ffa86d !important;text-decoration:none !important;word-break:break-all;overflow-wrap:anywhere;"><span style="color:#ffa86d;text-decoration:none;">%[1]s</span></a>
</td>
</tr>
</table>
</td>
</tr>
<tr>
<td class="body-pad" style="padding:0 28px 22px;background-color:#110c0b;">
<table role="presentation" width="100%%" cellpadding="0" cellspacing="0" border="0" bgcolor="#2e1810" style="width:100%%;background-color:#2e1810;background-image:linear-gradient(180deg,#391d13 0%%,#26130c 100%%);border:1px solid #7a361d;border-radius:12px;border-collapse:separate;">
<tr>
<td width="48" align="center" valign="middle" style="padding:14px 0 14px 10px;">
<img src="cid:icon-shield@pandoria" alt="" width="24" height="26" style="display:block;border:0;margin:0 auto;">
</td>
<td width="1" valign="middle" style="padding:12px 0;">
<div style="width:1px;height:36px;background-color:#9c4b2b;font-size:1px;line-height:1px;">&nbsp;</div>
</td>
<td valign="middle" style="padding:14px 16px 14px 14px;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,Helvetica,Arial,sans-serif;font-size:13px;line-height:1.55;color:#ebe0da;">Jika Anda tidak meminta pengaturan ulang password ini, abaikan email ini dengan aman.</td>
</tr>
</table>
</td>
</tr>
<tr>
<td style="padding:0;line-height:0;font-size:0;background-color:#110c0b;">
<img src="cid:reset-footer@pandoria" alt="© 2026 Pandoria. Semua hak dilindungi." style="display:block;width:100%%;max-width:560px;height:auto;border:0;border-radius:0 0 15px 15px;">
</td>
</tr>
</table>
</td>
</tr>
</table>
</body>
</html>`, safeLink)

	var buf bytes.Buffer
	fmt.Fprintf(&buf, "From: Pandoria <%s>\r\n", fromAddr)
	fmt.Fprintf(&buf, "To: %s\r\n", toEmail)
	buf.WriteString("Subject: Atur Ulang Password Pandoria\r\n")
	fmt.Fprintf(&buf, "Date: %s\r\n", time.Now().UTC().Format(time.RFC1123Z))
	fmt.Fprintf(&buf, "Message-ID: <%s@%s>\r\n", uuid.NewString(), msgDomain)
	fmt.Fprintf(&buf, "X-Entity-Ref-ID: %s\r\n", uuid.NewString())
	buf.WriteString("MIME-Version: 1.0\r\n")
	fmt.Fprintf(&buf, "Content-Type: multipart/alternative; boundary=%q\r\n\r\n", altBoundary)

	fmt.Fprintf(&buf, "--%s\r\n", altBoundary)
	buf.WriteString("Content-Type: text/plain; charset=UTF-8\r\n")
	buf.WriteString("Content-Transfer-Encoding: quoted-printable\r\n\r\n")
	buf.WriteString(encodeQP(plain))
	buf.WriteString("\r\n")

	fmt.Fprintf(&buf, "--%s\r\n", altBoundary)
	fmt.Fprintf(&buf, "Content-Type: multipart/related; boundary=%q; type=\"text/html\"\r\n\r\n", relBoundary)

	fmt.Fprintf(&buf, "--%s\r\n", relBoundary)
	buf.WriteString("Content-Type: text/html; charset=UTF-8\r\n")
	buf.WriteString("Content-Transfer-Encoding: quoted-printable\r\n\r\n")
	buf.WriteString(encodeQP(htmlBody))
	buf.WriteString("\r\n")

	for _, asset := range resetEmailCIDAssets {
		raw, err := fs.ReadFile(emailassets.Assets, asset.filename)
		if err != nil {
			continue
		}
		fmt.Fprintf(&buf, "--%s\r\n", relBoundary)
		fmt.Fprintf(&buf, "Content-Type: %s; name=%q\r\n", asset.contentType, asset.filename)
		buf.WriteString("Content-Transfer-Encoding: base64\r\n")
		fmt.Fprintf(&buf, "Content-ID: <%s>\r\n", asset.cid)
		fmt.Fprintf(&buf, "Content-Disposition: inline; filename=%q\r\n\r\n", asset.filename)
		writeBase64Lines(&buf, raw)
	}

	fmt.Fprintf(&buf, "--%s--\r\n", relBoundary)
	fmt.Fprintf(&buf, "--%s--\r\n", altBoundary)
	return buf.Bytes()
}

func SendResetSMTP(cfg ResetEmailConfig, toEmail, resetLink string) error {
	addr := net.JoinHostPort(cfg.SMTPHost, strconv.Itoa(cfg.SMTPPort))
	dialer := &net.Dialer{Timeout: smtpDialTimeout}
	conn, err := dialer.Dial("tcp", addr)
	if err != nil {
		return err
	}
	_ = conn.SetDeadline(time.Now().Add(smtpCommandTimeout))

	client, err := smtp.NewClient(conn, cfg.SMTPHost)
	if err != nil {
		_ = conn.Close()
		return err
	}
	defer func() { _ = client.Close() }()

	if ok, _ := client.Extension("STARTTLS"); ok {
		if err := client.StartTLS(&tls.Config{ServerName: cfg.SMTPHost, MinVersion: tls.VersionTLS12}); err != nil {
			return err
		}
	}
	if cfg.SMTPUser != "" {
		if err := client.Auth(smtp.PlainAuth("", cfg.SMTPUser, cfg.SMTPPass, cfg.SMTPHost)); err != nil {
			return err
		}
	}
	if err := client.Mail(cfg.SMTPFrom); err != nil {
		return err
	}
	if err := client.Rcpt(toEmail); err != nil {
		return err
	}
	wc, err := client.Data()
	if err != nil {
		return err
	}
	if _, err := wc.Write(BuildResetEmailMessage(cfg.SMTPFrom, toEmail, resetLink)); err != nil {
		_ = wc.Close()
		return err
	}
	if err := wc.Close(); err != nil {
		return err
	}
	return client.Quit()
}

type RegisterInput struct {
	Username    string
	Email       string
	Password    string
	Language    string
	GuestUserID string
}

type LoginInput struct {
	Identifier  string
	Password    string
	GuestUserID string
}

func (s *UserService) Register(ctx context.Context, input RegisterInput) (*domain.AuthAccountSession, error) {
	username := strings.TrimSpace(input.Username)
	if !usernameRegex.MatchString(username) {
		return nil, apperror.New(apperror.InvalidParameter, errors.New("username must be 5-30 alphanumeric characters without emojis"))
	}

	email := strings.ToLower(strings.TrimSpace(input.Email))
	if !emailRegex.MatchString(email) {
		return nil, apperror.New(apperror.InvalidParameter, errors.New("invalid email format"))
	}

	password := input.Password
	if len(password) < 6 || len(password) > 100 {
		return nil, apperror.New(apperror.InvalidParameter, errors.New("password must be between 6 and 100 characters"))
	}

	lang := strings.TrimSpace(input.Language)
	if lang == "" {
		lang = "id"
	}

	// 1. Check uniqueness
	if exists, _ := s.repo.CheckUsernameExists(ctx, username); exists {
		return nil, apperror.New(apperror.UsernameExists, errors.New("username already registered"))
	}
	if exists, _ := s.repo.CheckEmailExists(ctx, email); exists {
		return nil, apperror.New(apperror.EmailExists, errors.New("email already registered"))
	}

	// 2. Hash password with bcrypt cost 10
	hashed, err := bcrypt.GenerateFromPassword([]byte(password), 10)
	if err != nil {
		return nil, apperror.New(apperror.InternalError, err)
	}

	acc := &domain.UserAccount{
		ID:        uuid.NewString(),
		Username:  username,
		Email:     email,
		Password:  string(hashed),
		Language:  lang,
		ShowAdult: false,
	}

	if err := s.repo.CreateAccount(ctx, acc); err != nil {
		return nil, err
	}

	// 3. Migrate guest progress & bookmarks if guestUserId was provided
	if input.GuestUserID != "" && input.GuestUserID != acc.ID {
		_ = s.repo.MigrateGuestData(ctx, input.GuestUserID, acc.ID)
	}

	// 4. Issue 30-day token
	token, expiresAt := s.issueSessionToken(acc.ID, nil)

	return &domain.AuthAccountSession{
		Token:            token,
		UserID:           acc.ID,
		Username:         acc.Username,
		Email:            acc.Email,
		Language:         acc.Language,
		ShowAdult:        acc.ShowAdult,
		AdultConfirmedAt: acc.AdultConfirmedAt,
		DisplayName:      acc.Username,
		ExpiresAt:        expiresAt.UTC().Format(time.RFC3339),
	}, nil
}

func (s *UserService) Login(ctx context.Context, input LoginInput) (*domain.AuthAccountSession, error) {
	id := strings.TrimSpace(input.Identifier)
	if id == "" || len(input.Password) == 0 {
		return nil, apperror.New(apperror.InvalidParameter, errors.New("identifier and password are required"))
	}

	acc, err := s.repo.FindAccountByIdentifier(ctx, id)
	if err != nil || acc == nil {
		// Equalize response timing with a dummy bcrypt check.
		_ = bcrypt.CompareHashAndPassword(dummyBcryptHash, []byte(input.Password))
		return nil, apperror.New(apperror.AuthenticationFailed, errors.New("invalid credentials"))
	}

	if err := bcrypt.CompareHashAndPassword([]byte(acc.Password), []byte(input.Password)); err != nil {
		return nil, apperror.New(apperror.AuthenticationFailed, errors.New("invalid credentials"))
	}

	// Migrate guest progress & bookmarks if guestUserId was provided
	if input.GuestUserID != "" && input.GuestUserID != acc.ID {
		_ = s.repo.MigrateGuestData(ctx, input.GuestUserID, acc.ID)
	}

	token, expiresAt := s.issueSessionToken(acc.ID, acc.TokensValidAfter)

	return &domain.AuthAccountSession{
		Token:            token,
		UserID:           acc.ID,
		Username:         acc.Username,
		Email:            acc.Email,
		Language:         acc.Language,
		ShowAdult:        acc.ShowAdult,
		AdultConfirmedAt: acc.AdultConfirmedAt,
		DisplayName:      acc.Username,
		ExpiresAt:        expiresAt.UTC().Format(time.RFC3339),
	}, nil
}

func (s *UserService) Me(ctx context.Context, userID string) (*domain.UserProfile, error) {
	cleanID := strings.TrimSpace(userID)
	if cleanID == "" {
		return nil, apperror.New(apperror.AuthenticationFailed, errors.New("user id required"))
	}
	acc, err := s.repo.FindAccountByID(ctx, cleanID)
	if err == nil && acc != nil {
		return &domain.UserProfile{
			ID:               acc.ID,
			Username:         acc.Username,
			Email:            acc.Email,
			Language:         acc.Language,
			ShowAdult:        acc.ShowAdult,
			AdultConfirmedAt: acc.AdultConfirmedAt,
			CreatedAt:        acc.CreatedAt,
			IsGuest:          false,
		}, nil
	}

	// Fallback to guest user from users table
	name, createdAt, gErr := s.repo.FindGuestUserByID(ctx, cleanID)
	if gErr == nil && name != "" {
		return &domain.UserProfile{
			ID:        cleanID,
			Username:  name,
			Email:     "",
			Language:  "id",
			ShowAdult: false,
			CreatedAt: createdAt,
			IsGuest:   true,
		}, nil
	}

	return nil, apperror.New(apperror.DataNotFound, errors.New("user not found"))
}

func (s *UserService) UpdatePreferences(ctx context.Context, userID string, showAdult bool, language string, confirmAdult bool) (*domain.UserProfile, error) {
	cleanID := strings.TrimSpace(userID)
	if cleanID == "" {
		return nil, apperror.New(apperror.AuthenticationFailed, errors.New("user id required"))
	}
	acc, err := s.repo.FindAccountByID(ctx, cleanID)
	if err != nil || acc == nil {
		return nil, apperror.New(apperror.AuthenticationFailed, errors.New("user not found"))
	}
	lang := acc.Language
	if language != "" {
		lang = language
	}
	if err := s.repo.UpdatePreferences(ctx, cleanID, showAdult, lang, confirmAdult); err != nil {
		return nil, err
	}
	acc.ShowAdult = showAdult
	acc.Language = lang
	if confirmAdult && acc.AdultConfirmedAt == nil {
		now := time.Now().UTC()
		acc.AdultConfirmedAt = &now
	}
	return &domain.UserProfile{
		ID:               acc.ID,
		Username:         acc.Username,
		Email:            acc.Email,
		Language:         acc.Language,
		ShowAdult:        acc.ShowAdult,
		AdultConfirmedAt: acc.AdultConfirmedAt,
		CreatedAt:        acc.CreatedAt,
		IsGuest:          false,
	}, nil
}

func (s *UserService) Logout(ctx context.Context, token string) error {
	cleanToken := strings.Trim(strings.TrimPrefix(token, "Bearer "), " \"'\t\r\n")
	parts := strings.Split(cleanToken, ".")
	if len(parts) != 3 {
		return nil
	}
	expires, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil {
		expires = time.Now().Add(sessionTokenTTL).Unix()
	}
	expiresAt := time.Unix(expires, 0)
	if err := s.repo.RevokeToken(ctx, parts[2], parts[0], expiresAt); err != nil {
		return err
	}
	ttl := time.Until(expiresAt)
	if ttl > 24*time.Hour || ttl <= 0 {
		ttl = 24 * time.Hour
	}
	s.setCacheTTL(ctx, "micro_anime:v1:revoked:"+parts[2], true, ttl)
	return nil
}

func (s *UserService) IsTokenRevoked(ctx context.Context, token string) bool {
	cleanToken := strings.Trim(strings.TrimPrefix(token, "Bearer "), " \"'\t\r\n")
	parts := strings.Split(cleanToken, ".")
	if len(parts) != 3 {
		return false
	}
	sigKey := "micro_anime:v1:revoked:" + parts[2]
	var cachedRevoked bool
	if s.cache != nil && s.cache.Get(ctx, sigKey, &cachedRevoked) {
		if cachedRevoked {
			return true
		}
	} else {
		revoked, err := s.repo.IsTokenRevoked(ctx, parts[2])
		if err != nil {
			// Fail closed on database error/timeout so revoked tokens cannot bypass auth.
			slog.Warn("token revocation lookup failed; failing closed", "error", err)
			return true
		}
		s.setCacheTTL(ctx, sigKey, revoked, revocationCacheTTL)
		if revoked {
			return true
		}
	}
	expUnix, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil {
		return false
	}
	issuedAt := time.Unix(expUnix, 0).UTC().Add(-sessionTokenTTL)
	tvaKey := "micro_anime:v1:tva:" + parts[0]
	var cachedTVA cachedValidAfter
	if s.cache != nil && s.cache.Get(ctx, tvaKey, &cachedTVA) {
		if cachedTVA.HasValue && issuedAt.Before(time.Unix(cachedTVA.Unix, 0).UTC()) {
			return true
		}
		return false
	}
	validAfter, err := s.repo.GetTokensValidAfter(ctx, parts[0])
	if err != nil {
		slog.Warn("tokens_valid_after lookup failed; failing closed", "userId", parts[0], "error", err)
		return true
	}
	val := cachedValidAfter{}
	if validAfter != nil {
		val.HasValue = true
		val.Unix = validAfter.UTC().Unix()
	}
	s.setCacheTTL(ctx, tvaKey, val, revocationCacheTTL)
	if validAfter != nil && issuedAt.Before(*validAfter) {
		return true
	}
	return false
}

func (s *UserService) ChangePassword(ctx context.Context, userID, oldPassword, newPassword string) (*domain.AuthAccountSession, error) {
	cleanID := strings.TrimSpace(userID)
	if cleanID == "" {
		return nil, apperror.New(apperror.AuthenticationFailed, errors.New("user id required"))
	}
	if len(newPassword) < 6 || len(newPassword) > 100 {
		return nil, apperror.New(apperror.InvalidParameter, errors.New("new password must be between 6 and 100 characters"))
	}
	acc, err := s.repo.FindAccountByID(ctx, cleanID)
	if err != nil || acc == nil {
		return nil, apperror.New(apperror.AuthenticationFailed, errors.New("user not found"))
	}
	if err := bcrypt.CompareHashAndPassword([]byte(acc.Password), []byte(oldPassword)); err != nil {
		return nil, apperror.New(apperror.InvalidOldPassword, errors.New("invalid old password"))
	}
	hashed, err := bcrypt.GenerateFromPassword([]byte(newPassword), 10)
	if err != nil {
		return nil, apperror.New(apperror.InternalError, err)
	}
	validAfter := nextTokensValidAfter(acc.TokensValidAfter)
	if txRepo, ok := s.repo.(transactionalPasswordChanger); ok {
		if err := txRepo.ChangePasswordAndRevokeTokens(ctx, cleanID, string(hashed), validAfter); err != nil {
			return nil, err
		}
	} else {
		if err := s.repo.ChangePassword(ctx, cleanID, string(hashed)); err != nil {
			return nil, err
		}
		if err := s.repo.RevokeAllUserTokens(ctx, cleanID, validAfter); err != nil {
			slog.Error("failed to update tokens_valid_after on change-password", "userId", cleanID, "error", err)
		}
	}
	s.setCacheTTL(ctx, "micro_anime:v1:tva:"+cleanID, cachedValidAfter{HasValue: true, Unix: validAfter.UTC().Unix()}, revocationCacheTTL)
	token, expiresAt := s.issueSessionToken(acc.ID, &validAfter)
	return &domain.AuthAccountSession{
		Token:            token,
		UserID:           acc.ID,
		Username:         acc.Username,
		Email:            acc.Email,
		Language:         acc.Language,
		ShowAdult:        acc.ShowAdult,
		AdultConfirmedAt: acc.AdultConfirmedAt,
		DisplayName:      acc.Username,
		ExpiresAt:        expiresAt.UTC().Format(time.RFC3339),
	}, nil
}

func (s *UserService) ForgotPassword(ctx context.Context, email string) error {
	cleanEmail := strings.ToLower(strings.TrimSpace(email))
	if cleanEmail == "" {
		return apperror.New(apperror.InvalidParameter, errors.New("email required"))
	}
	acc, err := s.repo.FindAccountByIdentifier(ctx, cleanEmail)
	if err != nil || acc == nil {
		// Blind success: return nil even if email not registered to prevent enumeration
		return nil
	}
	// Generate 1-hour reset token
	token := uuid.NewString()
	expiresAt := time.Now().UTC().Add(1 * time.Hour)
	if err := s.repo.CreatePasswordResetToken(ctx, acc.ID, token, expiresAt); err != nil {
		slog.Error("failed to persist password reset token", "userId", acc.ID, "error", err)
		return nil
	}
	baseURL := strings.TrimRight(s.resetEmail.FrontendBaseURL, "/")
	if baseURL == "" {
		baseURL = "https://anime.pandoria.web.id"
	}
	resetLink := baseURL + "/reset-password?token=" + url.QueryEscape(token)
	if s.resetEmail.SendFunc != nil {
		if sendErr := s.resetEmail.SendFunc(ctx, acc.Email, resetLink); sendErr != nil {
			slog.Error("password reset email send failed", "userId", acc.ID, "error", sendErr)
		}
		return nil
	}
	if s.resetEmail.SMTPHost != "" {
		cfg := s.resetEmail
		to := acc.Email
		userID := acc.ID
		s.bgWG.Add(1)
		go func() {
			defer s.bgWG.Done()
			defer func() {
				if r := recover(); r != nil {
					slog.Error("panic in password reset SMTP sender", "userId", userID, "panic", r)
				}
			}()
			s.smtpSem <- struct{}{}
			defer func() { <-s.smtpSem }()
			if sendErr := SendResetSMTP(cfg, to, resetLink); sendErr != nil {
				slog.Error("password reset SMTP send failed", "userId", userID, "error", sendErr)
				return
			}
			slog.Info("password reset SMTP email sent", "userId", userID)
		}()
		return nil
	}
	slog.Warn("password reset email not sent: SMTP_HOST not configured", "userId", acc.ID)
	return nil
}

func (s *UserService) ResetPassword(ctx context.Context, token, newPassword string) (*domain.AuthAccountSession, error) {
	cleanToken := strings.TrimSpace(token)
	if cleanToken == "" {
		return nil, apperror.New(apperror.InvalidParameter, errors.New("reset token required"))
	}
	if len(newPassword) < 6 || len(newPassword) > 100 {
		return nil, apperror.New(apperror.InvalidParameter, errors.New("password must be between 6 and 100 characters"))
	}
	prt, err := s.repo.FindValidResetToken(ctx, cleanToken)
	if err != nil || prt == nil {
		return nil, apperror.New(apperror.AuthenticationFailed, errors.New("invalid or expired reset token"))
	}
	hashed, err := bcrypt.GenerateFromPassword([]byte(newPassword), 10)
	if err != nil {
		return nil, apperror.New(apperror.InternalError, err)
	}
	acc, _ := s.repo.FindAccountByID(ctx, prt.UserID)
	var prevValidAfter *time.Time
	if acc != nil {
		prevValidAfter = acc.TokensValidAfter
	}
	validAfter := nextTokensValidAfter(prevValidAfter)
	if txRepo, ok := s.repo.(transactionalPasswordResetter); ok {
		// Atomically claim the reset token, update password, and revoke all old sessions in one TX.
		if err := txRepo.CompletePasswordReset(ctx, cleanToken, prt.UserID, string(hashed), validAfter); err != nil {
			return nil, err
		}
	} else {
		// Fallback for mock repositories: claim token before mutating password to prevent replay.
		if err := s.repo.MarkResetTokenUsed(ctx, cleanToken); err != nil {
			return nil, apperror.New(apperror.AuthenticationFailed, errors.New("invalid or expired reset token"))
		}
		if err := s.repo.ChangePassword(ctx, prt.UserID, string(hashed)); err != nil {
			return nil, err
		}
		if err := s.repo.RevokeAllUserTokens(ctx, prt.UserID, validAfter); err != nil {
			slog.Error("failed to update tokens_valid_after on reset-password", "userId", prt.UserID, "error", err)
		}
	}
	s.setCacheTTL(ctx, "micro_anime:v1:tva:"+prt.UserID, cachedValidAfter{HasValue: true, Unix: validAfter.UTC().Unix()}, revocationCacheTTL)
	sessionToken, expiresAt := s.issueSessionToken(prt.UserID, &validAfter)
	username := ""
	email := ""
	lang := "id"
	showAdult := false
	var adultConfirmedAt *time.Time
	if acc != nil {
		username = acc.Username
		email = acc.Email
		lang = acc.Language
		showAdult = acc.ShowAdult
		adultConfirmedAt = acc.AdultConfirmedAt
	}
	return &domain.AuthAccountSession{
		Token:            sessionToken,
		UserID:           prt.UserID,
		Username:         username,
		Email:            email,
		Language:         lang,
		ShowAdult:        showAdult,
		AdultConfirmedAt: adultConfirmedAt,
		DisplayName:      username,
		ExpiresAt:        expiresAt.UTC().Format(time.RFC3339),
	}, nil
}
