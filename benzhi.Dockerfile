FROM golang@sha256:53eeac89074db483fdf0ab3be1df32bf6e47562263d2d0d6baa7f26acb4957dd

WORKDIR /workspace
ENV GOTOOLCHAIN=local \
    GOPROXY=off \
    GOSUMDB=off \
    GOMODCACHE=/go/pkg/mod \
    GOCACHE=/root/.cache/go-build

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN cp -a /workspace /tmp/source-check && \
    cd /tmp/source-check && \
    go build ./... && \
    go build -o /usr/local/bin/points-ledger ./cmd/server && \
    rm -rf /tmp/source-check

EXPOSE 8080
CMD ["bash"]
