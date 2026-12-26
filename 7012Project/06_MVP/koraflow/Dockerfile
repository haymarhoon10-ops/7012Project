FROM golang:1.24-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /koraflow .

FROM alpine:3.20
RUN apk add --no-cache ca-certificates && mkdir -p /data
COPY --from=build /koraflow /koraflow
ENV DB_PATH=/data/koraflow.db PORT=8080
EXPOSE 8080
CMD ["/koraflow"]
