package auth

import (
	"context"
	"sync/atomic"

	"scenery/server/ent"
	"scenery/server/ent/user"
)

// SetupGuard implements the one-time initialization lock: while no admin
// account exists the only writable endpoint is POST /system/setup. The
// completed state is cached (setup is irreversible by design).
type SetupGuard struct {
	client    *ent.Client
	completed atomic.Bool
}

func NewSetupGuard(client *ent.Client) *SetupGuard {
	return &SetupGuard{client: client}
}

// Required reports whether the first-run setup wizard must run.
func (g *SetupGuard) Required(ctx context.Context) (bool, error) {
	if g.completed.Load() {
		return false, nil
	}
	n, err := g.client.User.Query().Where(user.RoleEQ("admin")).Count(ctx)
	if err != nil {
		return false, err
	}
	if n > 0 {
		g.completed.Store(true)
		return false, nil
	}
	return true, nil
}

// MarkCompleted locks the setup wizard permanently.
func (g *SetupGuard) MarkCompleted() {
	g.completed.Store(true)
}
