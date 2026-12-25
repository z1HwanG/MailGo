FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/mail-server ./cmd/server

FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata && adduser -D -u 10001 mail
USER 10001:10001
COPY --from=build /out/mail-server /usr/local/bin/mail-server
EXPOSE 25 587 8080
ENTRYPOINT ["/usr/local/bin/mail-server"]
