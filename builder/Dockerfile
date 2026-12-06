FROM node:22-bookworm-slim
WORKDIR /opt/builder
COPY package*.json ./
RUN npm ci --ignore-scripts
COPY build.mjs entrypoint.sh ./
USER node
ENTRYPOINT ["/bin/sh", "/opt/builder/entrypoint.sh"]
