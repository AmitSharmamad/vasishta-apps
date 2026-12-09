FROM ghcr.io/astral-sh/uv:0.9.7 AS uv

FROM python:3.13.9-slim
COPY --from=uv /uv /usr/local/bin/uv
WORKDIR /app
ENV UV_COMPILE_BYTECODE=1 UV_LINK_MODE=copy UV_PYTHON_DOWNLOADS=never
COPY pyproject.toml uv.lock ./
RUN uv sync --frozen --no-dev --no-install-project
COPY src src
RUN uv sync --frozen --no-dev --no-editable
COPY data data
COPY media media
RUN useradd --uid 10001 app && mkdir /kept && chown app /kept
USER app
CMD ["/app/.venv/bin/python", "-m", "app.main"]
