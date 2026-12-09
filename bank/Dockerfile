FROM rust:1.83.0-alpine3.21 AS build
RUN apk add --no-cache musl-dev
WORKDIR /app
COPY Cargo.toml Cargo.lock build.rs ./
COPY proto proto
COPY src src
RUN cargo build --release --locked

FROM alpine:3.21.2
COPY --from=build /app/target/release/bank /usr/local/bin/bank
COPY data /app/data
RUN adduser -D -u 10001 app && mkdir /kept && chown app /kept
USER app
CMD ["bank"]
