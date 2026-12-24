package money_test

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/thiagoalmeida88/billing-service/internal/domain/money"
)

func TestAdd(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		a, b    money.Cents
		want    money.Cents
		wantErr error
	}{
		{name: "RNF-01 adds cents exactly", a: 15000, b: 10000, want: 25000},
		{name: "RNF-01 adds zero", a: 15000, b: 0, want: 15000},
		{name: "RNF-01 adds negative values", a: 100, b: -150, want: -50},
		{name: "RNF-01 reaches the maximum without overflow", a: math.MaxInt64 - 1, b: 1, want: math.MaxInt64},
		{name: "RNF-01 rejects positive overflow", a: math.MaxInt64, b: 1, wantErr: money.ErrOverflow},
		{name: "RNF-01 rejects negative overflow", a: math.MinInt64, b: -1, wantErr: money.ErrOverflow},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := tc.a.Add(tc.b)

			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				assert.Zero(t, got)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestMul(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		c        money.Cents
		quantity int64
		want     money.Cents
		wantErr  error
	}{
		{name: "RN-04 multiplies by the quantity", c: 5000, quantity: 2, want: 10000},
		{name: "RN-04 zero price gives zero", c: 0, quantity: 3, want: 0},
		{name: "RN-04 zero quantity gives zero", c: 5000, quantity: 0, want: 0},
		{name: "RNF-01 multiplies negative values", c: -5000, quantity: 2, want: -10000},
		{name: "RNF-01 reaches the maximum without overflow", c: math.MaxInt64, quantity: 1, want: math.MaxInt64},
		{name: "RNF-01 rejects overflow", c: math.MaxInt64/2 + 1, quantity: 2, wantErr: money.ErrOverflow},
		{name: "RNF-01 rejects MinInt64 times -1", c: math.MinInt64, quantity: -1, wantErr: money.ErrOverflow},
		{name: "RNF-01 rejects -1 times MinInt64", c: -1, quantity: math.MinInt64, wantErr: money.ErrOverflow},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := tc.c.Mul(tc.quantity)

			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				assert.Zero(t, got)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestInt64(t *testing.T) {
	t.Parallel()

	assert.Equal(t, int64(25000), money.Cents(25000).Int64())
}
