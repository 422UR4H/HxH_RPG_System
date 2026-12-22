package auth

import (
	"errors"
	"os"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

const devSecret = "your_secret_key"

// UsingDevSecret reports whether JWT_SECRET is unset, i.e. the insecure
// development key is in use.
func UsingDevSecret() bool {
	return os.Getenv("JWT_SECRET") == ""
}

// jwtKey reads JWT_SECRET at call time (not init time) because godotenv.Load
// runs inside main, after package initialization.
func jwtKey() []byte {
	if secret := os.Getenv("JWT_SECRET"); secret != "" {
		return []byte(secret)
	}
	return []byte(devSecret)
}

// TokenTTL é quanto um login vale. Uma semana: com 24 h o mestre e os jogadores
// relogavam quase todo dia de sessão (pedido do dono do produto, 2026-11-13).
const TokenTTL = 7 * 24 * time.Hour

type Claims struct {
	UserID   uuid.UUID        `json:"user_id"`
	AuthTime *jwt.NumericDate `json:"auth_time,omitempty"`
	jwt.RegisteredClaims
}

func GenerateToken(userID uuid.UUID) (string, error) {
	now := time.Now()
	return sign(userID, now, now.Add(TokenTTL))
}

func sign(userID uuid.UUID, origin, expirationTime time.Time) (string, error) {
	claims := &Claims{
		UserID:   userID,
		AuthTime: jwt.NewNumericDate(origin),
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(expirationTime),
		},
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString(jwtKey())
}

func ValidateToken(tokenStr string) (*Claims, error) {
	claims := &Claims{}
	token, err := jwt.ParseWithClaims(tokenStr, claims, func(token *jwt.Token) (any, error) {
		if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, errors.New("unexpected signing method")
		}
		return jwtKey(), nil
	})
	if err != nil || !token.Valid {
		return nil, err
	}
	return claims, nil
}

var (
	ErrLoginRequired  = errors.New("match window exceeds login lifetime")
	ErrExpiredSession = errors.New("session expired")
)

// MatchWindow consumes verified claims. An empty replacement keeps the original JWT.
// JWT dates use whole seconds, so a concurrent retry in the same second signs the same token.
func MatchWindow(c *Claims, now time.Time) (end time.Time, replacement string, err error) {
	now = now.UTC().Truncate(time.Second)
	if c.ExpiresAt == nil || !now.Before(c.ExpiresAt.Time) {
		return time.Time{}, "", ErrExpiredSession
	}
	origin := c.AuthTime
	if origin == nil {
		// Tokens predating auth_time were issued only at login with a fixed seven-day TTL.
		origin = jwt.NewNumericDate(c.ExpiresAt.Add(-TokenTTL))
	}
	end = now.Add(48 * time.Hour)
	if end.After(origin.Add(9 * 24 * time.Hour)) {
		return time.Time{}, "", ErrLoginRequired
	}
	if !end.After(c.ExpiresAt.Time) {
		return end, "", nil
	}
	replacement, err = sign(c.UserID, origin.Time, end)
	return end, replacement, err
}
