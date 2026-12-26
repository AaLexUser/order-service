package requestid

import (
	"context"

	"github.com/google/uuid"
)

const maxLength = 64

type contextKey struct{}

func With(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, contextKey{}, id)
}

func From(ctx context.Context) string {
	id, _ := ctx.Value(contextKey{}).(string)
	return id
}

func AcceptOrGenerate(received string) string {
	if received == "" || len(received) > maxLength {
		return uuid.NewString()
	}
	for _, char := range received {
		if char <= ' ' || char > '~' {
			return uuid.NewString()
		}
	}
	return received
}
