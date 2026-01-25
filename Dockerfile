# ---------- Build stage ----------
FROM golang:1.25-alpine AS builder

WORKDIR /app

# Copy go mod files first for better caching
COPY go.mod go.sum ./
RUN go mod download

# Copy the rest of the source
COPY . .

# Build the binary
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o benchmark

# ---------- Runtime stage ----------
FROM alpine:3.19

WORKDIR /app

# Needed for HTTPS calls
RUN apk add --no-cache ca-certificates

# Copy binary from builder
COPY --from=builder /app/benchmark .

# Expose metrics port
EXPOSE 2112

# Run the benchmark app
CMD ["sleep", "infinity"]