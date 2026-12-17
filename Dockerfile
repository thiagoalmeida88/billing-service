FROM golang:1.27.5 AS build
WORKDIR /src

# Só o que o binário usa, para nenhum outro arquivo local entrar na imagem de build.
COPY go.mod go.sum ./
COPY cmd/ cmd/
COPY db/ db/
COPY internal/ internal/
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o /billing-api ./cmd/billing-api

FROM gcr.io/distroless/static-debian13:nonroot
COPY --from=build /billing-api /billing-api
# É o usuário nonroot da imagem base. Em número, porque o runAsNonRoot do Kubernetes recusa
# um usuário informado pelo nome.
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/billing-api"]
