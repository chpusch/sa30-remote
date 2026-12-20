# SA30 Remote – Web-Fernbedienung für den Arcam SA30
FROM python:3.12-slim

ENV PYTHONUNBUFFERED=1 \
    PYTHONDONTWRITEBYTECODE=1 \
    SA30_PORT=8030 \
    SA30_CONFIG=/data/sa30remote.json

RUN groupadd --system --gid 1000 sa30 \
 && useradd --system --uid 1000 --gid sa30 --home-dir /app sa30 \
 && mkdir -p /data && chown sa30:sa30 /data

WORKDIR /app
COPY sa30remote.py docker-entrypoint.sh ./
RUN chmod 755 docker-entrypoint.sh

# Läuft als Benutzer sa30; der Entrypoint setzt vorher die Rechte von /data und wechselt dann
VOLUME ["/data"]
EXPOSE 8030

HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
  CMD python -c "import os,urllib.request; urllib.request.urlopen('http://127.0.0.1:%s/healthz' % os.environ.get('SA30_PORT','8030'), timeout=4)" || exit 1

ENTRYPOINT ["/app/docker-entrypoint.sh"]
CMD ["python", "sa30remote.py"]
