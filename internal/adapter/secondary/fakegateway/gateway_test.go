package fakegateway_test

import (
	"encoding/base64"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/thiagoalmeida88/billing-service/internal/adapter/secondary/fakegateway"
	"github.com/thiagoalmeida88/billing-service/internal/domain/payment"
	"github.com/thiagoalmeida88/billing-service/internal/port"
)

const expiration = 30 * time.Minute

var start = time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)

type fixture struct {
	gateway *fakegateway.Gateway
	now     time.Time
}

func newFixture() *fixture {
	f := &fixture{now: start}
	f.gateway = fakegateway.New(func() time.Time { return f.now }, expiration)

	return f
}

func newCharge(t *testing.T, key, email string) port.NewCharge {
	t.Helper()

	address, err := payment.NewEmail(email)
	require.NoError(t, err)

	return port.NewCharge{Reference: uuid.NewV7().String(), Amount: 25000, Email: address, Key: key}
}

func (f *fixture) created(t *testing.T) (port.NewCharge, payment.Charge) {
	t.Helper()

	in := newCharge(t, "key-1", "pagador@example.com")
	c, err := f.gateway.CreateCharge(t.Context(), in)
	require.NoError(t, err)

	return in, c
}

func TestCreateCharge(t *testing.T) {
	t.Parallel()

	t.Run("RF-08 creates an open charge with a QR and a due date", func(t *testing.T) {
		t.Parallel()

		_, c := newFixture().created(t)

		assert.Equal(t, payment.ChargeWaiting, c.Status)
		assert.Zero(t, c.PaidCents)
		assert.Equal(t, start.Add(expiration), c.ExpiresAt)
		assert.NotEmpty(t, c.QRCode)
		assert.NotEmpty(t, c.TicketURL)
		_, err := base64.StdEncoding.DecodeString(c.QRCodeBase64)
		require.NoError(t, err)
	})

	t.Run("RF-08 RN-02 the same key returns the same charge, even at the same time", func(t *testing.T) {
		t.Parallel()

		f := newFixture()
		in, first := f.created(t)
		var group sync.WaitGroup
		for range 8 {
			group.Go(func() {
				again, err := f.gateway.CreateCharge(t.Context(), in)
				assert.NoError(t, err)
				assert.Equal(t, first, again)
			})
		}
		group.Wait()
	})

	t.Run("RF-08 the same key with other data is a conflict", func(t *testing.T) {
		t.Parallel()

		f := newFixture()
		in, _ := f.created(t)
		in.Email = newCharge(t, "", "outro@example.com").Email

		_, err := f.gateway.CreateCharge(t.Context(), in)

		require.ErrorIs(t, err, port.ErrChargeConflict)
	})
}

func TestFindCharge(t *testing.T) {
	t.Parallel()

	t.Run("RF-08 finds the open charge before a canceled one", func(t *testing.T) {
		t.Parallel()

		f := newFixture()
		in, open := f.created(t)
		in.Key = "key-2"
		canceled, err := f.gateway.CreateCharge(t.Context(), in)
		require.NoError(t, err)
		require.NoError(t, f.gateway.CancelCharge(t.Context(), canceled.ID, "c"))

		got, err := f.gateway.FindCharge(t.Context(), in.Reference, start)

		require.NoError(t, err)
		assert.Equal(t, open.ID, got.ID)
	})

	t.Run("RF-08 finds the newest when none is open", func(t *testing.T) {
		t.Parallel()

		f := newFixture()
		in, c := f.created(t)
		f.now = start.Add(expiration)

		got, err := f.gateway.FindCharge(t.Context(), in.Reference, start)

		require.NoError(t, err)
		assert.Equal(t, c.ID, got.ID)
		assert.Equal(t, payment.ChargeExpired, got.Status)
	})

	t.Run("RF-08 another payment or an older period is not found", func(t *testing.T) {
		t.Parallel()

		f := newFixture()
		in, _ := f.created(t)

		_, err := f.gateway.FindCharge(t.Context(), "other", start)
		require.ErrorIs(t, err, port.ErrChargeNotFound)
		_, err = f.gateway.FindCharge(t.Context(), in.Reference, start.Add(time.Second))
		require.ErrorIs(t, err, port.ErrChargeNotFound)
	})
}

func TestChangeCharge(t *testing.T) {
	t.Parallel()

	t.Run("RF-08 cancels an open charge only once", func(t *testing.T) {
		t.Parallel()

		f := newFixture()
		_, c := f.created(t)

		require.NoError(t, f.gateway.CancelCharge(t.Context(), c.ID, "c"))
		require.ErrorIs(t, f.gateway.CancelCharge(t.Context(), c.ID, "c"), port.ErrChargeConflict)

		got, err := f.gateway.GetCharge(t.Context(), c.ID)
		require.NoError(t, err)
		assert.Equal(t, payment.ChargeCanceled, got.Status)
	})

	t.Run("RF-08 an open charge expires on its own and cannot be canceled", func(t *testing.T) {
		t.Parallel()

		f := newFixture()
		_, c := f.created(t)
		f.now = start.Add(expiration)

		got, err := f.gateway.GetCharge(t.Context(), c.ID)

		require.NoError(t, err)
		assert.Equal(t, payment.ChargeExpired, got.Status)
		require.ErrorIs(t, f.gateway.CancelCharge(t.Context(), c.ID, "c"), port.ErrChargeConflict)
	})

	t.Run("RF-08 does not refund what was not paid", func(t *testing.T) {
		t.Parallel()

		f := newFixture()
		_, c := f.created(t)

		require.ErrorIs(t, f.gateway.RefundCharge(t.Context(), c.ID, "r"), port.ErrChargeConflict)
	})

	t.Run("RF-08 an unknown charge is not found", func(t *testing.T) {
		t.Parallel()

		f := newFixture()

		_, err := f.gateway.GetCharge(t.Context(), "x")
		require.ErrorIs(t, err, port.ErrChargeNotFound)
		require.ErrorIs(t, f.gateway.CancelCharge(t.Context(), "x", "c"), port.ErrChargeNotFound)
		require.ErrorIs(t, f.gateway.RefundCharge(t.Context(), "x", "r"), port.ErrChargeNotFound)
	})
}

func TestSimulate(t *testing.T) {
	t.Parallel()

	for _, status := range []payment.ChargeStatus{payment.ChargePaid, payment.ChargeExpired, payment.ChargeCanceled} {
		t.Run("RF-08 moves the open charge to "+string(status)+", and only once", func(t *testing.T) {
			t.Parallel()

			f := newFixture()
			_, c := f.created(t)

			require.NoError(t, f.gateway.Simulate(c.ID, status))
			require.NoError(t, f.gateway.Simulate(c.ID, payment.ChargePaid))

			got, err := f.gateway.GetCharge(t.Context(), c.ID)
			require.NoError(t, err)
			assert.Equal(t, status, got.Status)
		})
	}

	t.Run("RF-08 an unknown charge", func(t *testing.T) {
		t.Parallel()

		require.ErrorIs(t, newFixture().gateway.Simulate("other", payment.ChargePaid), port.ErrChargeNotFound)
	})
}
