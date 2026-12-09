FROM node:22.23.3-alpine3.24
WORKDIR /app
ENV NODE_ENV=production
COPY package.json package-lock.json ./
RUN npm ci --omit=dev --ignore-scripts && npm cache clean --force
COPY src src
COPY data data
RUN adduser -D -u 10001 app && mkdir /kept && chown app /kept
USER app
CMD ["node", "--disable-warning=ExperimentalWarning", "src/main.ts"]
