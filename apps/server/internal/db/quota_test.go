package db

import (
	"context"
	"testing"

	"scenery/server/ent"
	"scenery/server/ent/user"
)

func TestChargeQuotaLimitedAtomic(t *testing.T) {
	d := openTest(t)
	ctx := context.Background()
	u, err := d.User.Create().
		SetEmail("limit@example.com").SetUsername("limit").SetPasswordHash("x").
		SetQuotaBytes(100).Save(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var ok bool
	if err := RunTx(ctx, d.Client, func(tx *ent.Tx) error {
		var err error
		ok, err = ChargeQuotaLimited(ctx, tx, u.ID, 60)
		return err
	}); err != nil || !ok {
		t.Fatalf("first charge ok=%v err=%v", ok, err)
	}
	err = RunTx(ctx, d.Client, func(tx *ent.Tx) error {
		var err error
		ok, err = ChargeQuotaLimited(ctx, tx, u.ID, 50)
		return err
	})
	if err != nil || ok {
		t.Fatalf("over-quota charge ok=%v err=%v, want false nil", ok, err)
	}
	after, err := d.User.Query().Where(user.ID(u.ID)).Only(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if after.UsedBytes != 60 {
		t.Fatalf("used_bytes=%d want 60", after.UsedBytes)
	}
	// Unlimited quota (-1) always succeeds.
	if _, err := d.User.UpdateOneID(u.ID).SetQuotaBytes(-1).Save(ctx); err != nil {
		t.Fatal(err)
	}
	err = RunTx(ctx, d.Client, func(tx *ent.Tx) error {
		var err error
		ok, err = ChargeQuotaLimited(ctx, tx, u.ID, 1000)
		return err
	})
	if err != nil || !ok {
		t.Fatalf("unlimited charge ok=%v err=%v", ok, err)
	}
}
