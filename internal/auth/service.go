package auth

import (
	"context"
	"errors"
	"fmt"
	"regexp"

	"golang.org/x/crypto/bcrypt"
)

var (
	ErrInvalidUsername    = errors.New("username must contain 3 to 32 lowercase latin letters, digits or underscores")
	ErrInvalidPassword    = errors.New("password must contain 8 to 72 bytes")
	ErrUsernameTaken      = errors.New("username is already taken")
	ErrInvalidCredentials = errors.New("invalid username or password")
	ErrUserNotFound       = errors.New("user not found")
)

var usernamePattern = regexp.MustCompile(`^[a-z0-9_]{3,32}$`)

type User struct {
	ID           int64
	Username     string
	PasswordHash string
}

type Repository interface {
	Create(ctx context.Context, username, passwordHash string) (User, error)
	FindByUsername(ctx context.Context, username string) (User, error)
}

type Service struct {
	repository Repository
	tokens     *TokenManager
}

func NewService(repository Repository, tokens *TokenManager) *Service {
	return &Service{repository: repository, tokens: tokens}
}

func (s *Service) Register(ctx context.Context, username, password string) (User, error) {
	if !usernamePattern.MatchString(username) {
		return User{}, ErrInvalidUsername
	}
	// bcrypt does not accept more than 72 bytes.
	if len(password) < 8 || len(password) > 72 {
		return User{}, ErrInvalidPassword
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return User{}, fmt.Errorf("hash password: %w", err)
	}
	return s.repository.Create(ctx, username, string(hash))
}

func (s *Service) Login(ctx context.Context, username, password string) (string, error) {
	if !usernamePattern.MatchString(username) {
		return "", ErrInvalidCredentials
	}
	user, err := s.repository.FindByUsername(ctx, username)
	if errors.Is(err, ErrUserNotFound) {
		return "", ErrInvalidCredentials
	}
	if err != nil {
		return "", err
	}
	if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(password)); err != nil {
		return "", ErrInvalidCredentials
	}
	return s.tokens.Issue(user.ID)
}
