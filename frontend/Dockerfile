FROM node:24.23.0-bookworm-slim AS build
WORKDIR /src
COPY package.json package-lock.json ./
RUN npm ci
COPY index.html tsconfig.json vite.config.ts ./
COPY src ./src
RUN npm run build

FROM nginx:1.30.8-alpine
ARG CW_VERSION=dev
ARG CW_REVISION=unknown
LABEL org.opencontainers.image.version=$CW_VERSION org.opencontainers.image.revision=$CW_REVISION
COPY nginx.conf /etc/nginx/nginx.conf
COPY nginx-listen.conf /etc/nginx/containerwatch-listen.conf
COPY --from=build /src/dist /usr/share/nginx/html
USER nginx
EXPOSE 8081
ENTRYPOINT ["nginx", "-g", "daemon off;"]
