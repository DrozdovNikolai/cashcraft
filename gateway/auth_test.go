package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"google.golang.org/grpc/metadata"
)

func TestRequireToken(t *testing.T) {
	key := []byte("test-secret-used-only-in-this-test")
	for _, tt := range []struct {
		name   string
		expiry time.Time
		key    []byte
		want   int
	}{
		{"valid", time.Now().Add(time.Hour), key, 200},
		{"expired", time.Now().Add(-time.Hour), key, 401},
		{"wrong signature", time.Now().Add(time.Hour), []byte("another test key"), 401},
		{"missing", time.Time{}, nil, 401},
	} {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest("GET", "/api/budgets", nil)
			if tt.key != nil {
				token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.RegisteredClaims{Subject: "7", Issuer: "cashcraft-auth", ExpiresAt: jwt.NewNumericDate(tt.expiry)}).SignedString(tt.key)
				if err != nil {
					t.Fatal(err)
				}
				req.Header.Set("Authorization", "Bearer "+token)
			}
			w := httptest.NewRecorder()
			requireToken(key, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				md, _ := metadata.FromOutgoingContext(r.Context())
				if values := md.Get("user-id"); len(values) != 1 || values[0] != "7" {
					t.Fatal("missing verified subject")
				}
			})).ServeHTTP(w, req)
			if w.Code != tt.want {
				t.Fatalf("got %d, want %d", w.Code, tt.want)
			}
		})
	}
}
