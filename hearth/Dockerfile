FROM golang:1.23.2-alpine3.20 AS build
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY src src
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /hearth ./src

FROM scratch
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build /hearth /hearth
COPY data /data
USER 10001:10001
CMD ["/hearth"]
