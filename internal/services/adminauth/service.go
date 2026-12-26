package adminauth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"net/netip"
	"strconv"
	"strings"
	"time"

	db "paysplit/internal/database/sqlc"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

var (
	ErrInvalidCredentials = errors.New("invalid admin credentials")
	ErrAdminDisabled      = errors.New("admin account is inactive")
	ErrSessionInvalid     = errors.New("invalid or expired admin session")
	ErrInvalidResetCode   = errors.New("invalid or expired password reset code")
	ErrAdminExists        = errors.New("admin email already exists")
)

const (
	pbkdf2Iterations = 210000
	sessionTTL       = 12 * time.Hour
	resetCodeTTL     = 15 * time.Minute
)

// HashPassword produces a salted PBKDF2-HMAC-SHA256 hash using only Go standard library.
func HashPassword(password string) (string, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	dk := pbkdf2SHA256([]byte(password), salt, pbkdf2Iterations, 32)
	return fmt.Sprintf("pbkdf2-sha256$%d$%s$%s",
		pbkdf2Iterations,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(dk),
	), nil
}

func VerifyPassword(password, encoded string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 4 || parts[0] != "pbkdf2-sha256" {
		return false
	}
	iters, err := strconv.Atoi(parts[1])
	if err != nil || iters < 10000 {
		return false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[2])
	if err != nil {
		return false
	}
	expected, err := base64.RawStdEncoding.DecodeString(parts[3])
	if err != nil {
		return false
	}
	actual := pbkdf2SHA256([]byte(password), salt, iters, len(expected))
	return subtle.ConstantTimeCompare(actual, expected) == 1
}

// pbkdf2SHA256 implements RFC 2898 PBKDF2 with HMAC-SHA256.
func pbkdf2SHA256(password, salt []byte, iter, keyLen int) []byte {
	prf := hmac.New(sha256.New, password)
	hashLen := prf.Size()
	numBlocks := (keyLen + hashLen - 1) / hashLen

	var buf [4]byte
	dk := make([]byte, 0, numBlocks*hashLen)
	u := make([]byte, hashLen)

	for block := 1; block <= numBlocks; block++ {
		prf.Reset()
		prf.Write(salt)
		binary.BigEndian.PutUint32(buf[:], uint32(block))
		prf.Write(buf[:])
		dk = prf.Sum(dk)
		t := dk[len(dk)-hashLen:]
		copy(u, t)

		for n := 2; n <= iter; n++ {
			prf.Reset()
			prf.Write(u)
			u = u[:0]
			u = prf.Sum(u)
			for x := range u {
				t[x] ^= u[x]
			}
		}
	}
	return dk[:keyLen]
}

func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func generateOpaqueToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return "adm_" + base64.RawURLEncoding.EncodeToString(b), nil
}

func generateResetCode() (string, error) {
	b := make([]byte, 4)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	num := binary.BigEndian.Uint32(b) % 900000
	return fmt.Sprintf("%06d", 100000+num), nil
}

type Service struct {
	queries *db.Queries
}

func NewService(queries *db.Queries) *Service {
	return &Service{queries: queries}
}

type LoginResult struct {
	Token     string       `json:"access_token"`
	ExpiresAt time.Time    `json:"expires_at"`
	Admin     db.AdminUser `json:"admin"`
}

func (s *Service) Login(ctx context.Context, email, password, ip, userAgent string) (LoginResult, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	admin, err := s.queries.GetAdminByEmail(ctx, email)
	if errors.Is(err, pgx.ErrNoRows) {
		return LoginResult{}, ErrInvalidCredentials
	}
	if err != nil {
		return LoginResult{}, err
	}
	if admin.Status != "active" {
		return LoginResult{}, ErrAdminDisabled
	}
	if !VerifyPassword(password, admin.PasswordHash) {
		return LoginResult{}, ErrInvalidCredentials
	}

	rawToken, err := generateOpaqueToken()
	if err != nil {
		return LoginResult{}, err
	}
	expiresAt := time.Now().Add(sessionTTL)

	var ipPtr *netip.Addr
	if parsed, err := netip.ParseAddr(strings.TrimSpace(ip)); err == nil {
		ipPtr = &parsed
	}
	ua := pgtype.Text{String: userAgent, Valid: userAgent != ""}

	if err := s.queries.CreateAdminSession(
		ctx, admin.ID, HashToken(rawToken),
		pgtype.Timestamptz{Time: expiresAt, Valid: true},
		ipPtr, ua,
	); err != nil {
		return LoginResult{}, err
	}

	_ = s.queries.TouchAdminLastLogin(ctx, admin.ID)
	return LoginResult{
		Token:     rawToken,
		ExpiresAt: expiresAt,
		Admin:     admin,
	}, nil
}

