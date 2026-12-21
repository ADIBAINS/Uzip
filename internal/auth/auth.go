package auth

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/adilbains/uzip/internal/httpx"
	"github.com/adilbains/uzip/internal/model"
)

type contextKey string

const principalKey contextKey = "principal"

const (
	APIKeyPrefix = "uz_live_"
	APIKeyBytes  = 32
)

type Verifier struct {
	Issuer       string
	Audience     string
	DevMode      bool
	LookupAPIKey func(context.Context, []byte) (model.Principal, error)
	client       *http.Client
	mu           sync.RWMutex
	keys         map[string]*rsa.PublicKey
}

func NewVerifier(issuer, audience string, dev bool) *Verifier {
	return &Verifier{Issuer: strings.TrimRight(issuer, "/"), Audience: audience, DevMode: dev, client: &http.Client{Timeout: 5 * time.Second}, keys: map[string]*rsa.PublicKey{}}
}

func (v *Verifier) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var principal model.Principal
		var err error
		token := r.Header.Get("Authorization")
		scheme, value, hasScheme := strings.Cut(token, " ")
		bearer := hasScheme && strings.EqualFold(scheme, "Bearer")
		if bearer {
			token = value
		}
		encoded, isAPIKey := strings.CutPrefix(token, APIKeyPrefix)
		if bearer && isAPIKey && v.LookupAPIKey != nil {
			if len(encoded) != base64.RawURLEncoding.EncodedLen(APIKeyBytes) {
				httpx.Error(w, http.StatusUnauthorized, "unauthorized", "invalid API key")
				return
			}
			if _, decodeErr := base64.RawURLEncoding.Strict().DecodeString(encoded); decodeErr == nil {
				digest := sha256.Sum256([]byte(token))
				principal, err = v.LookupAPIKey(r.Context(), digest[:])
				if err != nil {
					httpx.Error(w, http.StatusServiceUnavailable, "authentication_unavailable", "could not verify API key")
					return
				}
			}
		} else if v.DevMode && r.Header.Get("X-User-ID") != "" {
			principal = model.Principal{
				UserID: r.Header.Get("X-User-ID"), TenantID: r.Header.Get("X-Tenant-ID"),
				Role: defaultString(r.Header.Get("X-Role"), "owner"), Email: r.Header.Get("X-Email"),
			}
		} else {
			principal, err = v.verify(r.Context(), token)
		}
		if err != nil || (principal.UserID == "" && principal.APIKeyID == "") || principal.TenantID == "" {
			httpx.Error(w, http.StatusUnauthorized, "unauthorized", "valid authentication and tenant context are required")
			return
		}
		authenticated := r.WithContext(context.WithValue(r.Context(), principalKey, principal))
		next.ServeHTTP(w, authenticated)
		r.Pattern = authenticated.Pattern
	})
}

func Principal(ctx context.Context) (model.Principal, bool) {
	p, ok := ctx.Value(principalKey).(model.Principal)
	return p, ok
}

func RateLimit(mux *http.ServeMux, limit func(context.Context, string, int, time.Duration) (time.Duration, error)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, _ := Principal(r.Context())
		handler, pattern := mux.Handler(r)
		if pattern == "" {
			handler.ServeHTTP(w, r)
			return
		}
		r.Pattern = pattern
		key := "user:" + p.TenantID + ":" + p.UserID + ":" + pattern
		if p.APIKeyID != "" {
			key = "api-key:" + p.TenantID + ":" + p.APIKeyID + ":" + pattern
		}
		if delay, err := limit(r.Context(), key, 300, time.Minute); err == nil && httpx.RateLimited(w, delay) {
			return
		}
		mux.ServeHTTP(w, r)
	})
}

func RequireUser(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p, _ := Principal(r.Context())
		if p.UserID == "" {
			httpx.Error(w, http.StatusForbidden, "forbidden", "a user session is required")
			return
		}
		next(w, r)
	}
}

func RequireRole(roles ...string) func(http.Handler) http.Handler {
	allowed := map[string]bool{}
	for _, role := range roles {
		allowed[role] = true
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p, ok := Principal(r.Context())
			if !ok || !allowed[p.Role] {
				httpx.Error(w, http.StatusForbidden, "forbidden", "insufficient role")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

type jwtHeader struct {
	Algorithm string `json:"alg"`
	KeyID     string `json:"kid"`
}
type jwtClaims struct {
	Subject       string `json:"sub"`
	Issuer        string `json:"iss"`
	Audience      any    `json:"aud"`
	ClientID      string `json:"client_id"`
	Expires       int64  `json:"exp"`
	Email         string `json:"email"`
	EmailVerified bool   `json:"email_verified"`
	TenantID      string `json:"custom:tenant_id"`
	Role          string `json:"custom:role"`
	TokenUse      string `json:"token_use"`
}

func (v *Verifier) verify(ctx context.Context, token string) (model.Principal, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return model.Principal{}, errors.New("invalid token")
	}
	var header jwtHeader
	var claims jwtClaims
	if err := decodePart(parts[0], &header); err != nil {
		return model.Principal{}, err
	}
	if err := decodePart(parts[1], &claims); err != nil {
		return model.Principal{}, err
	}
	if header.Algorithm != "RS256" || claims.TokenUse != "id" || claims.Issuer != v.Issuer || claims.Expires <= time.Now().Unix() || !audienceMatches(claims.Audience, claims.ClientID, v.Audience) {
		return model.Principal{}, errors.New("invalid claims")
	}
	key, err := v.key(ctx, header.KeyID)
	if err != nil {
		return model.Principal{}, err
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return model.Principal{}, err
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(key, crypto.SHA256, digest[:], signature); err != nil {
		return model.Principal{}, err
	}
	return model.Principal{UserID: claims.Subject, TenantID: claims.TenantID, Role: defaultString(claims.Role, "member"), Email: claims.Email, EmailVerified: claims.EmailVerified}, nil
}

func (v *Verifier) key(ctx context.Context, kid string) (*rsa.PublicKey, error) {
	v.mu.RLock()
	key := v.keys[kid]
	v.mu.RUnlock()
	if key != nil {
		return key, nil
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, v.Issuer+"/.well-known/jwks.json", nil)
	response, err := v.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("jwks returned %s", response.Status)
	}
	var raw struct {
		Keys []map[string]string `json:"keys"`
	}
	if err := json.NewDecoder(response.Body).Decode(&raw); err != nil {
		return nil, err
	}
	parsed := map[string]*rsa.PublicKey{}
	for _, item := range raw.Keys {
		nBytes, err := base64.RawURLEncoding.DecodeString(item["n"])
		if err != nil {
			continue
		}
		eBytes, err := base64.RawURLEncoding.DecodeString(item["e"])
		if err != nil {
			continue
		}
		var exponent int
		for _, b := range eBytes {
			exponent = exponent<<8 + int(b)
		}
		parsed[item["kid"]] = &rsa.PublicKey{N: new(big.Int).SetBytes(nBytes), E: exponent}
	}
	v.mu.Lock()
	v.keys = parsed
	key = parsed[kid]
	v.mu.Unlock()
	if key == nil {
		return nil, errors.New("signing key not found")
	}
	return key, nil
}

func decodePart(value string, dst any) error {
	data, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, dst)
}

func audienceMatches(aud any, clientID, expected string) bool {
	if clientID == expected {
		return true
	}
	switch value := aud.(type) {
	case string:
		return value == expected
	case []any:
		for _, item := range value {
			if text, ok := item.(string); ok && text == expected {
				return true
			}
		}
	}
	return false
}

func defaultString(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}
