ARG DSH_IMAGE
FROM ${DSH_IMAGE}
ARG MODEL_URL
ENV BENTO_FIXTURE_MODEL_URL=${MODEL_URL} DEEPSEEK_API_KEY=fixture
RUN cp /opt/bento/pdf-import.patch.yml /opt/bento/fixture-base.patch.yml
COPY start.mjs /opt/bento/start-fixture.mjs
ENTRYPOINT ["node", "/opt/bento/start-fixture.mjs"]
