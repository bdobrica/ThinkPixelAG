FROM python:3.13.18-alpine3.25@sha256:2dafa4c95926379dcc636436837cce19e084c7c42cf65f141e011529febca06e AS dependencies
WORKDIR /build
COPY requirements.txt ./
RUN pip install --no-cache-dir --require-hashes --only-binary=:all: --target /packages -r requirements.txt

FROM python:3.13.18-alpine3.25@sha256:2dafa4c95926379dcc636436837cce19e084c7c42cf65f141e011529febca06e
ARG VERSION=dev
ARG REVISION=unknown
ARG CREATED=unknown
LABEL org.opencontainers.image.title="ThinkPixelAG Console" \
      org.opencontainers.image.version=$VERSION \
      org.opencontainers.image.revision=$REVISION \
      org.opencontainers.image.created=$CREATED
# Apply patched Alpine security updates and remove runtime packaging tools
# (including their vendored dependencies); retain application dependency metadata.
RUN apk upgrade --no-cache && pip uninstall -y pip setuptools wheel
ENV PYTHONDONTWRITEBYTECODE=1 PYTHONUNBUFFERED=1
WORKDIR /app
COPY --from=dependencies /packages /usr/local/lib/python3.13/site-packages
COPY ag_console ./ag_console
USER 65532:65532
EXPOSE 8081
CMD ["python", "-m", "uvicorn", "ag_console.app:create_app", "--factory", "--host", "0.0.0.0", "--port", "8081", "--workers", "1", "--no-access-log", "--no-proxy-headers", "--limit-concurrency", "64", "--timeout-keep-alive", "5"]
