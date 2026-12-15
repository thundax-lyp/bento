FROM node:24.19.0-bookworm-slim
RUN npm install -g @deepseek-ai/dsh@0.2.2-rc.5
WORKDIR /workspace
COPY start.mjs read-limit.mjs pdf-import.patch.yml /opt/bento/
COPY pdf-import/package.json pdf-import/host.mjs pdf-import/client.mjs /opt/bento/node_modules/bento-workspace-pdf/
ENTRYPOINT ["node", "/opt/bento/start.mjs"]
