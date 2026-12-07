FROM node:22-slim AS builder

WORKDIR /app
COPY package.json ./
RUN npm config set fetch-retry-mintimeout 20000 && \
    npm config set fetch-retry-maxtimeout 120000 && \
    npm config set fetch-retries 5 && \
    npm config set fetch-timeout 300000 && \
    npm install --include=optional --legacy-peer-deps --no-audit --no-fund && \
    (node -e "require('lightningcss')" 2>/dev/null || npm install --no-save --no-audit --no-fund lightningcss-linux-x64-gnu)
COPY . .
ARG VITE_API_BASE_URL=/api/v1
ENV VITE_API_BASE_URL=$VITE_API_BASE_URL
RUN npm run build

FROM nginx:alpine
COPY --from=builder /app/dist /usr/share/nginx/html
COPY nginx.conf /etc/nginx/conf.d/default.conf
EXPOSE 80
CMD ["nginx", "-g", "daemon off;"]
