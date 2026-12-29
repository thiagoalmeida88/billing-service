package payment_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/thiagoalmeida88/billing-service/internal/domain/payment"
)

func TestNewEmail(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		value string
		valid bool
	}{
		{name: "RF-01 accepts a common address", value: "cliente@example.com", valid: true},
		{name: "RF-01 accepts a tag and a subdomain", value: "a.b+oficina@mail.example.com.br", valid: true},
		{name: "RF-01 accepts 254 characters", value: strings.Repeat("a", 60) + "@" + strings.Repeat("b.", 95) + "com", valid: true},
		{name: "RF-01 rejects an empty value", value: ""},
		{name: "RF-01 rejects a value without @", value: "cliente.example.com"},
		{name: "RF-01 rejects a domain without a dot", value: "cliente@localhost"},
		{name: "RF-01 rejects a display name", value: "Cliente <cliente@example.com>"},
		{name: "RF-01 rejects a quoted local part", value: `"a b"@example.com`},
		{name: "RF-01 rejects surrounding spaces", value: " cliente@example.com"},
		{name: "RF-01 rejects a line break", value: "cliente@example.com\nx"},
		{name: "RF-01 rejects two addresses", value: "a@example.com,b@example.com"},
		{name: "RF-01 rejects more than 254 characters", value: strings.Repeat("a", 250) + "@b.com"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			email, err := payment.NewEmail(tc.value)

			if tc.valid {
				require.NoError(t, err)
				assert.Equal(t, tc.value, email.Reveal())
				assert.False(t, email.IsZero())
				return
			}
			require.ErrorIs(t, err, payment.ErrInvalid)
			assert.True(t, email.IsZero())
			assert.Empty(t, email.Reveal())
			if tc.value != "" {
				assert.NotContains(t, err.Error(), tc.value, "RNF-02")
			}
		})
	}
}

func TestEmailIsNeverShownForRNF02(t *testing.T) {
	t.Parallel()

	const address = "segredo@example.com"
	email, err := payment.NewEmail(address)
	require.NoError(t, err)
	type wrapper struct{ email payment.Email }

	shown := map[string]string{
		"RNF-02 String": email.String(),
		"RNF-02 v":      fmt.Sprintf("%v", email),
		"RNF-02 +v":     fmt.Sprintf("%+v", email),
		"RNF-02 #v":     fmt.Sprintf("%#v", email),
		"RNF-02 nested": fmt.Sprintf("%v %+v %#v", wrapper{email}, wrapper{email}, wrapper{email}),
	}
	body, err := json.Marshal(map[string]any{"email": email})
	require.NoError(t, err)
	shown["RNF-02 json"] = string(body)
	var out bytes.Buffer
	slog.New(slog.NewJSONHandler(&out, nil)).Info("x", slog.Any("email", email), slog.Any("nested", wrapper{email}))
	shown["RNF-02 slog"] = out.String()

	for name, text := range shown {
		assert.NotContains(t, text, "segredo", name)
	}
	assert.Contains(t, shown["RNF-02 slog"], "[redacted]")
}
