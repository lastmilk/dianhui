FROM node:24-bookworm-slim
WORKDIR /opt/dianhui
COPY package*.json ./
RUN npm ci --ignore-scripts --no-audit
COPY adapters.mjs render.mjs entrypoint.sh themes.json ./
ENV ASTRO_TELEMETRY_DISABLED=1 NO_COLOR=1 DIANHUI_HUGO=/opt/theme/tools/hugo
USER node
ENTRYPOINT ["/bin/sh", "/opt/dianhui/entrypoint.sh"]
