# syntax=docker/dockerfile:1

# 1) Interfaz: compila la SPA con Vite.
FROM --platform=$BUILDPLATFORM node:22-alpine AS web
WORKDIR /src/web
RUN corepack enable
COPY web/package.json web/pnpm-lock.yaml ./
RUN pnpm install --frozen-lockfile
COPY web/ ./
RUN pnpm build

# 2) Binario: compila Go sin CGO para la plataforma de destino (amd64 o arm64) desde la de build.
FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS build
ARG TARGETOS
ARG TARGETARCH
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
COPY --from=web /src/web/dist ./internal/webui/dist
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags="-s -w" -o /out/custos ./cmd/custos \
 && mkdir /data-skel

# 3) Imagen final: sin shell, con certificados CA y zona horaria, como usuario sin privilegios (65532).
FROM gcr.io/distroless/static:nonroot
COPY --from=build /out/custos /custos
# /data pertenece al usuario sin privilegios: un volumen con nombre hereda ese dueño al crearse.
COPY --from=build --chown=65532:65532 /data-skel /data
ENV CUSTOS_DATA_DIR=/data \
    HOST_ROOT=/host/root \
    HOST_PROC=/host/proc
VOLUME /data
EXPOSE 8420
ENTRYPOINT ["/custos"]
