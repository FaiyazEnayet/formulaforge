FROM golang:1.24-alpine AS builder

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .

RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/formulaforge ./cmd/formulaforge

FROM gcr.io/distroless/static-debian12:nonroot

COPY --from=builder /out/formulaforge /formulaforge

ENTRYPOINT ["/formulaforge"]
CMD ["--help"]
