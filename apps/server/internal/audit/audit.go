// Package audit writes sanitized audit log rows. Detail maps must never
// contain passwords, tokens or secrets — the write path deliberately accepts
// only typed entries with explicit fields.
package audit

import (
	"context"
	"log/slog"
	"time"

	"scenery/server/ent"
	"scenery/server/ent/auditlog"
)

// Action constants (stable identifiers; keep the list curated).
const (
	ActionSetup            = "system.setup"
	ActionLogin            = "auth.login"
	ActionLoginFailed      = "auth.login_failed"
	ActionLogout           = "auth.logout"
	ActionRegister         = "auth.register"
	ActionSSOLogin         = "auth.sso_login"
	ActionSSORegister      = "auth.sso_register"
	ActionTokenCreated     = "token.created"
	ActionTokenRevoked     = "token.revoked"
	ActionImageUpload      = "image.upload"
	ActionImageDedupHit    = "image.upload_dedup"
	ActionImageRejected    = "image.rejected_mime"
	ActionImagePurgeLimit  = "image.rejected_pixels"
	ActionImageQuota       = "image.rejected_quota"
	ActionImageRenamed     = "image.renamed"
	ActionImageTrashed     = "image.trashed"
	ActionImageRestored    = "image.restored"
	ActionImagePurged      = "image.purged"
	ActionAlbumUpdated     = "album.updated"
	ActionAlbumDeleted     = "album.deleted"
	ActionShareUnlocked    = "share.unlocked"
	ActionShareFailed      = "share.unlock_failed"
	ActionPolicyUpdated    = "policy.updated"
	ActionPolicyCreated    = "policy.created"
	ActionPolicyDeleted    = "policy.deleted"
	ActionUserUpdated      = "user.updated"
	ActionGroupCreated     = "group.created"
	ActionGroupUpdated     = "group.updated"
	ActionGroupDeleted     = "group.deleted"
	ActionSettingsUpdated  = "settings.updated"
	ActionSSOConfigUpdated = "sso.config_updated"
	ActionSetupBlocked     = "system.setup_blocked"
)

// ActorAuthType values.
const (
	AuthSession = "session"
	AuthToken   = "api_token"
	AuthAnon    = "anonymous"
)

// Entry is one audit record.
type Entry struct {
	ActorID       string
	ActorAuthType string // session | api_token | anonymous
	Action        string
	TargetType    string
	TargetID      string
	IP            string
	UserAgent     string
	Detail        map[string]any
}

// Write persists the entry. Audit failures are logged but never break the
// request path; a short timeout bounds worst-case latency.
func Write(parent context.Context, client *ent.Client, e Entry) error {
	if e.ActorAuthType == "" {
		e.ActorAuthType = AuthAnon
	}
	ctx, cancel := context.WithTimeout(parent, 2*time.Second)
	defer cancel()

	create := client.AuditLog.Create().
		SetActorAuthType(auditlog.ActorAuthType(e.ActorAuthType)).
		SetAction(e.Action)
	if e.ActorID != "" {
		create = create.SetActorID(e.ActorID)
	}
	if e.TargetType != "" {
		create = create.SetTargetType(e.TargetType)
	}
	if e.TargetID != "" {
		create = create.SetTargetID(e.TargetID)
	}
	if e.IP != "" {
		create = create.SetIPAddress(e.IP)
	}
	if e.UserAgent != "" {
		create = create.SetUserAgent(e.UserAgent)
	}
	if e.Detail != nil {
		create = create.SetDetailJSON(e.Detail)
	}
	_, err := create.Save(ctx)
	if err != nil {
		slog.WarnContext(ctx, "audit write failed", "action", e.Action, "err", err)
	}
	return err
}
