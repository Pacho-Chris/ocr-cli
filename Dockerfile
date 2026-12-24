# syntax=docker/dockerfile:1

# --- Etapa de compilación (CGO + librerías de Tesseract) ---
FROM golang:1.27-bookworm AS build
WORKDIR /src
RUN apt-get update && apt-get install -y --no-install-recommends \
    build-essential libtesseract-dev libleptonica-dev pkg-config \
    && rm -rf /var/lib/apt/lists/*
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=1 go build -trimpath -ldflags="-s -w" -o /out/ocr-cli .

# --- Imagen liviana: solo OCR local, sin verificación web ---
FROM debian:bookworm-slim AS slim
ARG UID=1000
ARG GID=1000
RUN apt-get update && apt-get install -y --no-install-recommends \
    tesseract-ocr tesseract-ocr-spa tesseract-ocr-eng ca-certificates zbar-tools \
    && rm -rf /var/lib/apt/lists/* \
    && groupadd -g "${GID}" ocr \
    && useradd -m -u "${UID}" -g "${GID}" ocr
COPY --from=build /out/ocr-cli /usr/local/bin/ocr-cli
USER ocr
ENV HOME=/home/ocr
WORKDIR /data
EXPOSE 8080
ENTRYPOINT ["ocr-cli"]
CMD ["help"]

# --- Imagen completa: incluye Node, playwright-cli y Chromium ---
FROM node:22-bookworm-slim AS full
ENV PLAYWRIGHT_BROWSERS_PATH=/opt/ms-playwright
RUN apt-get update && apt-get install -y --no-install-recommends \
    tesseract-ocr tesseract-ocr-spa tesseract-ocr-eng ca-certificates zbar-tools \
    && rm -rf /var/lib/apt/lists/*
RUN npm install -g @playwright/cli@0.1.22 \
    && playwright-cli install-browser chromium --with-deps \
    && npm cache clean --force \
    && rm -rf /var/lib/apt/lists/*
RUN chown -R node:node /opt/ms-playwright /home/node
COPY --from=build /out/ocr-cli /usr/local/bin/ocr-cli
USER node
ENV HOME=/home/node
WORKDIR /data
EXPOSE 8080
ENTRYPOINT ["ocr-cli"]
CMD ["help"]
