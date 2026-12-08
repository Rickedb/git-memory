# A clean Linux machine that installs git-memory the way a user does (install.sh, from a release) and then uses it.
# The release is built from this checkout and served from inside the container, so nothing is downloaded from GitHub.
#   make container-test
FROM golang:1.26 AS build
WORKDIR /src
COPY go.mod ./
COPY cmd cmd
COPY internal internal
COPY skills skills
COPY Makefile install.sh install.ps1 ./
RUN make release

FROM ubuntu:22.04
RUN apt-get update \
 && apt-get install -y --no-install-recommends git curl ca-certificates python3 \
 && rm -rf /var/lib/apt/lists/*
RUN useradd -m -s /bin/bash dev
COPY --from=build /src/release /srv/www/latest/download
COPY test/container/scenario.sh /scenario.sh
USER dev
WORKDIR /home/dev
CMD ["bash", "/scenario.sh"]
