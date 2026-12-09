FROM rust:1.83.0-slim-bookworm AS build
WORKDIR /app
COPY Cargo.toml Cargo.lock build.rs ./
COPY proto proto
COPY src src
RUN cargo build --release --locked

FROM debian:bookworm-20241202-slim
COPY --from=build /app/target/release/sheets /usr/local/bin/sheets
COPY data /app/data
RUN useradd --uid 10001 app && mkdir /kept && chown app /kept
USER app
CMD ["sheets"]
