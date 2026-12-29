# Build stage
FROM golang:1.26.12-alpine AS builder

WORKDIR /app

# Install dependencies
RUN apk add --no-cache git

# Copy go mod files
COPY go.mod go.sum ./
RUN go mod download

# Copy source code
COPY . .

# Build the application
RUN CGO_ENABLED=0 GOOS=linux go build -a -installsuffix cgo -o main ./cmd/server

# Final stage
FROM alpine:latest

WORKDIR /app

# Install ca-certificates, Chromium and its dependencies for PDF generation
RUN apk --no-cache add \
    ca-certificates \
    chromium \
    nss \
    freetype \
    harfbuzz \
    ttf-freefont \
    font-noto \
    dbus

# Copy binary from builder
COPY --from=builder /app/main .

# Push notifications read FIREBASE_CREDENTIAL_PATH when a message is sent.
# Mount that file into the container. It is not copied into the image.

# Expose port
EXPOSE 8080

# Run the application
CMD ["./main"]
