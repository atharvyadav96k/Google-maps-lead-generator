FROM golang:1.27.5-trixie AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY *.go ./
RUN CGO_ENABLED=0 go build -o /out/map-service .

FROM alpine:3.22
COPY --from=build /out/map-service /usr/local/bin/map-service
USER nobody
CMD ["map-service"]
