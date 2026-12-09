FROM node:22.23.3-slim AS libraries
WORKDIR /app
COPY package.json package-lock.json ./
RUN npm ci --omit=dev --ignore-scripts

FROM node:22.23.3-slim
WORKDIR /app
COPY --from=libraries /app/node_modules node_modules
COPY package.json ./
COPY src src
COPY data data
USER node
CMD ["node", "src/main.ts"]
