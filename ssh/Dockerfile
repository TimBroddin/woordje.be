# Build from the repository root, for the word list:
#   docker build -f ssh/Dockerfile -t woordje-ssh:local .
FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS build
WORKDIR /src
COPY ssh/go.mod ssh/go.sum ./
RUN go mod download
COPY ssh/*.go ./
ARG TARGETOS TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /woordje-ssh .

# Nothing but the game: no shell, no package manager
FROM scratch
COPY --from=build /woordje-ssh /
COPY data/woorden.json /
USER 52222:52222
EXPOSE 2222
ENTRYPOINT ["/woordje-ssh", "-data", "/data", "-words", "/woorden.json"]
