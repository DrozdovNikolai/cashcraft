package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	pb "auth/auth/v1"
	"github.com/golang-jwt/jwt/v5"
	_ "github.com/jackc/pgx/v5/stdlib"
	"golang.org/x/crypto/bcrypt"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
)

type server struct {
	pb.UnimplementedAuthServiceServer
	db     *sql.DB
	secret []byte
	ttl    time.Duration
}

func (s *server) Register(ctx context.Context, req *pb.Credentials) (*emptypb.Empty, error) {
	name := strings.TrimSpace(req.Username)
	if name == "" || len(name) > 100 || len(req.Password) < 8 || len(req.Password) > 72 {
		return nil, status.Error(codes.InvalidArgument, "provide a username (up to 100 bytes) and a password of 8 to 72 bytes")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		return nil, status.Error(codes.Internal, "could not hash password")
	}
	result, err := s.db.ExecContext(ctx, "INSERT INTO users(username,password_hash) VALUES ($1,$2) ON CONFLICT (username) DO NOTHING", name, string(hash))
	if err != nil {
		return nil, status.Error(codes.Internal, "could not register user")
	}
	n, err := result.RowsAffected()
	if err != nil {
		return nil, status.Error(codes.Internal, "could not register user")
	}
	if n == 0 {
		return nil, status.Error(codes.AlreadyExists, "username already registered")
	}
	return &emptypb.Empty{}, nil
}

func (s *server) Login(ctx context.Context, req *pb.Credentials) (*pb.Token, error) {
	var id int64
	var hash string
	err := s.db.QueryRowContext(ctx, "SELECT id, password_hash FROM users WHERE username=$1", strings.TrimSpace(req.Username)).Scan(&id, &hash)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, status.Error(codes.Unauthenticated, "invalid credentials")
	}
	if err != nil {
		return nil, status.Error(codes.Internal, "could not load user")
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(req.Password)) != nil {
		return nil, status.Error(codes.Unauthenticated, "invalid credentials")
	}
	claims := jwt.RegisteredClaims{Subject: strconv.FormatInt(id, 10), Issuer: "cashcraft-auth", ExpiresAt: jwt.NewNumericDate(time.Now().Add(s.ttl))}
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(s.secret)
	if err != nil {
		return nil, status.Error(codes.Internal, "could not sign token")
	}
	return &pb.Token{AccessToken: token}, nil
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	secret := os.Getenv("JWT_SECRET")
	if len(secret) < 32 {
		return errors.New("JWT_SECRET must contain at least 32 bytes")
	}
	ttl := time.Hour
	if value := os.Getenv("JWT_TTL"); value != "" {
		d, err := time.ParseDuration(value)
		if err != nil || d < time.Second {
			return errors.New("JWT_TTL must be a duration of at least one second")
		}
		ttl = d
	}
	db, err := sql.Open("pgx", os.Getenv("DATABASE_URL"))
	if err != nil {
		return err
	}
	defer db.Close()
	startup, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := db.PingContext(startup); err != nil {
		return fmt.Errorf("connect to PostgreSQL: %w", err)
	}
	port := os.Getenv("AUTH_PORT")
	if port == "" {
		port = "50052"
	}
	l, err := net.Listen("tcp", ":"+port)
	if err != nil {
		return err
	}
	srv := grpc.NewServer()
	healthpb.RegisterHealthServer(srv, health.NewServer())
	pb.RegisterAuthServiceServer(srv, &server{db: db, secret: []byte(secret), ttl: ttl})
	go func() { <-ctx.Done(); srv.GracefulStop() }()
	log.Printf("Auth gRPC listening on :%s", port)
	return srv.Serve(l)
}
