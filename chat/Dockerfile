FROM node:22.23.3-alpine AS libraries
WORKDIR /app
COPY package.json package-lock.json ./
RUN npm ci --omit=dev

FROM node:22.23.3-alpine
WORKDIR /app
COPY --from=libraries /app/node_modules node_modules
COPY package.json ./
COPY src src
COPY data data
RUN mkdir /kept && chown node /kept
USER node
CMD ["node", "--disable-warning=ExperimentalWarning", "src/main.ts"]
