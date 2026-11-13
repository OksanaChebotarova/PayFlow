# One image per binary: docker build --build-arg BINARY=api|worker|mockprovider .
# The `migrate` target is a goose image carrying migrations/ (used by Compose).

FROM golang:1.26.5-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG BINARY=api
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/app ./cmd/${BINARY}

FROM golang:1.26.5-alpine AS goose
RUN CGO_ENABLED=0 GOBIN=/out go install github.com/pressly/goose/v3/cmd/goose@v3.30.1

FROM gcr.io/distroless/static-debian12:nonroot AS migrate
COPY --from=goose /out/goose /goose
COPY migrations /migrations
ENTRYPOINT ["/goose", "-dir", "/migrations", "postgres"]
CMD ["up"]

FROM gcr.io/distroless/static-debian12:nonroot AS app
COPY --from=build /out/app /app
ENTRYPOINT ["/app"]
