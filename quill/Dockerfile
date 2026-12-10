FROM golang:1.23.2-alpine3.20 AS build
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY src src
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /quill ./src

FROM scratch
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build /quill /quill
COPY data /data
USER 10001:10001
CMD ["/quill"]
