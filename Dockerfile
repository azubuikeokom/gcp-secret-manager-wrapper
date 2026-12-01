FROM golang:1.24 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /smw ./cmd/smw

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /smw /smw
COPY configs/config.yaml /etc/smw/config.yaml
ENV SMW_CONFIG=/etc/smw/config.yaml
EXPOSE 8080
ENTRYPOINT ["/smw"]
