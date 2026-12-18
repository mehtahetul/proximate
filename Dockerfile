# Stage 1: compile. This image is large, and none of it ships.
FROM golang:1.26.4-alpine AS build
WORKDIR /src
# Dependencies first: this layer is reused until go.mod or go.sum changes.
COPY go.mod go.sum ./
RUN go mod download
COPY . .
# CGO off gives a binary that needs no C libraries. -s -w drops debug data.
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /proximate .

# Stage 2: what actually runs. Migrations are already inside the binary.
FROM alpine:3.22
RUN adduser -D -H proximate
COPY --from=build /proximate /usr/local/bin/proximate
# Not root, so a hole in the app doesn't hand over the whole container.
USER proximate
EXPOSE 8080
CMD ["proximate"]