FROM golang:1.25-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
ARG SERVICE
RUN CGO_ENABLED=0 go build -trimpath -o /server ./cmd/${SERVICE}

FROM alpine:3.22
RUN addgroup -S app && adduser -S -G app app
COPY --from=build /server /server
USER app
EXPOSE 8080
ENTRYPOINT ["/server"]
