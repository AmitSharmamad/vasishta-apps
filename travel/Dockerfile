FROM golang:1.23.2-alpine3.20 AS build
WORKDIR /app
ENV CGO_ENABLED=0 GOTOOLCHAIN=local
COPY go.mod go.sum ./
COPY src src
RUN go build -trimpath -ldflags="-s -w" -o /travel ./src && mkdir /kept

FROM scratch
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build /travel /travel
COPY --from=build --chown=10001:10001 /kept /kept
COPY data /data
USER 10001:10001
CMD ["/travel"]
