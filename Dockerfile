# syntax=docker/dockerfile:1

FROM golang:1.27 AS build
ARG TARGETARCH
ARG TAILWIND_VERSION=v4.3.5
WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN go tool templ generate
RUN case "$TARGETARCH" in arm64) tw=arm64 ;; *) tw=x64 ;; esac \
 && curl -fsSL -o /usr/local/bin/tailwindcss \
      "https://github.com/tailwindlabs/tailwindcss/releases/download/${TAILWIND_VERSION}/tailwindcss-linux-${tw}" \
 && chmod +x /usr/local/bin/tailwindcss \
 && tailwindcss -i internal/web/styles/input.css -o internal/web/static/css/app.css --minify
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/app ./cmd/app

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/app /app
USER nonroot:nonroot
EXPOSE 8080
ENTRYPOINT ["/app"]
