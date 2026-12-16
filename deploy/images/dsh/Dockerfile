FROM node:24.19.0-bookworm-slim
RUN npm install -g @deepseek-ai/dsh@0.2.2-rc.5
WORKDIR /workspace
COPY start.mjs workspace.patch.yml capacity.mjs /opt/bento/
ENTRYPOINT ["node", "/opt/bento/start.mjs"]
