package auth_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"example.com/order-service/internal/auth"
	"example.com/order-service/internal/db/testdb"
	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testSecret = "unit-test-secret-with-32-characters"

func newTokens(t *testing.T, secret string, ttl time.Duration) *auth.TokenManager {
	t.Helper()
	tokens, err := auth.NewTokenManager(secret, ttl)
	require.NoError(t, err)
	return tokens
}

func TestTokenManagerRejectsShortSecret(t *testing.T) {
	_, err := auth.NewTokenManager("short", time.Hour)
	require.ErrorContains(t, err, "JWT_SECRET")
}

func TestTokenManagerVerify(t *testing.T) {
	tokens := newTokens(t, testSecret, time.Hour)
	issue := func(manager *auth.TokenManager) string {
		token, err := manager.Issue(42)
		require.NoError(t, err)
		return token
	}
	sign := func(method jwt.SigningMethod, key any, claims jwt.RegisteredClaims) string {
		token, err := jwt.NewWithClaims(method, claims).SignedString(key)
		require.NoError(t, err)
		return token
	}
	expires := jwt.NewNumericDate(time.Now().Add(time.Hour))
	valid := issue(tokens)

	tests := []struct {
		name    string
		token   string
		wantErr bool
	}{
		{"valid", valid, false},
		{"empty", "", true},
		{"changed signature", valid[:len(valid)-4] + "AAAA", true},
		{"other secret", issue(newTokens(t, strings.Repeat("x", 32), time.Hour)), true},
		{"expired", issue(newTokens(t, testSecret, -time.Minute)), true},
		{"algorithm none", sign(jwt.SigningMethodNone, jwt.UnsafeAllowNoneSignatureType,
			jwt.RegisteredClaims{Issuer: "order-service-gateway", Subject: "42", ExpiresAt: expires}), true},
		{"other issuer", sign(jwt.SigningMethodHS256, []byte(testSecret),
			jwt.RegisteredClaims{Issuer: "other", Subject: "42", ExpiresAt: expires}), true},
		{"no expiration", sign(jwt.SigningMethodHS256, []byte(testSecret),
			jwt.RegisteredClaims{Issuer: "order-service-gateway", Subject: "42"}), true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			userID, err := tokens.Verify(tc.token)
			if tc.wantErr {
				require.ErrorIs(t, err, auth.ErrInvalidToken)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, int64(42), userID)
		})
	}
}

func TestServiceOnPostgres(t *testing.T) {
	pool := testdb.Connect(t, "gateway")
	tokens := newTokens(t, testSecret, time.Hour)
	svc := auth.NewService(auth.NewPostgresRepository(pool), tokens)
	ctx := context.Background()

	user, err := svc.Register(ctx, "alice", "correct-horse")
	require.NoError(t, err)

	_, err = svc.Register(ctx, "alice", "another-password")
	require.ErrorIs(t, err, auth.ErrUsernameTaken)

	token, err := svc.Login(ctx, "alice", "correct-horse")
	require.NoError(t, err)
	userID, err := tokens.Verify(token)
	require.NoError(t, err)
	assert.Equal(t, user.ID, userID)

	for _, credentials := range [][2]string{{"alice", "wrong-password"}, {"nobody", "correct-horse"}, {"Not Valid", "correct-horse"}} {
		_, err = svc.Login(ctx, credentials[0], credentials[1])
		require.ErrorIs(t, err, auth.ErrInvalidCredentials)
	}

	var stored string
	require.NoError(t, pool.QueryRow(ctx, `SELECT password_hash FROM users WHERE id = $1`, user.ID).Scan(&stored))
	assert.NotContains(t, stored, "correct-horse")
}
