# LeaveBy bot: one static binary. Its LTA data, fare tables, time zones and
# migrations are all embedded, so the runtime image needs nothing else but
# CA certificates, which distroless/static provides.
FROM golang:1.26 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /leaveby ./cmd/leaveby

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /leaveby /leaveby
ENTRYPOINT ["/leaveby"]
