# Production image: one static binary (templates, CSS/JS and migrations are embedded).
# Generated code (templ, sqlc, Tailwind) is committed, so no codegen runs here.
# Run `make generate` before building if you changed .templ, .sql or CSS.
FROM golang:1.25-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /app ./cmd/app

# distroless/static ships CA certificates and tzdata (needed for provider timezones).
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /app /app
# Render overrides PORT; 10000 is its default and is used for a plain `docker run`.
ENV APP_ENV=prod PORT=10000
EXPOSE 10000
ENTRYPOINT ["/app"]
CMD ["serve"]
