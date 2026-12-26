# The API and the mock contractor in one container, for a demo deployment.
FROM golang:1.26-alpine AS build
ENV GOTOOLCHAIN=auto CGO_ENABLED=0
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN go build -trimpath -o /out/ ./cmd/server ./cmd/mock-contractor

FROM alpine:3.22
RUN apk add --no-cache ca-certificates && adduser -D app
WORKDIR /app
RUN mkdir data && chown app data
COPY --from=build /out/ /usr/local/bin/
USER app
# The contractor stays on localhost; only the API is reachable from outside.
# The API refuses to start this way unless COMMISSIONER_KEY is set.
CMD ["sh", "-c", "mock-contractor & API_ADDR=0.0.0.0:${PORT:-8080} exec server"]
