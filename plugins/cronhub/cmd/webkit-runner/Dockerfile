FROM golang:1.26 AS build
WORKDIR /src
COPY *_linux.go ./
RUN GO111MODULE=off CGO_ENABLED=0 go build -trimpath -o /webkit-runner .

FROM debian:bookworm-slim
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /webkit-runner /usr/local/bin/webkit-runner
COPY --chmod=0755 catalog/report-v1 /usr/local/libexec/cronhub/report-v1
RUN install -d -m 0700 /var/lib/webkit-runner
ENTRYPOINT ["/usr/local/bin/webkit-runner"]
CMD ["run"]
