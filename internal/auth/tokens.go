package auth

import (
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

type Role string

const (
	RoleAdmin  Role = "admin"
	RoleReader Role = "reader"

	TokenLifetime = 15 * time.Minute
	issuer        = "order-api"
	audience      = "orders"
)

var (
	ErrInvalidCredentials = errors.New("invalid credentials")
	ErrInvalidToken       = errors.New("invalid or expired access token")
)

type Credentials struct {
	Username string
	Password string
}

type account struct {
	username       string
	usernameDigest [sha256.Size]byte
	passwordDigest [sha256.Size]byte
	role           Role
}

type Tokens struct {
	key      []byte
	accounts [2]account
}

type claims struct {
	jwt.RegisteredClaims
	Role Role `json:"role"`
}

func NewTokens(secret string, admin, reader Credentials) (*Tokens, error) {
	if len(secret) < sha256.Size {
		return nil, errors.New("JWT_SECRET must be at least 32 bytes")
	}
	if !validCredentials(admin) || !validCredentials(reader) {
		return nil, errors.New("admin and reader require a username without colons and a password")
	}
	if admin.Username == reader.Username {
		return nil, errors.New("admin and reader usernames must differ")
	}
	return &Tokens{key: []byte(secret), accounts: [2]account{newAccount(admin, RoleAdmin), newAccount(reader, RoleReader)}}, nil
}

func validCredentials(value Credentials) bool {
	return strings.TrimSpace(value.Username) != "" && !strings.ContainsRune(value.Username, ':') && value.Password != ""
}

func newAccount(value Credentials, role Role) account {
	return account{
		username:       value.Username,
		usernameDigest: sha256.Sum256([]byte(value.Username)),
		passwordDigest: sha256.Sum256([]byte(value.Password)),
		role:           role,
	}
}

func (t *Tokens) Issue(username, password string) (string, error) {
	usernameDigest := sha256.Sum256([]byte(username))
	passwordDigest := sha256.Sum256([]byte(password))
	for _, user := range t.accounts {
		matchesName := subtle.ConstantTimeCompare(usernameDigest[:], user.usernameDigest[:])
		matchesPassword := subtle.ConstantTimeCompare(passwordDigest[:], user.passwordDigest[:])
		if matchesName&matchesPassword != 1 {
			continue
		}
		now := time.Now()
		return jwt.NewWithClaims(jwt.SigningMethodHS256, claims{
			RegisteredClaims: jwt.RegisteredClaims{
				Issuer:    issuer,
				Audience:  jwt.ClaimStrings{audience},
				Subject:   user.username,
				IssuedAt:  jwt.NewNumericDate(now),
				ExpiresAt: jwt.NewNumericDate(now.Add(TokenLifetime)),
			},
			Role: user.role,
		}).SignedString(t.key)
	}
	return "", ErrInvalidCredentials
}

func (t *Tokens) Verify(raw string) (Role, error) {
	var value claims
	_, err := jwt.ParseWithClaims(raw, &value, func(*jwt.Token) (any, error) { return t.key, nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithIssuer(issuer), jwt.WithAudience(audience), jwt.WithExpirationRequired(),
	)
	if err == nil {
		for _, user := range t.accounts {
			if value.Subject == user.username && value.Role == user.role {
				return user.role, nil
			}
		}
	}
	return "", ErrInvalidToken
}
