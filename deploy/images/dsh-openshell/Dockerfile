ARG DSH_IMAGE=bento-dsh:local
FROM ${DSH_IMAGE}
USER root
COPY patch-attachment.mjs /opt/bento/patch-attachment.mjs
RUN node /opt/bento/patch-attachment.mjs
RUN install -d -m 0700 -o 1000 -g 1000 /workspace
WORKDIR /workspace
USER 1000:1000
