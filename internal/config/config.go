package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"time"
)

type Env struct {
	errs []error
}

func (e *Env) Required(key string) string {
	value := os.Getenv(key)
	if value == "" {
		e.errs = append(e.errs, fmt.Errorf("environment variable %s is required", key))
	}
	return value
}

func (e *Env) String(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func (e *Env) PositiveInt32(key string, fallback int32) int32 {
	raw := os.Getenv(key)
	if raw == "" {
		return fallback
	}
	value, err := strconv.ParseInt(raw, 10, 32)
	if err != nil || value <= 0 {
		e.errs = append(e.errs, fmt.Errorf("environment variable %s must be a positive integer, got %q", key, raw))
		return fallback
	}
	return int32(value)
}

func (e *Env) PositiveDuration(key string, fallback time.Duration) time.Duration {
	raw := os.Getenv(key)
	if raw == "" {
		return fallback
	}
	value, err := time.ParseDuration(raw)
	if err != nil || value <= 0 {
		e.errs = append(e.errs, fmt.Errorf("environment variable %s must be a positive duration such as 5s, got %q", key, raw))
		return fallback
	}
	return value
}

func (e *Env) Err() error {
	return errors.Join(e.errs...)
}
