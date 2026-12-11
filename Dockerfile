FROM golang:1.25-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd cmd
COPY internal internal
COPY web web
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/klyro ./cmd/server && mkdir /out/data

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/klyro /usr/local/bin/klyro
COPY --from=build --chown=65532:65532 /out/data /data
ENV DB_PATH=/data/links.json
USER 65532:65532
EXPOSE 8080 9091
ENTRYPOINT ["/usr/local/bin/klyro"]
