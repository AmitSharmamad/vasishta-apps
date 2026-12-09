FROM golang:1.23.2-alpine3.20 AS build
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY src src
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /clock ./src && mkdir /kept

FROM scratch
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build /clock /clock
COPY --from=build --chown=10001:10001 /kept /kept
COPY data /data
USER 10001:10001
CMD ["/clock"]
