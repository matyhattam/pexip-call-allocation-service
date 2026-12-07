FROM golang:1.27.4 AS build

WORKDIR /src

# Copy the module files before the source, so the dependency layer stays
# cached when only code changes. 
COPY go.mod ./
RUN go mod download

COPY cmd ./cmd
COPY internal ./internal

# Static binary (no libc) so it runs on distroless.
# -trimpath: reproducible build. -s -w: strip symbols, smaller binary.
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/server ./cmd/server

# No shell, no package manager, non-root.
FROM gcr.io/distroless/static-debian12:nonroot

COPY --from=build /out/server /server

USER nonroot:nonroot
EXPOSE 8080

# Exec form, so the binary is PID 1 and receives SIGTERM directly.
ENTRYPOINT ["/server"]
