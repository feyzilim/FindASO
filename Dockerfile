FROM node:24-bookworm-slim AS panel
WORKDIR /panel
COPY web/package.json web/package-lock.json ./
RUN npm ci --ignore-scripts --no-audit --no-fund
COPY web/ ./
ARG FINDASO_REPO
ARG FINDASO_PROJECT
RUN npm run build

FROM golang:1.26-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
COPY migrations ./migrations
COPY web ./web
# Identify the exact sources even in a checkout with no Git metadata.
SHELL ["/bin/bash", "-o", "pipefail", "-c"]
RUN id=$(find go.mod go.sum cmd internal migrations web -type f -print0 \
    | LC_ALL=C sort -z | xargs -0 sha256sum | sha256sum) && \
    CGO_ENABLED=0 go build -mod=readonly -trimpath -buildvcs=false \
    -ldflags="-X findaso/internal/search.buildID=${id%% *}" -o /findaso ./cmd/findaso

# Keep installed stdio clients working during the name transition.
RUN mkdir /compat && ln -s /findaso /compat/openaso
FROM scratch
COPY --from=build /compat/ /
COPY internal/search/worddata/LICENSE /licenses/icu.txt
COPY --from=panel /panel/dist /panel
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /findaso /findaso
USER 65532:65532
ENTRYPOINT ["/findaso"]
CMD ["run"]
