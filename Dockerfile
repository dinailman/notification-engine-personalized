FROM golang:1.25-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -o /bin/api ./cmd/api
RUN CGO_ENABLED=0 GOOS=linux go build -o /bin/worker ./cmd/worker

FROM alpine:3.20
# The API and scheduler load IANA zones, which the Alpine base image does not ship.
RUN apk add --no-cache tzdata
RUN adduser -D -g '' appuser
USER appuser
COPY --from=build /bin/api /bin/api
COPY --from=build /bin/worker /bin/worker
