FROM node:24.19.0-bookworm-slim
RUN npm install -g @deepseek-ai/dsh@0.2.2-rc.5
WORKDIR /workspace
COPY start.mjs /opt/bento/start.mjs
ENTRYPOINT ["node", "/opt/bento/start.mjs"]
