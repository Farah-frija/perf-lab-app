# Stage 1: compile a static binary (no C library -> runs on an empty image)
FROM golang:1.23-alpine AS build
WORKDIR /src
COPY go.mod main.go ./
# NOT stripped (no -ldflags "-s -w"): Beyla reads the Go symbol table to place its uprobes
RUN CGO_ENABLED=0 go build -o /pricing-engine .

# Stage 2: empty image + binary only (~8 MB, nothing else to download or patch)
FROM scratch
COPY --from=build /pricing-engine /pricing-engine
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/pricing-engine"]
