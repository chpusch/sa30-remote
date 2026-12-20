# SA30 Remote – Web-Fernbedienung für den Arcam SA30
# Stufe 1: Programm bauen. Stufe 2: Image nur mit der Programmdatei, Zertifikaten und /data.
FROM golang:1.24-alpine AS build
WORKDIR /src
COPY go.mod ./
COPY *.go ./
COPY core ./core
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/sa30remote . \
 && mkdir -p /out/data

FROM scratch
# Zertifikate für https (Senderverzeichnis, https-Sender)
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /out/sa30remote /sa30remote
COPY --from=build --chown=1000:1000 /out/data /data

# SA30_UID: Das Programm startet als root, gibt diesem Benutzer Rechte auf /data und wechselt zu ihm
# (nötig mit userns_mode: host, wo das Volume einer verschobenen UID gehört).
ENV SA30_PORT=8030 \
    SA30_CONFIG=/data/sa30remote.json \
    SA30_UID=1000
VOLUME ["/data"]
EXPOSE 8030

HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
  CMD ["/sa30remote", "-healthcheck"]

ENTRYPOINT ["/sa30remote"]
