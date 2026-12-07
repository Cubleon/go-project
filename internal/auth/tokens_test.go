package auth_test

import (
	"strings"
	"testing"
	"time"

	"example.com/order-service/internal/auth"
	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/require"
)

func TestTokens(t *testing.T) {
	secret := strings.Repeat("a", 32)
	admin := auth.Credentials{Username: "admin", Password: "admin-test"}
	reader := auth.Credentials{Username: "reader", Password: "reader-test"}
	tokens, err := auth.NewTokens(secret, admin, reader)
	require.NoError(t, err)
	for _, test := range []struct {
		credentials auth.Credentials
		role        auth.Role
	}{
		{admin, auth.RoleAdmin},
		{reader, auth.RoleReader},
	} {
		token, err := tokens.Issue(test.credentials.Username, test.credentials.Password)
		require.NoError(t, err)
		role, err := tokens.Verify(token)
		require.NoError(t, err)
		require.Equal(t, test.role, role)
	}
	_, err = tokens.Issue(admin.Username, reader.Password)
	require.ErrorIs(t, err, auth.ErrInvalidCredentials)

	expiration := time.Now().Add(time.Hour).Unix()
	for _, test := range []struct {
		name   string
		method jwt.SigningMethod
		key    string
		exp    int64
		role   auth.Role
	}{
		{"expired", jwt.SigningMethodHS256, secret, time.Now().Add(-time.Hour).Unix(), auth.RoleReader},
		{"missing expiration", jwt.SigningMethodHS256, secret, 0, auth.RoleReader},
		{"wrong signature", jwt.SigningMethodHS256, strings.Repeat("b", 32), expiration, auth.RoleReader},
		{"wrong algorithm", jwt.SigningMethodHS384, secret, expiration, auth.RoleReader},
		{"wrong role for subject", jwt.SigningMethodHS256, secret, expiration, auth.RoleAdmin},
	} {
		t.Run(test.name, func(t *testing.T) {
			claims := jwt.MapClaims{"iss": "order-api", "aud": "orders", "sub": reader.Username, "role": test.role}
			if test.exp != 0 {
				claims["exp"] = test.exp
			}
			value, err := jwt.NewWithClaims(test.method, claims).SignedString([]byte(test.key))
			require.NoError(t, err)
			_, err = tokens.Verify(value)
			require.ErrorIs(t, err, auth.ErrInvalidToken)
		})
	}
}
