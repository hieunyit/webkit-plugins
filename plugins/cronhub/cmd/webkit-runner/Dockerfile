FROM golang:1.26 AS build
WORKDIR /src
COPY *_linux.go ./
# go:embed input of setup --runner-user (the tmpfiles line).
COPY packaging/webkit-runner.tmpfiles ./packaging/
RUN GO111MODULE=off CGO_ENABLED=0 go build -trimpath -o /webkit-runner .
# tini v0.19.0, static build, pinned by SHA-256 per architecture. It is PID 1
# so signals reach the runner and stray orphans are reaped; the runner is
# itself a child subreaper for the tasks it starts.
RUN set -eu; \
    case "$(dpkg --print-architecture)" in \
      amd64) arch=amd64; sum=c5b0666b4cb676901f90dfcb37106783c5fe2077b04590973b885950611b30ee ;; \
      arm64) arch=arm64; sum=eae1d3aa50c48fb23b8cbdf4e369d0910dfc538566bfd09df89a774aa84a48b9 ;; \
      *) echo "unsupported architecture" >&2; exit 1 ;; \
    esac; \
    curl -fsSL -o /tini "https://github.com/krallin/tini/releases/download/v0.19.0/tini-static-${arch}"; \
    echo "${sum}  /tini" | sha256sum -c -; \
    chmod 0755 /tini

FROM debian:bookworm-slim
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /tini /usr/local/bin/tini
COPY --from=build /webkit-runner /usr/local/bin/webkit-runner
COPY --chmod=0755 catalog/report-v1 /usr/local/libexec/cronhub/report-v1
RUN install -d -m 0700 /var/lib/webkit-runner
ENTRYPOINT ["/usr/local/bin/tini", "--", "/usr/local/bin/webkit-runner"]
CMD ["run"]
