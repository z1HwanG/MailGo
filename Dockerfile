FROM golang:1.26-alpine@sha256:4d2cf55d41880773be5cf6ad35fbdd53d3555d44e476a7892594482eac973bbe AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/mail-server ./cmd/server

FROM alpine:3.21@sha256:bc21487101ae47172509130ee1092cc273a831968d64b617776d1f69c81e42ab
RUN apk add --no-cache ca-certificates tzdata && adduser -D -u 10001 mailgo
USER 10001:10001
COPY --from=build /out/mail-server /usr/local/bin/mail-server
EXPOSE 25 587 8080
ENTRYPOINT ["/usr/local/bin/mail-server"]