func (s *Service) Authenticate(ctx context.Context, token string) (db.AdminSessionInfo, error) {
	token = strings.TrimSpace(token)
	// Strictly require admin token prefix so customer Supabase JWTs can NEVER authenticate as admin.
	if !strings.HasPrefix(token, "adm_") {
		return db.AdminSessionInfo{}, ErrSessionInvalid
	}
	info, err := s.queries.GetActiveAdminSessionByHash(ctx, HashToken(token))
	if errors.Is(err, pgx.ErrNoRows) {
		return db.AdminSessionInfo{}, ErrSessionInvalid
	}
	return info, err
}

func (s *Service) Logout(ctx context.Context, token string) error {
	if !strings.HasPrefix(strings.TrimSpace(token), "adm_") {
		return ErrSessionInvalid
	}
	return s.queries.RevokeAdminSessionByHash(ctx, HashToken(strings.TrimSpace(token)))
}

func (s *Service) RequestPasswordReset(ctx context.Context, email string) (string, pgtype.UUID, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	admin, err := s.queries.GetAdminByEmail(ctx, email)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", pgtype.UUID{}, nil
	}
	if err != nil {
		return "", pgtype.UUID{}, err
	}
	code, err := generateResetCode()
	if err != nil {
		return "", pgtype.UUID{}, err
	}
	expires := pgtype.Timestamptz{Time: time.Now().Add(resetCodeTTL), Valid: true}
	if err := s.queries.CreateAdminPasswordReset(ctx, admin.ID, HashToken(code), expires); err != nil {
		return "", pgtype.UUID{}, err
	}
	return code, admin.ID, nil
}

func (s *Service) ResetPassword(ctx context.Context, email, code, newPassword string) (pgtype.UUID, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	admin, err := s.queries.GetAdminByEmail(ctx, email)
	if errors.Is(err, pgx.ErrNoRows) {
		return pgtype.UUID{}, ErrInvalidResetCode
	}
	if err != nil {
		return pgtype.UUID{}, err
	}
	consumed, err := s.queries.ConsumeAdminPasswordReset(ctx, admin.ID, HashToken(strings.TrimSpace(code)))
	if err != nil {
		return pgtype.UUID{}, err
	}
	if !consumed {
		return pgtype.UUID{}, ErrInvalidResetCode
	}
	hash, err := HashPassword(newPassword)
	if err != nil {
		return pgtype.UUID{}, err
	}
	if _, err := s.queries.UpdateAdminPassword(ctx, admin.ID, hash); err != nil {
		return pgtype.UUID{}, err
	}
	_ = s.queries.RevokeAllAdminSessions(ctx, admin.ID)
	return admin.ID, nil
}

func (s *Service) ChangePassword(ctx context.Context, adminID pgtype.UUID, currentPassword, newPassword string) error {
	admin, err := s.queries.GetAdminByID(ctx, adminID)
	if err != nil {
		return err
	}
	if !VerifyPassword(currentPassword, admin.PasswordHash) {
		return ErrInvalidCredentials
	}
	hash, err := HashPassword(newPassword)
	if err != nil {
		return err
	}
	if _, err := s.queries.UpdateAdminPassword(ctx, adminID, hash); err != nil {
		return err
	}
	_ = s.queries.RevokeAllAdminSessions(ctx, adminID)
	return nil
}

// HasRole checks RBAC role hierarchy cleanly.
func HasRole(actual string, allowed ...string) bool {
	if actual == "super_admin" {
		return true
	}
	for _, r := range allowed {
		if actual == r {
			return true
		}
	}
	return false
}
