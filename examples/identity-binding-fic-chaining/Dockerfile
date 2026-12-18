FROM --platform=$BUILDPLATFORM mcr.microsoft.com/oss/go/microsoft/golang:1.27.5-bookworm AS build
ARG TARGETOS
ARG TARGETARCH
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY main.go ./
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -o /out/fic-chaining .

FROM mcr.microsoft.com/azurelinux/distroless/minimal:3.0
COPY --from=build /out/fic-chaining /fic-chaining
USER 65532:65532
ENTRYPOINT ["/fic-chaining"]
