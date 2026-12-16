package service_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/thiagoalmeida88/billing-service/internal/port"
	"github.com/thiagoalmeida88/billing-service/internal/service"
)

type fakeHealthProbe struct {
	name  string
	check func(ctx context.Context) error
}

func (p fakeHealthProbe) Name() string                    { return p.name }
func (p fakeHealthProbe) Check(ctx context.Context) error { return p.check(ctx) }

func TestReadinessReady(t *testing.T) {
	t.Parallel()

	errDown := errors.New("connection refused")
	up := func(context.Context) error { return nil }
	down := func(context.Context) error { return errDown }
	stuck := func(ctx context.Context) error {
		<-ctx.Done()
		return ctx.Err()
	}

	tests := []struct {
		name    string
		probes  []port.HealthProbe
		wantErr error
		wantMsg string
	}{
		{name: "RF-02 ready without probes"},
		{name: "RF-02 ready when every probe answers", probes: []port.HealthProbe{fakeHealthProbe{"postgres", up}, fakeHealthProbe{"queue", up}}},
		{name: "RF-02 not ready when a probe fails", probes: []port.HealthProbe{fakeHealthProbe{"postgres", down}}, wantErr: errDown, wantMsg: "postgres: connection refused"},
		{name: "RF-02 not ready when a probe takes too long", probes: []port.HealthProbe{fakeHealthProbe{"postgres", stuck}}, wantErr: context.DeadlineExceeded, wantMsg: "postgres: context deadline exceeded"},
		{
			name:    "RF-02 reports every probe that fails",
			probes:  []port.HealthProbe{fakeHealthProbe{"postgres", down}, fakeHealthProbe{"cache", up}, fakeHealthProbe{"queue", down}},
			wantErr: errDown,
			wantMsg: "postgres: connection refused\nqueue: connection refused",
		},
		{
			name:    "RF-02 a stuck probe does not use up the time of the next one",
			probes:  []port.HealthProbe{fakeHealthProbe{"postgres", stuck}, fakeHealthProbe{"queue", func(ctx context.Context) error { return ctx.Err() }}},
			wantErr: context.DeadlineExceeded,
			wantMsg: "postgres: context deadline exceeded",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			err := service.NewReadiness(20*time.Millisecond, tc.probes...).Ready(t.Context())

			if tc.wantErr == nil {
				require.NoError(t, err)
				return
			}
			require.ErrorIs(t, err, tc.wantErr)
			assert.EqualError(t, err, tc.wantMsg)

			var probeErr *port.ProbeError
			require.ErrorAs(t, err, &probeErr)
			assert.Equal(t, "postgres", probeErr.Probe)
		})
	}
}
