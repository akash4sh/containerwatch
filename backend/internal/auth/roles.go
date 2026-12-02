package auth

import "context"

type principalKey struct{}

func WithUser(ctx context.Context, user User) context.Context {
	return context.WithValue(ctx, principalKey{}, user)
}

func CurrentUser(ctx context.Context) (User, bool) {
	user, ok := ctx.Value(principalKey{}).(User)
	return user, ok
}
