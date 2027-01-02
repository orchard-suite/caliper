# One image that scans a repository for security flaws with nobody's machine:
# Caliper, the scanner (Opengrep), and what an AI review needs, which is the
# claude program and bash. image/job.sh says what it runs and what to mount.
#
# It holds no scanner rule, no key, and no sign-in. The open rules are fetched
# into /cache by `rules`, since their license (the Commons Clause) forbids
# selling them on, and an image goes where nobody can hold it to that.
#
# Every version here is pinned. Opengrep is the one scripts/known-flaws.sh
# scores, which a test holds.

# The program. A release passes its own tag, and the image then carries the very
# file that release published. Without one it is built from this checkout.
FROM --platform=$BUILDPLATFORM golang:1.27.5-trixie AS program
ARG TARGETARCH
ARG RELEASE=
WORKDIR /src
COPY . .
RUN set -eu; mkdir /out; name=caliper-linux-$TARGETARCH; \
    if [ -n "$RELEASE" ]; then \
      cd /tmp; at=https://github.com/orchard-suite/caliper/releases/download/$RELEASE; \
      curl -fsSL --retry 5 --retry-all-errors -O "$at/$name" -O "$at/SHA256SUMS"; \
      grep "  $name\$" SHA256SUMS | sha256sum -c -; \
      install -m 0755 "$name" /out/caliper; \
    else \
      CGO_ENABLED=0 GOARCH=$TARGETARCH go build -trimpath -buildvcs=false \
        -ldflags "-s -w -X github.com/orchard-suite/caliper/internal/cli.Version=$(cat VERSION)" \
        -o /out/caliper ./cmd/caliper; \
    fi

# The scanner and the program that reaches a model, each held to its sum.
FROM --platform=$BUILDPLATFORM golang:1.27.5-trixie AS fetched
ARG TARGETARCH
ARG OPENGREP_VERSION=2.3.0
ARG CLAUDE_CODE_VERSION=2.1.358
RUN set -eu; mkdir /out; cd /tmp; \
    case $TARGETARCH in \
      amd64) grep=x86 grep_sum=d4bbf1f13eb9d56aca7b4d61a1976fa81008bfe948745852c9d42f93053e9f07 \
        npm=x64 npm_sum=hJzq7K+oWwLZAe6VlpCAvk2WE3ZQKybzSveBE3a+9VD5ICQHkoc+J5wu1aiabJuTafMImHES9i9CQYI6LfF1KA== ;; \
      arm64) grep=aarch64 grep_sum=421c14870117f5d49d39ff9b0b1104a66b43ab377b7f6e314ad39271fd1d48cd \
        npm=arm64 npm_sum=Ygp6cwBQruDgABJMGuNqU9vzBke06TY2XnS6TWr+7LgQfiKSBwqrrTFmKCICdVQRZIw1+Z8OToxAMqvUq+caEg== ;; \
    esac; \
    curl -fsSL --retry 5 -o opengrep "https://github.com/opengrep/opengrep/releases/download/v$OPENGREP_VERSION/opengrep_linux_$grep"; \
    echo "$grep_sum  opengrep" | sha256sum -c -; \
    curl -fsSL --retry 5 -o claude.tgz "https://registry.npmjs.org/@anthropic-ai/claude-code-linux-$npm/-/claude-code-linux-$npm-$CLAUDE_CODE_VERSION.tgz"; \
    test "$(openssl dgst -sha512 -binary claude.tgz | base64 -w0)" = "$npm_sum"; \
    tar -xzf claude.tgz; \
    install -m 0755 opengrep package/claude /out/

FROM debian:trixie-slim
RUN apt-get update \
 && apt-get install -y --no-install-recommends bash ca-certificates git python3 tini \
 && rm -rf /var/lib/apt/lists/* \
 # The code belongs to whoever mounted it, and git reads it all the same.
 && git config --system --add safe.directory /code \
 && git config --system --add safe.directory /code/.git \
 && install -d -o 10001 -g 10001 /cache /out \
 && install -d /code /config
COPY --from=fetched /out/ /usr/local/bin/
COPY --from=program /out/caliper /usr/local/bin/caliper
COPY skills/security-review /opt/caliper/skills/security-review
COPY image/job.sh /usr/local/bin/caliper-job
# The model is the one thing it calls. No update, no report, no prompt of its own.
ENV CALIPER=/usr/local/bin/caliper \
    CLAUDE=/usr/local/bin/claude \
    CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1 \
    PYTHONDONTWRITEBYTECODE=1
USER 10001:10001
WORKDIR /tmp
# An image whose programs do not start is never published.
RUN export HOME=/tmp/home && caliper version && opengrep --version && claude --version \
 && /opt/caliper/skills/security-review/scan.py --help > /dev/null && caliper-job help > /dev/null \
 && find /tmp -mindepth 1 -delete
ENTRYPOINT ["/usr/bin/tini", "--", "/usr/local/bin/caliper-job"]
CMD ["help"]
