BINARY := radar
GOFLAGS := CGO_ENABLED=0
DATE := $(shell date -u +%Y-%m-%d)

.PHONY: build run service baseline test vet fmt clean linux freebsd

build:
	$(GOFLAGS) go build -o $(BINARY) .

run: build
	./$(BINARY)

service: build
	./$(BINARY) -service 127.0.0.1:8099

baseline: build
	./$(BINARY) -dump-baseline -baseline baseline.json -imports -workers 4

test:
	go test ./...

vet:
	gofmt -l . | tee /dev/stderr | wc -l | grep -qx 0
	go vet ./...

fmt:
	gofmt -w *.go

linux:
	GOOS=linux GOARCH=amd64 $(GOFLAGS) go build -ldflags="-s -w" -o $(BINARY)-linux .

freebsd:
	GOOS=freebsd GOARCH=amd64 $(GOFLAGS) go build -ldflags="-s -w" -o $(BINARY)-freebsd .

clean:
	rm -f $(BINARY) $(BINARY)-linux $(BINARY)-freebsd
