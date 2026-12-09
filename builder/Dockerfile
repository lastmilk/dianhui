FROM golang:1.26-bookworm AS xlog-builder
RUN GOBIN=/out go install github.com/emad-elsaid/xlog/cmd/xlog@v1.8.0

FROM node:22-bookworm-slim
WORKDIR /opt/builder
COPY package*.json ./
RUN npm ci --ignore-scripts
COPY build.mjs entrypoint.sh ./
COPY postprocess-xlog.mjs ./
COPY --from=xlog-builder /out/xlog /usr/local/bin/xlog
LABEL org.opencontainers.image.title="Dianhui isolated VitePress and XLog builder" \
      org.opencontainers.image.description="Builds user documents and XLog knowledge bases in an isolated no-network container"
USER node
ENTRYPOINT ["/bin/sh", "/opt/builder/entrypoint.sh"]
