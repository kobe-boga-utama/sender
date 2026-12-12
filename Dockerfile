FROM node:22-alpine AS ui
WORKDIR /src/web
COPY web/package*.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=ui /src/web/dist ./web/dist
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /sender ./cmd/sender

# Dev (docker-compose.dev.yml): source di-mount ke /src, air membangun ulang saat *.go berubah.
# Bukan stage terakhir, jadi `docker build .` tetap menghasilkan image produksi.
FROM golang:1.27-alpine AS dev
RUN go install github.com/air-verse/air@v1.67.5
WORKDIR /src
ENV CGO_ENABLED=0 GOFLAGS=-buildvcs=false SENDER_DB=/data/sender.db
ENTRYPOINT ["air"]

FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata
COPY --from=build /sender /usr/local/bin/sender
VOLUME /data
ENV SENDER_DB=/data/sender.db
ENTRYPOINT ["sender"]
