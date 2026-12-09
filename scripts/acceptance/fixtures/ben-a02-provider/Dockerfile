ARG NODE_IMAGE=node:22.23.2-bookworm-slim
FROM ${NODE_IMAGE}
WORKDIR /workspace
COPY web.mjs /opt/bento-acceptance/web.mjs
ENTRYPOINT ["node", "/opt/bento-acceptance/web.mjs"]
