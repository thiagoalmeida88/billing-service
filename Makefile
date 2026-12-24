.DEFAULT_GOAL := check

COVER_PROFILE := coverage.out
COVER_RAW := coverage.raw.out
COVER_MIN := 80
# Fora da cobertura: código gerado, o main e a montagem de dependências (RNF-02).
COVER_EXCLUDE := \.gen\.go:|/sqlcgen/|/cmd/|/internal/bootstrap/

API_SPEC := api/openapi.yaml
API_CONFIG := api/oapi-codegen.yaml
API_GEN := internal/adapter/primary/httpapi/api.gen.go

# O sqlc fica num go.mod à parte, para as dependências dele não entrarem no do serviço.
SQLC := go tool -modfile=tools/go.mod sqlc
SQLC_GEN := internal/adapter/secondary/postgres/sqlcgen

IMAGE := billing-service:local
IMAGE_MAX_BYTES := 52428800
# Projeto e porta próprios, para o smoke não mexer no ambiente de quem está desenvolvendo.
SMOKE_COMPOSE := API_PORT=0 docker compose --project-name billing-smoke

.PHONY: check run seed docker-build smoke migrate-up migrate-down generate generate-check fmt-check vet lint test test-integration cover vuln

## check: definição de pronto; o CI roda este mesmo alvo
check:
	@$(MAKE) --no-print-directory generate-check
	@$(MAKE) --no-print-directory fmt-check
	@$(MAKE) --no-print-directory vet
	@$(MAKE) --no-print-directory lint
	@$(MAKE) --no-print-directory test
	@$(MAKE) --no-print-directory test-integration
	@$(MAKE) --no-print-directory cover
	@$(MAKE) --no-print-directory vuln

## run: sobe o Postgres, aplica as migrações e sobe a API no Docker
run:
	docker compose up --build

## seed: carrega no ambiente do make run um orçamento em cada estado; rodar de novo não duplica
seed:
	docker compose --profile seed run --rm seed

## docker-build: gera a imagem do serviço
docker-build:
	docker build --tag $(IMAGE) .

## smoke: sobe o ambiente, confere a readiness e a imagem, e derruba tudo
# O tamanho é o dos arquivos no contêiner: o do docker image inspect é o comprimido em
# algumas instalações do Docker.
smoke:
	@$(SMOKE_COMPOSE) config --quiet
	@finish() { \
		status=$$?; trap - EXIT; trap '' INT TERM; set +e; \
		if [ $$status -ne 0 ]; then $(SMOKE_COMPOSE) logs --no-color; fi; \
		$(SMOKE_COMPOSE) down --volumes || [ $$status -ne 0 ] || status=1; \
		exit $$status; \
	}; \
	trap finish EXIT; trap 'exit 130' INT TERM; set -e; \
	$(SMOKE_COMPOSE) down --volumes; \
	$(SMOKE_COMPOSE) up --build --detach; \
	address=$$($(SMOKE_COMPOSE) port api 8080); \
	curl --silent --show-error --fail --output /dev/null --max-time 5 \
		--retry 30 --retry-delay 1 --retry-all-errors --retry-max-time 60 "http://$$address/v1/ready"; \
	echo "GET /v1/ready: 200"; \
	size=$$(docker export "$$($(SMOKE_COMPOSE) ps --quiet api)" | wc -c | tr -d ' '); \
	echo "Imagem: $$size bytes (limite: $(IMAGE_MAX_BYTES))"; \
	[ "$$size" -gt 0 ] || { echo "Não foi possível medir a imagem"; exit 1; }; \
	[ "$$size" -lt $(IMAGE_MAX_BYTES) ] || { echo "A imagem passou do limite"; exit 1; }; \
	user=$$(docker image inspect --format '{{.Config.User}}' $(IMAGE)); \
	echo "Usuário da imagem: $$user"; \
	case "$$user" in ""|root|root:*|0|0:*) echo "A imagem roda como root"; exit 1;; esac

## migrate-up: aplica as versões pendentes do esquema no banco da DATABASE_URL
migrate-up:
	go run ./cmd/billing-api migrate up

## migrate-down: desfaz a última versão do esquema no banco da DATABASE_URL
migrate-down:
	go run ./cmd/billing-api migrate down

## generate: gera o código HTTP do contrato OpenAPI e o das consultas SQL
generate:
	go tool oapi-codegen -config $(API_CONFIG) $(API_SPEC)
	@# Apaga antes, para não sobrar arquivo de uma consulta que deixou de existir.
	rm -f $(SQLC_GEN)/*.go
	$(SQLC) generate

## generate-check: gera de novo e falha se o código gerado mudar
# Compara a soma do arquivo, e não o git, para valer também antes do commit.
generate-check:
	@before=$$(cksum $(API_GEN) $(SQLC_GEN)/*.go); \
	go tool oapi-codegen -config $(API_CONFIG) $(API_SPEC) || exit 1; \
	rm -f $(SQLC_GEN)/*.go; $(SQLC) generate || exit 1; \
	if [ "$$before" != "$$(cksum $(API_GEN) $(SQLC_GEN)/*.go)" ]; then \
		echo "O código gerado não correspondia ao contrato ou às consultas e foi gerado de novo: confira a mudança"; exit 1; fi

## fmt-check: falha se algum arquivo Go não estiver formatado
fmt-check:
	@files=$$(gofmt -l .) || exit 1; \
	if [ -n "$$files" ]; then echo "Arquivos sem gofmt:"; echo "$$files"; exit 1; fi

## vet: análise estática do Go, incluindo os testes de integração
vet:
	go vet -tags integration ./...

## lint: golangci-lint, com as regras de camada do depguard
lint:
	golangci-lint run

## test: testes unitários
test:
	go test -race ./...

## test-integration: todos os testes, incluindo os de integração, e gera a cobertura
# -p 1: em paralelo, os pacotes disputam a criação do contêiner de limpeza do testcontainers,
# e fora do Docker oficial ele não reconhece esse conflito para tentar de novo.
test-integration:
	go test -race -p 1 -tags integration -covermode=atomic -coverpkg=./... -coverprofile=$(COVER_RAW) ./...
	@grep -vE '$(COVER_EXCLUDE)' $(COVER_RAW) > $(COVER_PROFILE) && rm -f $(COVER_RAW)

## cover: falha se a cobertura total ficar abaixo do mínimo
cover:
	@test -f $(COVER_PROFILE) || { echo "$(COVER_PROFILE) não existe: rode make test-integration antes"; exit 1; }
	@total=$$(go tool cover -func=$(COVER_PROFILE) | awk '/^total:/ { sub("%", "", $$3); print $$3 }'); \
	echo "Cobertura: $$total% (mínimo: $(COVER_MIN)%)"; \
	awk -v total="$$total" -v min="$(COVER_MIN)" 'BEGIN { exit !(total != "" && total + 0 >= min + 0) }' \
		|| { echo "Cobertura abaixo do mínimo"; exit 1; }

## vuln: vulnerabilidades conhecidas nas dependências e na biblioteca padrão
vuln:
	go tool govulncheck ./...
