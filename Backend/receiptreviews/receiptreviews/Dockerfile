# Multi-arch container (linux/amd64 and linux/arm64):
#   docker buildx build --platform linux/amd64,linux/arm64 -t receiptreviews .
FROM golang:1.24-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o /server ./cmd/server

FROM debian:bookworm-slim
# Tesseract plus the language packs named in ocr.languages.
RUN apt-get update && apt-get install -y --no-install-recommends \
      tesseract-ocr tesseract-ocr-eng tesseract-ocr-ron ca-certificates \
 && rm -rf /var/lib/apt/lists/* \
 && useradd --system --uid 10001 app
COPY --from=build /server /usr/local/bin/server
USER app
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/server", "-config", "/etc/receiptreviews/config.jsonc"]
