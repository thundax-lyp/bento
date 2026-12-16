FROM docker:29-cli@sha256:7033d6e9290fd5ef08d3844decb87257ec87670a62865d5be57f8fa10bbb3a08 AS docker-cli
FROM node:22.23.2-bookworm-slim
COPY --from=docker-cli /usr/local/bin/docker /usr/local/bin/docker
WORKDIR /bento
COPY scripts/acceptance/fixtures/name.mjs ./scripts/acceptance/fixtures/name.mjs
COPY scripts/recovery/ ./scripts/recovery/
ENV BENTO_RECOVERY_FIXTURE=retention \
    BENTO_RECOVERY_DOCKER_CONTEXT=default \
    BENTO_RECOVERY_MOUNT=/media/bento
ENTRYPOINT ["node", "scripts/recovery/paired-recovery.mjs"]
