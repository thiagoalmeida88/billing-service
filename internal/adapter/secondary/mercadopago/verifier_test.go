package mercadopago_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/thiagoalmeida88/billing-service/internal/adapter/secondary/mercadopago"
)

var webhookKey = strings.Repeat("w", 32)

// knownHash foi calculado fora do Go, com: printf 'id:1;request-id:r;ts:1;' | openssl dgst -sha256 -hmac secret
const knownHash = "79b0d5034bd3bdec1c21965565eea7e3a20b4ac0534d0af25d725e9650791c42"

// sign monta a assinatura como a documentação do Mercado Pago descreve.
func sign(key, manifest string) string {
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte(manifest))

	return "ts=1735041600,v1=" + hex.EncodeToString(mac.Sum(nil))
}

func TestVerifier(t *testing.T) {
	t.Parallel()

	const id, requestID = "ORD01ABC", "req-1"
	valid := sign(webhookKey, "id:ORD01ABC;request-id:req-1;ts:1735041600;")

	for name, tc := range map[string]struct {
		key, signature, requestID, dataID string
		wantErr                           bool
	}{
		"RF-03 the ID as it came":           {key: webhookKey, signature: valid, requestID: requestID, dataID: id},
		"RF-03 the ID in lowercase":         {key: webhookKey, signature: sign(webhookKey, "id:ord01abc;request-id:req-1;ts:1735041600;"), requestID: requestID, dataID: id},
		"RF-03 a known vector":              {key: "secret", signature: "ts=1,v1=" + knownHash, requestID: "r", dataID: "1"},
		"RF-03 the signature of another ID": {key: webhookKey, signature: valid, requestID: requestID, dataID: "ORD02", wantErr: true},
		"RF-03 another request ID":          {key: webhookKey, signature: valid, requestID: "req-2", dataID: id, wantErr: true},
		"RF-03 another secret":              {key: strings.Repeat("x", 32), signature: valid, requestID: requestID, dataID: id, wantErr: true},
		"RF-03 without a signature":         {key: webhookKey, requestID: requestID, dataID: id, wantErr: true},
		"RF-03 a malformed signature":       {key: webhookKey, signature: "v1", requestID: requestID, dataID: id, wantErr: true},
		"RNF-03 an empty secret":            {signature: sign("", "id:ORD01ABC;request-id:req-1;ts:1735041600;"), requestID: requestID, dataID: id, wantErr: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			err := mercadopago.NewVerifier(tc.key).Verify(tc.signature, tc.requestID, tc.dataID)

			if !tc.wantErr {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			if tc.key != "" {
				assert.NotContains(t, err.Error(), tc.key, "RNF-03")
			}
			if tc.signature != "" {
				assert.NotContains(t, err.Error(), tc.signature, "RNF-03")
			}
		})
	}
}
