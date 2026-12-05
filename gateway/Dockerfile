# --- build ---
FROM golang:1.27.1-alpine AS build
WORKDIR /src

COPY shared/go.mod shared/go.sum ./shared/
COPY gateway/go.mod gateway/go.sum ./gateway/
RUN go work init ./shared ./gateway && cd gateway && go mod download

COPY shared/ ./shared/
COPY gateway/ ./gateway/
RUN cd gateway && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /bin/app ./cmd

# --- run ---
FROM alpine:3.20
RUN adduser -D -u 10001 app
USER app
COPY --from=build /bin/app /bin/app
ENTRYPOINT ["/bin/app"]
