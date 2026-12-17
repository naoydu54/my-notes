# syntax=docker/dockerfile:1
# Image du serveur de notes : 4 étapes, image finale minimale sans shell ;
# le serveur abandonne root dès le démarrage.
# Images de base épinglées par empreinte (relevées le 2026-12-14) : une image
# modifiée en amont ne peut pas s'introduire silencieusement. Pour mettre à jour :
# docker buildx imagetools inspect <image> puis remplacer l'empreinte.

# 1) Interface (React/Vite)
FROM node:24-alpine@sha256:0b019592717d952c939500c73f855a8441f7b6d0b9ad4b4cdcaf086c7de477c4 AS interface
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY web/ ./
# Vite écrit dans ../server/internal/interfaceweb/dist/app
RUN mkdir -p ../server/internal/interfaceweb/dist && npm run build

# 2) Éditeur de diagrammes draw.io : fichiers statiques extraits de draw.war
#    (publication officielle, empreinte SHA-256 vérifiée par Docker puis par le
#    script). Téléchargé à la construction de l'image seulement, jamais à
#    l'exécution ; ni Java ni aucun script de draw.io n'est exécuté.
FROM golang:1.27-alpine@sha256:116c17d8c68fa18fe4d06e6701246279c4640780f2b45d91282fa33b3bc8e3b1 AS drawio
ADD --checksum=sha256:cc6328e611ed6c5ccb9d8573ddbe07c5c3f0b4f6a37dde02eb01ff81e121ef98 \
    https://github.com/jgraph/drawio/releases/download/v32.8.8/draw.war /tmp/draw.war
COPY scripts/drawio.sh /src/scripts/drawio.sh
COPY scripts/drawio/ /src/scripts/drawio/
RUN sh /src/scripts/drawio.sh /tmp/draw.war /out/drawio

# 3) Serveur de notes (Go), binaire statique
FROM golang:1.27-alpine@sha256:116c17d8c68fa18fe4d06e6701246279c4640780f2b45d91282fa33b3bc8e3b1 AS serveur
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY server/ ./server/
COPY --from=interface /src/server/internal/interfaceweb/dist/app ./server/internal/interfaceweb/dist/app
COPY --from=drawio /out/drawio ./server/internal/interfaceweb/dist/drawio
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
    go build -trimpath -ldflags="-s -w" -o /out/notes ./server/cmd/notes

# 4) Image finale : uniquement le binaire (pas de shell, pas de gestionnaire de paquets)
FROM gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab
COPY --from=serveur /out/notes /app/notes
ENV NOTES_ADRESSE=:8080 \
    NOTES_DOSSIER=/data/notes \
    GOMEMLIMIT=200MiB
EXPOSE 8080
# Démarre en root le temps de lire à qui appartient le dossier des notes, puis
# prend ce compte (toutes les capacités Linux sont alors perdues).
USER 0:0
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 CMD ["/app/notes", "healthcheck"]
ENTRYPOINT ["/app/notes"]
CMD ["serve"]
