package httpapi

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const (
	// clockLeeway tolera a diferença de relógio entre quem emite o token e o Billing.
	clockLeeway = 30 * time.Second

	challengeMissing = `Bearer realm="billing-service"`
	challengeInvalid = `Bearer realm="billing-service", error="invalid_token"`

	tokenTypeCustomer = "customer"
)

const (
	healthPath = "/v1/health"
	readyPath  = "/v1/ready"
	// webhookPath é pública porque o Mercado Pago não tem token: ele assina o aviso.
	webhookPath = "/v1/webhooks/mercadopago"
)

// publicPaths é a lista fechada de caminhos que não exigem token (RN-01). Toda rota nova
// nasce protegida.
var publicPaths = []string{healthPath, readyPath, webhookPath}

// IdentityKind diz quem é o dono do token.
type IdentityKind string

// Tipos de identidade que a Fase 3 emite.
const (
	KindCustomer IdentityKind = "customer"
	KindEmployee IdentityKind = "employee"
)

// Identity é quem fez a requisição, segundo o token. Autenticada não quer dizer
// autorizada: cada rota de negócio confere o que esse tipo e esse papel podem fazer.
type Identity struct {
	Subject string
	Kind    IdentityKind
	Role    string // vazio para cliente
}

type identityKey struct{}

// IdentityFrom devolve false em rota pública, onde o token não é lido.
func IdentityFrom(ctx context.Context) (Identity, bool) {
	identity, ok := ctx.Value(identityKey{}).(Identity)

	return identity, ok
}

// AuthConfig traz o que é preciso para validar um token. Sem segredo ou sem emissores, todo
// token é recusado.
type AuthConfig struct {
	Secret  string
	Issuers []string
	Now     func() time.Time
}

// tokenClaims não traz o email do token de funcionário de propósito: o que não é lido
// não tem como vazar.
type tokenClaims struct {
	jwt.RegisteredClaims
	Type string `json:"type"`
	Role string `json:"role"`
}

// Authenticate exige um JWT válido em todo caminho fora da lista pública, exista ou não a
// rota, e deixa a identidade no contexto. Deve ficar antes do mux: depois dele, uma rota
// inexistente responderia 404 a quem não tem token.
func Authenticate(cfg AuthConfig) func(http.Handler) http.Handler {
	parser := jwt.NewParser(
		// Sem fixar o algoritmo, o próprio token escolheria como ser validado.
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithExpirationRequired(),
		jwt.WithLeeway(clockLeeway),
		jwt.WithTimeFunc(cfg.Now),
	)
	secret := []byte(cfg.Secret)
	key := func(*jwt.Token) (any, error) {
		// A biblioteca aceita chave vazia, e qualquer um conseguiria assinar com ela.
		if len(secret) == 0 {
			return nil, jwt.ErrInvalidKey
		}

		return secret, nil
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// EscapedPath, e não Path: "/v1%2Fhealth" decodifica para "/v1/health", mas
			// para o mux é outra rota.
			if slices.Contains(publicPaths, r.URL.EscapedPath()) {
				next.ServeHTTP(w, r)
				return
			}

			token, ok := bearerToken(r)
			if !ok {
				writeUnauthorized(w, r, challengeMissing)
				return
			}

			// O motivo da recusa não vai para a resposta nem para o log: ajudaria quem tenta
			// forjar um token, e a mensagem da biblioteca pode citar partes dele.
			var claims tokenClaims
			_, err := parser.ParseWithClaims(token, &claims, key)
			// O jwt.WithIssuer aceita um emissor só, e aqui são dois.
			if err != nil || !slices.Contains(cfg.Issuers, claims.Issuer) {
				writeUnauthorized(w, r, challengeInvalid)
				return
			}

			identity, ok := claims.identity()
			if !ok {
				writeUnauthorized(w, r, challengeInvalid)
				return
			}

			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), identityKey{}, identity)))
		})
	}
}

// identity segue a regra da Fase 3: só o token de cliente traz type, e só o de funcionário
// traz role. Devolve false se faltar algum campo, para que um token incompleto não vire
// funcionário por omissão nem uma identidade sem dono.
func (c tokenClaims) identity() (Identity, bool) {
	switch {
	case c.Subject == "":
		return Identity{}, false
	case c.Type == tokenTypeCustomer:
		return Identity{Subject: c.Subject, Kind: KindCustomer}, true
	case c.Role != "":
		return Identity{Subject: c.Subject, Kind: KindEmployee, Role: c.Role}, true
	default:
		return Identity{}, false
	}
}

// bearerToken devolve false se não houver token. O nome do esquema não diferencia
// maiúsculas de minúsculas (RFC 9110, seção 11.1).
func bearerToken(r *http.Request) (string, bool) {
	// Com o cabeçalho repetido, o Kong poderia validar um token e o Billing usar outro.
	values := r.Header.Values("Authorization")
	if len(values) != 1 {
		return "", false
	}

	scheme, token, _ := strings.Cut(values[0], " ")
	token = strings.TrimSpace(token)

	return token, strings.EqualFold(scheme, "Bearer") && token != ""
}

func writeUnauthorized(w http.ResponseWriter, r *http.Request, challenge string) {
	w.Header().Set("WWW-Authenticate", challenge)
	writeProblem(w, r, http.StatusUnauthorized, "")
}
