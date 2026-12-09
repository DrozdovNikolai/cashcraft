package main

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	pb "gateway/auth/v1"
	"github.com/golang-jwt/jwt/v5"
	"google.golang.org/grpc/metadata"
)

func requireToken(secret []byte, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		scheme, raw, ok := strings.Cut(r.Header.Get("Authorization"), " ")
		claims := &jwt.RegisteredClaims{}
		if ok && strings.EqualFold(scheme, "Bearer") {
			_, err := jwt.ParseWithClaims(raw, claims, func(*jwt.Token) (any, error) { return secret, nil },
				jwt.WithValidMethods([]string{"HS256"}), jwt.WithIssuer("cashcraft-auth"), jwt.WithExpirationRequired())
			id, idErr := strconv.ParseInt(claims.Subject, 10, 64)
			if err == nil && idErr == nil && id > 0 {
				ctx := metadata.AppendToOutgoingContext(r.Context(), "user-id", strconv.FormatInt(id, 10))
				next.ServeHTTP(w, r.WithContext(ctx))
				return
			}
		}
		w.Header().Set("WWW-Authenticate", "Bearer")
		writeJSON(w, r, http.StatusUnauthorized, map[string]string{"error": "missing, invalid or expired token"})
	})
}

func credentialsHandler(client pb.AuthServiceClient, register bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req pb.Credentials
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&req); err != nil {
			writeJSON(w, r, http.StatusBadRequest, map[string]string{"error": "invalid credentials body"})
			return
		}
		if register {
			if _, err := client.Register(r.Context(), &req); err != nil {
				writeRPCError(w, r, err)
				return
			}
			writeJSON(w, r, http.StatusCreated, map[string]string{"status": "registered"})
			return
		}
		token, err := client.Login(r.Context(), &req)
		if err != nil {
			writeRPCError(w, r, err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, r, http.StatusOK, map[string]string{"access_token": token.AccessToken})
	}
}
