# Build the CLI and the bundled sample database with the real import command.
FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -o /out/matcher ./cmd/matcher
RUN /out/matcher import \
      --private-csv testdata/fixtures/private.csv \
      --public-csv testdata/fixtures/public.csv \
      --db /out/sample.db

FROM alpine:3.22
COPY --from=build /out/matcher /usr/local/bin/matcher
COPY --from=build /out/sample.db /data/sample.db
# Default database. Mount your own and pass --db to use the real catalogue.
ENV MATCHER_DB=/data/sample.db
ENTRYPOINT ["matcher"]
