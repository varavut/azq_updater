# ======== Build stage ========
FROM golang:1.24 AS builder

# Set working directory
WORKDIR /app

# Copy Go source code
COPY . .

# Set environment variables to build statically
ENV CGO_ENABLED=0 GOOS=linux GOARCH=amd64

# Build the Go binary
RUN go build -ldflags="-s -w" -o azq_updater main.go

# ======== Final stage: minimal scratch image ========
FROM scratch

# Copy only the statically-linked binary
COPY --from=builder /app/azq_updater /azq_updater

# Run the binary
ENTRYPOINT ["/azq_updater"]