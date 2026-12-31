package auth

import (
	"context"
	"errors"
	"fmt"

	"scenery/server/ent"
	"scenery/server/ent/user"
)

// CreateUser validates input and creates a user with an Argon2id hash.
// Email is normalized to lowercase.
func CreateUser(ctx context.Context, client *ent.Client, username, email, password, role string) (*ent.User, error) {
	if err := ValidateUsername(username); err != nil {
		return nil, err
	}
	email, err := ValidateEmail(email)
	if err != nil {
		return nil, err
	}
	if err := ValidatePassword(password); err != nil {
		return nil, err
	}
	if role != "admin" && role != "member" {
		return nil, fmt.Errorf("invalid role")
	}
	hash, err := HashPassword(password)
	if err != nil {
		return nil, err
	}
	u, err := client.User.Create().
		SetEmail(email).
		SetUsername(username).
		SetPasswordHash(hash).
		SetRole(user.Role(role)).
		Save(ctx)
	if ent.IsConstraintError(err) {
		return nil, errors.New("用户名或邮箱已被注册")
	}
	return u, err
}
